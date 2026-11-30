package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseTargetMetrics(t *testing.T) {
	cfg, err := parseTargetMetrics("", "", 5*time.Second)
	if err != nil || cfg != nil {
		t.Fatalf("empty = %+v %v", cfg, err)
	}
	cfg, err = parseTargetMetrics("http://prom", "cpu=sum(rate(cpu[1m])),queue=queue_depth", 2*time.Second)
	if err != nil || cfg == nil || cfg.URL != "http://prom" || cfg.IntervalSeconds != 2 || len(cfg.Queries) != 2 {
		t.Fatalf("valid = %+v %v", cfg, err)
	}
	if cfg.Queries[0].Name != "cpu" || cfg.Queries[1].Query != "queue_depth" {
		t.Fatalf("queries = %+v", cfg.Queries)
	}
	invalid := []struct{ url, spec, want string }{
		{"http://prom", "", "must be set together"},
		{"", "cpu=up", "must be set together"},
		{"http://prom", " , ", "empty entry"},
		{"http://prom", "cpu", "invalid entry"},
		{"http://prom", "=up", "invalid entry"},
		{"http://prom", "cpu=", "invalid entry"},
	}
	for _, tc := range invalid {
		if _, err := parseTargetMetrics(tc.url, tc.spec, time.Second); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%q/%q err = %v, want %q", tc.url, tc.spec, err, tc.want)
		}
	}
}

func TestCmdRunTargetMetricsConfigError(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	capture(t)
	err := cmdRun(context.Background(), []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-prometheus-url", "http://prom"})
	if err == nil || !strings.Contains(err.Error(), "must be set together") {
		t.Fatalf("target metrics flag error = %v", err)
	}
}
