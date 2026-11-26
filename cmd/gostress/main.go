// Command gostress is a single-binary HTTP load-testing tool with a web UI.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	goruntime "runtime"

	"gostress/internal/api"
	"gostress/internal/control"
	"gostress/internal/engine"
	"gostress/internal/health"
	"gostress/internal/hostmon"
	"gostress/internal/metrics"
	"gostress/internal/model"
	gostressruntime "gostress/internal/runtime"
	"gostress/internal/scenario"
	"gostress/internal/store"
	"gostress/internal/version"
)

func main() {
	os.Exit(realMain(os.Args[1:]))
}

func realMain(args []string) int {
	if len(args) == 0 {
		printUsage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "serve":
		return exitOnErr(cmdServe(args[1:]))
	case "run":
		return exitOnErr(cmdRun(args[1:]))
	case "validate":
		return cmdValidate(args[1:])
	case "selftest":
		return exitOnErr(cmdSelftest(args[1:]))
	case "version", "--version", "-v":
		fmt.Println(version.String())
		return 0
	case "help", "--help", "-h":
		printUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		printUsage(os.Stderr)
		return 2
	}
}

func exitOnErr(err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `gostress - Go HTTP load generator

Usage:
  gostress serve     [flags]   start the web UI and API
  gostress run       [flags]   run a scenario headless
  gostress validate  [flags]   validate a scenario/script file
  gostress selftest  [flags]   measure this machine's generator capacity
  gostress version

Common:
  Data is stored under --data-dir (default ./data).
  The web UI listens on 127.0.0.1:8089 by default and has no authentication.
`)
}

func logger(level string) *slog.Logger {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l}))
}

func newManager(st *store.Store, log *slog.Logger, host *hostmon.Sampler) (*control.Manager, error) {
	var hostFn func() (model.SystemSnapshot, bool)
	if host != nil {
		hostFn = host.Current
	}
	return control.New(control.Deps{
		Store: st,
		NewCollector: func(o control.CollectorOptions) control.Collector {
			return metrics.New(metrics.Options{
				RunID: o.RunID, RunName: o.RunName, StartedAt: o.StartedAt,
				Config: o.Config, Script: o.Script,
			})
		},
		NewHealth: func(o control.HealthOptions) control.HealthMonitor {
			return health.New(health.Config{Thresholds: o.Thresholds, CPUs: goruntime.NumCPU()})
		},
		Preflight: func(cfg model.RunConfig, dataDir string) []model.PreflightWarning {
			warnings := health.Preflight(cfg, dataDir)
			warnings = append(warnings, hostmon.Preflight(dataDir)...)
			return warnings
		},
		Environment: func() model.Environment { return hostEnvironment(host) },
		Host:        hostFn,
		Logger:      log,
	})
}

// hostEnvironment merges static host information into the report environment.
func hostEnvironment(host *hostmon.Sampler) model.Environment {
	env := health.Environment()
	if host == nil {
		return env
	}
	info := host.StaticInfo()
	if info.CPUModel != "" {
		env.CPUModel = info.CPUModel
	}
	if info.MemoryTotalMB > 0 {
		env.MemoryTotalMB = info.MemoryTotalMB
	}
	if info.KernelVersion != "" {
		env.KernelVersion = info.KernelVersion
	}
	if info.UptimeSeconds > 0 {
		env.UptimeSeconds = info.UptimeSeconds
	}
	return env
}

func compileScript(script model.Script, cfg model.RunConfig) (control.Runtime, error) {
	return gostressruntime.Compile(script, cfg, os.Getenv)
}

