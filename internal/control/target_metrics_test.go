package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"crestload/internal/model"
)

type fakeTargetScraper struct {
	interval time.Duration
	values   map[string]float64
	err      error
	scrapes  int
}

func (f *fakeTargetScraper) Scrape(context.Context) (map[string]float64, error) {
	f.scrapes++
	if f.err != nil {
		return nil, f.err
	}
	return f.values, nil
}

func (f *fakeTargetScraper) Interval() time.Duration { return f.interval }

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestTargetSamplerEmptyURL(t *testing.T) {
	if sampler := startTargetSampler(context.Background(), model.TargetMetricsConfig{}); sampler != nil {
		t.Fatal("sampler started without url")
	}
}

func TestDefaultTargetScraper(t *testing.T) {
	scraper := newTargetScraper(model.TargetMetricsConfig{URL: "http://prom", IntervalSeconds: 3})
	if scraper == nil || scraper.Interval() != 3*time.Second {
		t.Fatalf("default scraper = %v", scraper)
	}
}

func TestTargetSamplerSuccess(t *testing.T) {
	old := newTargetScraper
	defer func() { newTargetScraper = old }()
	scraper := &fakeTargetScraper{interval: 5 * time.Millisecond, values: map[string]float64{"cpu": 1}}
	newTargetScraper = func(model.TargetMetricsConfig) targetScraper { return scraper }
	queries := []model.TargetMetricQuery{{Name: "cpu", Query: "cpu"}}
	sampler := startTargetSampler(context.Background(), model.TargetMetricsConfig{URL: "http://prom", IntervalSeconds: 1, Queries: queries})
	if sampler == nil {
		t.Fatal("sampler not started")
	}
	waitFor(t, time.Second, func() bool { return len(sampler.report(false).Samples) >= 2 })
	live := sampler.report(false)
	if live.URL != "http://prom" || live.IntervalSeconds != 0 || len(live.Summary) != 0 || live.Errors != 0 {
		t.Fatalf("live report = %+v", live)
	}
	final := sampler.stopAndReport()
	if len(final.Summary) != 1 || final.Summary[0].Name != "cpu" || final.Summary[0].Last != 1 {
		t.Fatalf("final report = %+v", final)
	}
}

func TestTargetSamplerErrors(t *testing.T) {
	old := newTargetScraper
	defer func() { newTargetScraper = old }()
	scraper := &fakeTargetScraper{interval: 5 * time.Millisecond, err: errors.New("prom down")}
	newTargetScraper = func(model.TargetMetricsConfig) targetScraper { return scraper }
	sampler := startTargetSampler(context.Background(), model.TargetMetricsConfig{URL: "http://prom", Queries: []model.TargetMetricQuery{{Name: "cpu", Query: "cpu"}}})
	waitFor(t, time.Second, func() bool { return sampler.report(false).Errors > 0 })
	final := sampler.stopAndReport()
	if final.Errors == 0 || final.LastError != "prom down" || len(final.Samples) != 0 || len(final.Summary) != 1 {
		t.Fatalf("error report = %+v", final)
	}
}

func TestManagerTargetMetrics(t *testing.T) {
	old := newTargetScraper
	defer func() { newTargetScraper = old }()
	newTargetScraper = func(model.TargetMetricsConfig) targetScraper {
		return &fakeTargetScraper{interval: 5 * time.Millisecond, values: map[string]float64{"cpu": 0.5}}
	}
	mgr, st := newTestManager(t)
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.DurationSeconds = 0
	cfg.TargetMetrics = &model.TargetMetricsConfig{
		URL: "http://prom", Queries: []model.TargetMetricQuery{{Name: "cpu", Query: "cpu"}},
	}
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{ID: "scr_target", Name: "target", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool {
		live, err := mgr.Get(snap.RunID)
		return err == nil && live.Target != nil && len(live.Target.Samples) > 0
	})
	if err := mgr.Stop(snap.RunID); err != nil && !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("stop: %v", err)
	}
	waitInactive(t, mgr, 5*time.Second)
	report, err := st.GetReport(snap.RunID)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if report.Target == nil || report.Target.URL != "http://prom" || len(report.Target.Samples) == 0 || len(report.Target.Summary) != 1 {
		t.Fatalf("target report = %+v", report.Target)
	}
}
