package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gostress/internal/hostmon"
	"gostress/internal/model"
)

func cmdRun(ctx context.Context, args []string) error {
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
	fs.SetOutput(stderr)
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
	fmt.Fprintf(stdout, "run %s started (script=%s users=%d spawn=%.1f/s duration=%s)\n", runID, script.Name, cfg.Users, cfg.SpawnRate, dur)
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
	fmt.Fprintln(stdout)
	printFinal(report)
	if *reportPath != "" {
		if err := writeReportFile(*reportPath, report); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "report written to", *reportPath)
	}
	if report.Status == model.RunStatusFailed {
		return fmt.Errorf("run failed")
	}
	return nil
}