func systemInfo(host *hostmon.Sampler) api.SystemInfo {
	env := hostEnvironment(host)
	info := api.SystemInfo{
		Hostname: env.Hostname, OS: env.OS, Arch: env.Arch, CPUs: env.CPUs,
		MemoryMB: uint64(env.MemoryTotalMB), GoVersion: env.GoVersion, Limits: env.Limits,
		Defaults: model.DefaultRunConfig(), CPUModel: env.CPUModel, UptimeSeconds: env.UptimeSeconds,
	}
	if host != nil {
		static := host.StaticInfo()
		if info.MemoryMB == 0 {
			info.MemoryMB = uint64(static.MemoryTotalMB)
		}
		if info.CPUModel == "" {
			info.CPUModel = static.CPUModel
		}
	}
	return info
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8089", "HTTP listen address")
	dataDir := fs.String("data-dir", "./data", "data directory")
	allowRemote := fs.Bool("allow-remote", false, "allow binding to a non-loopback interface (no auth)")
	level := fs.String("log-level", "info", "debug|info|warn|error")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := checkListen(*listen, *allowRemote); err != nil {
		return err
	}
	log := logger(*level)
	st, err := store.New(*dataDir)
	if err != nil {
		return err
	}
	if ids, err := st.RecoverInterrupted(time.Now().UTC()); err == nil && len(ids) > 0 {
		log.Warn("marked interrupted runs", "runs", ids)
	}
	host := hostmon.New(hostmon.Options{DataDir: *dataDir, Logger: log})
	host.Start(context.Background())
	defer host.Close()
	mgr, err := newManager(st, log, host)
	if err != nil {
		return err
	}
	srv, err := api.New(api.Options{
		Manager: mgr, Store: st, Validate: gostressruntime.Validate,
		Compile: compileScript, System: func() api.SystemInfo {
			info := systemInfo(host)
			info.Preflight = append(health.Preflight(model.DefaultRunConfig(), *dataDir), hostmon.Preflight(*dataDir)...)
			return info
		},
		Environment: func() model.Environment { return hostEnvironment(host) },
		Host:        host,
		Logger:      log, MaxScriptBytes: 2 << 20,
	})
	if err != nil {
		return err
	}
	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() { errCh <- httpServer.ListenAndServe() }()
	schemeHost := *listen
	if strings.HasPrefix(schemeHost, ":") {
		schemeHost = "127.0.0.1" + schemeHost
	}
	fmt.Printf("gostress %s\nweb UI: http://%s\n", version.Version, schemeHost)

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := mgr.Shutdown(shutdownCtx); err != nil {
		log.Warn("manager shutdown", "error", err)
	}
	if err := httpServer.Shutdown(shutdownCtx); err != nil && err != context.DeadlineExceeded {
		return err
	}
	return nil
}

func checkListen(addr string, allowRemote bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address: %w", err)
	}
	if allowRemote {
		return nil
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		return fmt.Errorf("refusing to bind %q without --allow-remote", addr)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing to bind non-loopback address %q without --allow-remote", addr)
}

