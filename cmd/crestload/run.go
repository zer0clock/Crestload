package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"crestload/internal/engine"
	"crestload/internal/hostmon"
	"crestload/internal/model"
)

func cmdRun(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	file := fs.String("f", "", "scenario/script file")
	dataDir := fs.String("data-dir", "./data", "data directory")
	baseURL := fs.String("base-url", "", "target base URL override")
	wsBaseURL := fs.String("ws-base-url", "", "WebSocket target origin override (ws:// or wss://)")
	users := fs.Int("users", 100, "concurrent VUs")
	spawnRate := fs.Float64("spawn-rate", 10, "VUs spawned per second")
	durationStr := fs.String("duration", "60s", "run duration, e.g. 30s or 2m; 0 runs until stopped")
	executor := fs.String("executor", "", "load model: constant-vus|ramping-vus|constant-arrival-rate|ramping-arrival-rate")
	gracefulStop := fs.Duration("graceful-stop", 0, "graceful stop budget when using a load profile (default 30s)")
	preAllocated := fs.Int("pre-allocated-vus", 0, "arrival-rate worker pool size")
	warmupSeconds := fs.Int("warmup", 0, "exclude this many leading seconds from the steady-state summary")
	noHTTPTrace := fs.Bool("no-http-trace", false, "disable httptrace connection phase timing")
	proxyURL := fs.String("proxy", "", "HTTP(S) proxy URL")
	caFile := fs.String("ca-file", "", "custom CA bundle (PEM)")
	certFile := fs.String("cert-file", "", "client certificate for mTLS (PEM)")
	keyFile := fs.String("key-file", "", "client private key for mTLS (PEM)")
	dnsTTL := fs.Duration("dns-ttl", 0, "DNS cache TTL (0 disables caching)")
	hostHeader := fs.String("host-header", "", "override the HTTP Host header")
	baseURLsFlag := fs.String("base-urls", "", "weighted targets: url=weight,url2,...")
	noCompression := fs.Bool("no-compression", false, "disable transparent gzip")
	maxIterations := fs.Int("iterations", 0, "stop after this many completed iterations (debugging)")
	promURL := fs.String("prometheus-url", "", "target Prometheus base URL to sample during the run")
	promMetrics := fs.String("prometheus-metrics", "", "target metrics: name=expr,name2=expr2")
	promInterval := fs.Duration("prometheus-interval", 5*time.Second, "target metrics scrape interval")
	outSpec := fs.String("out", "", "stream raw samples: jsonl:PATH or csv:PATH")
	sampleRate := fs.Float64("sample-rate", 1, "raw sample rate between 0 and 1")
	rawMaxMB := fs.Int("raw-max-mb", 512, "maximum raw output size in MiB (0 = unlimited)")
	timeoutStr := fs.String("timeout", "10s", "per-request timeout")
	maxConns := fs.Int("max-conns", 0, "max TCP connections per host (0 = users/14000 cap)")
	seed := fs.Int64("seed", 0, "RNG seed (0 = time-based)")
	reportPath := fs.String("report", "", "write final report JSON to this path")
	junitPath := fs.String("report-junit", "", "write a JUnit XML gate report to this path")
	htmlPath := fs.String("report-html", "", "write a self-contained HTML report to this path")
	quiet := fs.Bool("quiet", false, "only print the final summary")
	asJSON := fs.Bool("json", false, "print the final report as JSON on stdout")
	http2 := fs.Bool("http2", false, "enable HTTP/2")
	insecure := fs.Bool("insecure", false, "skip TLS certificate verification")
	noRedirects := fs.Bool("no-redirects", false, "do not follow redirects")
	level := fs.String("log-level", "warn", "debug|info|warn|error")
	pprofAddr := fs.String("pprof", "", "pprof listen address for profiling this run (loopback only, e.g. 127.0.0.1:6060)")
	pprofContention := fs.Bool("pprof-contention", false, "also sample mutex/block contention (costs per-request CPU; requires --pprof)")
	var thresholdFlags stringList
	var envFlags stringList
	var varFlags stringList
	var stageFlags stringList
	fs.Var(&stageFlags, "stage", "load stage TARGET,DURATION such as 200,30s (repeatable)")
	fs.Var(&thresholdFlags, "threshold", "gate assertion such as qps>=1000 (repeatable, global metrics only)")
	fs.Var(&envFlags, "env", "KEY=VALUE exported for {{env.X}} templates (repeatable)")
	fs.Var(&varFlags, "var", "KEY=VALUE run variable (repeatable)")
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *asJSON {
		*quiet = true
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
	runVars, err := parseKeyValues(varFlags)
	if err != nil {
		return err
	}
	thresholds, err := parseThresholdSpecs(thresholdFlags)
	if err != nil {
		return err
	}
	if err := applyEnvValues(envFlags); err != nil {
		return err
	}
	if *outSpec != "" {
		writer, err := newRawWriter(*outSpec, int64(*rawMaxMB)<<20)
		if err != nil {
			return err
		}
		oldRaw := rawOptions
		rawOptions = &engine.RawOptions{SampleRate: *sampleRate, Sink: writer.Sink}
		defer func() { rawOptions = oldRaw }()
		defer func() { closeRawOutput(writer) }()
	}
	if err := startRunPprofWithContention(*pprofAddr, *pprofContention); err != nil {
		return err
	}
	defer func() { _ = profilerClose() }()
	cfg := model.DefaultRunConfig()
	cfg.Users = *users
	cfg.SpawnRate = *spawnRate
	cfg.DurationSeconds = int(dur.Seconds())
	cfg.BaseURL = *baseURL
	cfg.WSBaseURL = *wsBaseURL
	cfg.Seed = *seed
	cfg.HTTP.TimeoutMS = int(timeout.Milliseconds())
	cfg.HTTP.HTTP2 = *http2
	cfg.HTTP.TLSInsecureSkipVerify = *insecure
	cfg.HTTP.FollowRedirects = !*noRedirects
	cfg.HTTP.DisableTiming = *noHTTPTrace
	cfg.HTTP.DisableCompression = *noCompression
	cfg.HTTP.ProxyURL = *proxyURL
	cfg.HTTP.CAFile = *caFile
	cfg.HTTP.CertFile = *certFile
	cfg.HTTP.KeyFile = *keyFile
	cfg.HTTP.DNSTTLMS = int(dnsTTL.Milliseconds())
	cfg.HTTP.HostHeader = *hostHeader
	cfg.WarmupSeconds = *warmupSeconds
	cfg.MaxIterations = *maxIterations
	targetMetrics, err := parseTargetMetrics(*promURL, *promMetrics, *promInterval)
	if err != nil {
		return err
	}
	cfg.TargetMetrics = targetMetrics
	baseURLs, err := parseBaseURLs(*baseURLsFlag)
	if err != nil {
		return err
	}
	cfg.BaseURLs = baseURLs
	if len(baseURLs) > 0 && cfg.BaseURL == "" {
		cfg.BaseURL = baseURLs[0].URL
	}
	if *maxConns > 0 {
		cfg.HTTP.MaxConnsPerHost = *maxConns
	}
	durationSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "duration" {
			durationSet = true
		}
	})
	profile, err := buildProfile(*executor, stageFlags, *gracefulStop, *preAllocated, durationSet)
	if err != nil {
		return err
	}
	if profile != nil {
		cfg.Profile = profile
		if !profile.IsArrivalRate() {
			cfg.Users = int(profile.MaxTarget())
		}
		cfg.DurationSeconds = int(profile.TotalDuration().Seconds())
	}
	if len(runVars) > 0 {
		cfg.Variables = runVars
	}
	cfg.Thresholds = append(cfg.Thresholds, thresholds...)
	cfg.Normalize()
	script := model.Script{Name: strings.TrimSuffix(filepath.Base(*file), filepath.Ext(*file)), Type: typ, Content: string(data)}
	rt, err := compile(script, cfg)
	if err != nil {
		return err
	}
	log := logger(*level)
	st, err := storeNew(*dataDir)
	if err != nil {
		return err
	}
	host := hostNew(hostmon.Options{DataDir: *dataDir, Logger: log})
	host.Start(context.Background())
	defer host.Close()
	mgr, err := managerNew(st, log, host)
	if err != nil {
		return err
	}
	warnings := preflight(cfg, *dataDir)
	for _, w := range warnings {
		if w.Level == "warn" || w.Level == "critical" {
			fmt.Fprintln(stderr, "preflight:", w.Message)
		}
	}
	snap, err := mgr.Start(ctx, cfg, script, rt)
	if err != nil {
		return err
	}
	runID := snap.RunID
	if !*asJSON {
		fmt.Fprintf(stdout, "run %s started (script=%s users=%d spawn=%.1f/s duration=%s)\n", runID, script.Name, cfg.Users, cfg.SpawnRate, dur)
	}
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
				fmt.Fprintln(stderr, "stopping...")
				_ = mgr.Abort(runID)
			}
		case <-time.After(time.Second):
		}
	}
	report, err := managerReport(mgr, runID)
	if err != nil {
		return err
	}
	if !*asJSON {
		fmt.Fprintln(stdout)
	}
	if *asJSON {
		data, err := marshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		if _, err := stdout.Write(data); err != nil {
			return err
		}
	} else {
		printFinal(report)
	}
	if *reportPath != "" {
		if err := writeReportFile(*reportPath, report); err != nil {
			return err
		}
		if !*asJSON {
			fmt.Fprintln(stdout, "report written to", *reportPath)
		}
	}
	if *junitPath != "" {
		if err := writeJUnitFile(*junitPath, report); err != nil {
			return err
		}
		if !*asJSON {
			fmt.Fprintln(stdout, "junit report written to", *junitPath)
		}
	}
	if *htmlPath != "" {
		if err := writeHTMLFile(*htmlPath, report); err != nil {
			return err
		}
		if !*asJSON {
			fmt.Fprintln(stdout, "html report written to", *htmlPath)
		}
	}
	if report.Status == model.RunStatusFailed {
		return fmt.Errorf("run failed")
	}
	return thresholdExit(report)
}
