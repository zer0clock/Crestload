package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	goruntime "runtime"

	"crestload/internal/engine"
	"crestload/internal/health"
	"crestload/internal/hostmon"
	"crestload/internal/metrics"
	"crestload/internal/model"
)

// hostSampleTimeout bounds how long selftest waits for the first host sample so
// the report includes host metrics whenever the sampler can provide them.
const hostSampleTimeout = 500 * time.Millisecond

// hostSampler is the subset of hostmon.Sampler the selftest needs.
type hostSampler interface {
	Current() (model.SystemSnapshot, bool)
}

// waitHostSample waits up to timeout for the host sampler's first snapshot.
func waitHostSample(host hostSampler, timeout time.Duration) (model.SystemSnapshot, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if sys, ok := host.Current(); ok {
			return sys, true
		}
		if time.Now().After(deadline) {
			return model.SystemSnapshot{}, false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func cmdSelftest(args []string) error {
	fs := flag.NewFlagSet("selftest", flag.ContinueOnError)
	users := fs.Int("users", 100, "concurrent VUs")
	durationStr := fs.String("duration", "15s", "test duration")
	bodyBytes := fs.Int("body-bytes", 512, "loopback response body size")
	asJSON := fs.Bool("json", false, "print JSON result")
	fs.SetOutput(stderr)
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
	scn, err := parseScenario([]byte(yamlSrc))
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
	host := hostNew(hostmon.Options{DataDir: ".", Logger: log})
	host.Start(context.Background())
	defer host.Close()
	eng, err := engineNew(engine.Config{
		RunID: "selftest", RunName: "selftest", RunConfig: cfg,
		Factory:  engine.NewYAMLFactory(scn, cfg, getenv, "selftest", target.URL),
		Recorder: collector, Logger: log, BaseURL: target.URL,
	})
	if err != nil {
		return err
	}
	var lastGen atomic.Value
	initialGen := monitor.Sample(time.Now().UTC())
	if sys, ok := waitHostSample(host, hostSampleTimeout); ok {
		initialGen.System = &sys
	}
	lastGen.Store(initialGen)
	tickDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sample := monitor.Sample(time.Now())
				if sys, ok := host.Current(); ok {
					sample.System = &sys
				}
				lastGen.Store(sample)
				// Close the interval after sampling so counts and dt align.
				collector.Tick(time.Now(), sample)
			case <-tickDone:
				return
			}
		}
	}()
	runErr := engineRun(eng, context.Background())
	close(tickDone)
	now := time.Now().UTC()
	_ = monitor.Sample(now)
	gen, _ := lastGen.Load().(model.GeneratorSnapshot)
	latest := monitor.Current()
	gen.State = latest.State
	gen.Events = latest.Events
	if sys, ok := waitHostSample(host, hostSampleTimeout); ok {
		gen.System = &sys
	}
	// Close the last interval after the samples above so the final bucket's
	// counts and dt refer to the same window.
	tickAt := time.Now().UTC()
	collector.Tick(tickAt, gen)
	report := collector.FinalSnapshot(tickAt)
	report.RunID = "selftest"
	report.Name = "selftest"
	report.Status = model.RunStatusCompleted
	report.StartedAt = started
	finished := tickAt
	report.FinishedAt = &finished
	report.Users = eng.Users()
	report.Generator = gen
	report.Quality = model.Quality{HealthState: gen.State, GeneratorLimited: monitor.Limited()}
	if runErr != nil {
		report.Status = model.RunStatusFailed
	}
	finalReport := model.Report{SchemaVersion: model.ReportSchemaVersion, Environment: hostEnvironment(host), Snapshot: report}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(finalReport)
	}
	fmt.Fprintf(stdout, "crestload selftest: users=%d duration=%.0fs body=%dB\n", *users, dur.Seconds(), *bodyBytes)
	printFinal(finalReport)
	fmt.Fprintln(stdout, "note: the loopback target shares CPU with the generator; use this as a machine baseline, not a server capacity claim.")
	return nil
}