func detectType(path string) (model.ScriptType, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml", ".json":
		return model.ScriptTypeYAML, nil
	case ".star", ".starlark":
		return model.ScriptTypeStarlark, nil
	default:
		return "", fmt.Errorf("cannot detect script type from extension %q (use .yaml/.json/.star)", filepath.Ext(path))
	}
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	file := fs.String("f", "", "scenario/script file")
	asJSON := fs.Bool("json", false, "print JSON result")
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		fmt.Fprintln(os.Stderr, "error: -f is required")
		return 2
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	typ, err := detectType(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	result := gostressruntime.Validate(typ, string(data))
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
	} else {
		if result.Valid {
			fmt.Printf("valid %s: flows=%d tasks=%d requests=%d transactions=%d\n",
				result.Type, result.Summary.Flows, result.Summary.Tasks, result.Summary.Requests, result.Summary.Transactions)
		}
		for _, warning := range result.Warnings {
			fmt.Println("warning:", warning)
		}
		for _, e := range result.Errors {
			if e.Line > 0 {
				fmt.Printf("line %d: %s\n", e.Line, e.Message)
			} else {
				fmt.Println(e.Message)
			}
		}
	}
	if !result.Valid {
		return 1
	}
	return 0
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	file := fs.String("f", "", "scenario/script file")
	dataDir := fs.String("data-dir", "./data", "data directory")
	baseURL := fs.String("base-url", "", "target base URL override")
	users := fs.Int("users", 100, "concurrent VUs")
	spawnRate := fs.Float64("spawn-rate", 10, "VUs spawned per second")
	durationStr := fs.String("duration", "60s", "run duration, e.g. 30s or 2m; 0 runs until stopped")
	timeoutStr := fs.String("timeout", "10s", "per-request timeout")
	maxConns := fs.Int("max-conns", 0, "max TCP connections per host (0 = users/14000 cap)")
	seed := fs.Int64("seed", 0, "RNG seed (0 = time-based)")
	reportPath := fs.String("report", "", "write final report JSON to this path")
	quiet := fs.Bool("quiet", false, "only print the final summary")
	http2 := fs.Bool("http2", false, "enable HTTP/2")
	insecure := fs.Bool("insecure", false, "skip TLS certificate verification")
	noRedirects := fs.Bool("no-redirects", false, "do not follow redirects")
	level := fs.String("log-level", "warn", "debug|info|warn|error")
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" {
		return fmt.Errorf("-f is required")
	}
	dur, err := time.ParseDuration(*durationStr)
	if err != nil {
		return fmt.Errorf("duration: %w", err)
	}
	timeout, err := time.ParseDuration(*timeoutStr)
	if err != nil {
		return fmt.Errorf("timeout: %w", err)
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	typ, err := detectType(*file)
	if err != nil {
		return err
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = *users
	cfg.SpawnRate = *spawnRate
	cfg.DurationSeconds = int(dur.Seconds())
	cfg.BaseURL = *baseURL
	cfg.Seed = *seed
	cfg.HTTP.TimeoutMS = int(timeout.Milliseconds())
	cfg.HTTP.HTTP2 = *http2
	cfg.HTTP.TLSInsecureSkipVerify = *insecure
	cfg.HTTP.FollowRedirects = !*noRedirects
	if *maxConns > 0 {
		cfg.HTTP.MaxConnsPerHost = *maxConns
	}
	cfg.Normalize()
	script := model.Script{Name: strings.TrimSuffix(filepath.Base(*file), filepath.Ext(*file)), Type: typ, Content: string(data)}
	rt, err := gostressruntime.Compile(script, cfg, os.Getenv)
	if err != nil {
		return err
	}
	log := logger(*level)
	st, err := store.New(*dataDir)
	if err != nil {
		return err
	}
	host := hostmon.New(hostmon.Options{DataDir: *dataDir, Logger: log})
	host.Start(context.Background())
	defer host.Close()
	mgr, err := newManager(st, log, host)
	if err != nil {
		return err
	}
	warnings := append(health.Preflight(cfg, *dataDir), hostmon.Preflight(*dataDir)...)
	for _, w := range warnings {
		if w.Level == "warn" || w.Level == "critical" {
			fmt.Fprintln(os.Stderr, "preflight:", w.Message)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	snap, err := mgr.Start(ctx, cfg, script, rt)
	if err != nil {
		return err
	}
	runID := snap.RunID
	fmt.Printf("run %s started (script=%s users=%d spawn=%.1f/s duration=%s)\n", runID, script.Name, cfg.Users, cfg.SpawnRate, dur)
	interrupted := false
	for {
		active := mgr.Active()
		if active == nil {
			break
		}
		if s, err := mgr.Snapshot(runID, 0); err == nil && !*quiet {
			printSnapshot(s)
		}
		select {
		case <-ctx.Done():
			if !interrupted {
				interrupted = true
				fmt.Fprintln(os.Stderr, "stopping...")
				_ = mgr.Abort(runID)
			}
		case <-time.After(time.Second):
		}
	}
	report, err := mgr.Report(runID)
	if err != nil {
		return err
	}
	fmt.Println()
	printFinal(report)
	if *reportPath != "" {
		if err := writeReportFile(*reportPath, report); err != nil {
			return err
		}
		fmt.Println("report written to", *reportPath)
	}
	if report.Status == model.RunStatusFailed {
		return fmt.Errorf("run failed")
	}
	return nil
}

func printSnapshot(s model.Snapshot) {
	fmt.Printf("[%6.1fs] users=%d qps=%7.1f tps=%7.1f fail=%5.2f%% p95=%.1fms health=%s\n",
		s.ElapsedSeconds, s.Users.Active, s.QPS.Current, s.TPS.Current, s.QPS.FailureRate*100,
		s.Latency.Request.P95MS, s.Generator.State)
	if sys := s.Generator.System; sys != nil {
		fmt.Printf(" host: cpu=%.0f%% mem=%.0f%%", sys.CPU.Total*100, sys.Memory.UsedPercent*100)
	}
	fmt.Println()
}

func printFinal(report model.Report) {
	fmt.Printf("status: %s   duration: %.1fs\n", report.Status, report.ElapsedSeconds)
	fmt.Printf("QPS: avg=%.1f success=%.1f total=%d target_errors=%d generator_errors=%d\n",
		report.QPS.Avg, report.QPS.SuccessAvg, report.QPS.Total, report.QPS.TargetErrors, report.QPS.GeneratorErrors)
	fmt.Printf("TPS: avg=%.1f success=%.1f total=%d target_errors=%d generator_errors=%d\n",
		report.TPS.Avg, report.TPS.SuccessAvg, report.TPS.Total, report.TPS.TargetErrors, report.TPS.GeneratorErrors)
	fmt.Printf("latency ms: request p50=%.1f p95=%.1f p99=%.1f | transaction p50=%.1f p95=%.1f p99=%.1f\n",
		report.Latency.Request.P50MS, report.Latency.Request.P95MS, report.Latency.Request.P99MS,
		report.Latency.Transaction.P50MS, report.Latency.Transaction.P95MS, report.Latency.Transaction.P99MS)
	fmt.Printf("generator: state=%s limited=%v cpu=%.0f%% gc=%.1f%% sched_p99=%.2fms\n",
		report.Generator.State, report.Quality.GeneratorLimited, report.Generator.CPU*100,
		report.Generator.GCCPU*100, report.Generator.SchedP99MS)
	if sys := report.Generator.System; sys != nil {
		fmt.Printf("host: state=%s cpu=%.0f%% mem=%.0f%% (used %.0f/%.0f MB) disk=%.0f%% disk_io=%.1f/%.1f MB/s net=%.1f/%.1f MB/s\n",
			sys.Health, sys.CPU.Total*100, sys.Memory.UsedPercent*100, sys.Memory.UsedMB, sys.Memory.TotalMB,
			sys.DataDisk.UsedPercent*100, sys.DiskIO.ReadMBps, sys.DiskIO.WriteMBps, sys.NetIO.RecvMBps, sys.NetIO.SendMBps)
		for _, warning := range sys.Warnings {
			fmt.Println("host warning:", warning)
		}
	}
	for _, note := range report.Quality.Notes {
		fmt.Println("note:", note)
	}
	if len(report.Errors) == 0 {
		fmt.Println("errors: none")
	} else {
		for i, item := range report.Errors {
			if i >= 10 {
				break
			}
			fmt.Printf("error: class=%-12s side=%-9s count=%-8d %s\n",
				item.Class, item.Side, item.Count, truncate(item.Message, 140))
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func writeReportFile(path string, report model.Report) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

func cmdSelftest(args []string) error {
	fs := flag.NewFlagSet("selftest", flag.ContinueOnError)
	users := fs.Int("users", 100, "concurrent VUs")
	durationStr := fs.String("duration", "15s", "test duration")
	bodyBytes := fs.Int("body-bytes", 512, "loopback response body size")
	asJSON := fs.Bool("json", false, "print JSON result")
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	dur, err := time.ParseDuration(*durationStr)
	if err != nil {
		return fmt.Errorf("duration: %w", err)
	}
	if dur < time.Second {
		dur = time.Second
	}
	if *users < 1 {
		return fmt.Errorf("users must be >= 1")
	}
	if *bodyBytes < 0 || *bodyBytes > 1<<20 {
		return fmt.Errorf("body-bytes must be between 0 and 1048576")
	}
	body := strings.Repeat("x", *bodyBytes)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, body)
	}))
	defer target.Close()
	yamlSrc := fmt.Sprintf(`version: 1
name: selftest
defaults:
  base_url: %s
  timeout_ms: 5000
flows:
  - name: loopback
    weight: 1
    steps:
      - request:
          name: GET /
          method: GET
          path: /
          expect: {status: 200}
`, target.URL)
	scn, err := scenario.Parse([]byte(yamlSrc))
	if err != nil {
		return err
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = *users
	cfg.SpawnRate = float64(*users)
	cfg.DurationSeconds = int(dur.Seconds())
	cfg.HTTP.MaxConnsPerHost = *users
	cfg.Normalize()
	started := time.Now().UTC()
	collector := metrics.New(metrics.Options{
		RunID: "selftest", RunName: "selftest", StartedAt: started,
		Config: cfg.Redacted(), Script: model.ScriptInfo{Name: "selftest", Type: model.ScriptTypeYAML},
	})
	monitor := health.New(health.Config{CPUs: goruntime.NumCPU()})
	log := logger("error")
	host := hostmon.New(hostmon.Options{DataDir: ".", Logger: log})
	host.Start(context.Background())
	defer host.Close()
	eng, err := engine.New(engine.Config{
		RunID: "selftest", RunName: "selftest", RunConfig: cfg,
		Factory:  engine.NewYAMLFactory(scn, cfg, os.Getenv, "selftest", target.URL),
		Recorder: collector, Logger: log, BaseURL: target.URL,
	})
	if err != nil {
		return err
	}
	var lastGen atomic.Value
	initialGen := monitor.Sample(time.Now().UTC())
	if sys, ok := host.Current(); ok {
		initialGen.System = &sys
	}
	lastGen.Store(initialGen)
	tickDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				sample := monitor.Sample(now)
				if sys, ok := host.Current(); ok {
					sample.System = &sys
				}
				lastGen.Store(sample)
				collector.Tick(now, sample)
			case <-tickDone:
				return
			}
		}
	}()
	runErr := eng.Run(context.Background())
	close(tickDone)
	now := time.Now().UTC()
	_ = monitor.Sample(now)
	gen, _ := lastGen.Load().(model.GeneratorSnapshot)
	latest := monitor.Current()
	gen.State = latest.State
	gen.Events = latest.Events
	if sys, ok := host.Current(); ok {
		gen.System = &sys
	}
	collector.Tick(now, gen)
	report := collector.FinalSnapshot(now)
	report.RunID = "selftest"
	report.Name = "selftest"
	report.Status = model.RunStatusCompleted
	report.StartedAt = started
	finished := now
	report.FinishedAt = &finished
	report.Users = eng.Users()
	report.Generator = gen
	report.Quality = model.Quality{HealthState: gen.State, GeneratorLimited: monitor.Limited()}
	if runErr != nil {
		report.Status = model.RunStatusFailed
	}
	finalReport := model.Report{SchemaVersion: 1, Environment: hostEnvironment(host), Snapshot: report}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(finalReport)
	}
	fmt.Printf("gostress selftest: users=%d duration=%.0fs body=%dB\n", *users, dur.Seconds(), *bodyBytes)
	printFinal(finalReport)
	fmt.Println("note: the loopback target shares CPU with the generator; use this as a machine baseline, not a server capacity claim.")
	return nil
}
