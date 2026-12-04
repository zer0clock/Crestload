package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestCmdRunWarmupAndNoHTTPTrace(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	out, _ := capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "2s",
		"-warmup", "1", "-no-http-trace", "-json", "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v", err)
	}
	var report model.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("json: %v", err)
	}
	if report.Config.WarmupSeconds != 1 || !report.Config.HTTP.DisableTiming {
		t.Fatalf("config = %+v/%+v", report.Config.WarmupSeconds, report.Config.HTTP)
	}
	if report.Validity == nil {
		t.Fatal("validity missing from finished report")
	}
	if report.Steady == nil {
		t.Fatalf("steady summary missing: %+v", report.Snapshot)
	}
}

func TestCmdRunWarmupValidation(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-duration", "2s", "-warmup", "5",
	})
	if err == nil || !strings.Contains(err.Error(), "warmup_seconds") {
		t.Fatalf("cmdRun = %v, want warmup validation error", err)
	}
}
