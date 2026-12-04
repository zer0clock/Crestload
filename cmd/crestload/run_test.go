package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crestload/internal/control"
	"crestload/internal/hostmon"
	"crestload/internal/model"
	"crestload/internal/store"
)

// startTarget serves GET /ok for the run tests.
func startTarget(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if delay > 0 {
			time.Sleep(delay)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runWithCancel starts cmdRun and cancels its context after wait.
func runWithCancel(t *testing.T, args []string, wait time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cmdRun(ctx, args) }()
	time.Sleep(wait)
	cancel()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("cmdRun did not stop after cancel")
		return nil
	}
}

func TestCmdRunArgumentErrors(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	noExt := writeTempFile(t, dir, "script", "x")
	badScenario := writeTempFile(t, dir, "bad.yaml", "flows: [")
	blocker := writeTempFile(t, dir, "blocker", "x")
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "missing file flag", args: nil, wantErr: "-f is required"},
		{name: "flag parse error", args: []string{"-f"}, wantErr: "flag needs an argument"},
		{name: "bad duration", args: []string{"-f", scenario, "-duration", "nope"}, wantErr: "duration:"},
		{name: "bad timeout", args: []string{"-f", scenario, "-timeout", "nope"}, wantErr: "timeout:"},
		{name: "unreadable file", args: []string{"-f", filepath.Join(dir, "missing.yaml")}, wantErr: "open "},
		{name: "unknown extension", args: []string{"-f", noExt}, wantErr: "cannot detect script type"},
		{name: "compile error", args: []string{"-f", badScenario}, wantErr: "invalid scenario"},
		{name: "store error", args: []string{"-f", scenario, "-data-dir", blocker}, wantErr: "store:"},
		{name: "invalid users", args: []string{"-f", scenario, "-users", "2000000"}, wantErr: "users must be between"},
		{name: "manager error", args: []string{"-f", scenario}, wantErr: "manager boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture(t)
			if tc.name == "manager error" {
				hook(t, &managerNew, func(*store.Store, *slog.Logger, *hostmon.Sampler) (*control.Manager, error) {
					return nil, errors.New("manager boom")
				})
			}
			err := cmdRun(context.Background(), tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("cmdRun(%v) = %v, want error containing %q", tc.args, err, tc.wantErr)
			}
		})
	}
}

func TestCmdRunSuccess(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	reportPath := filepath.Join(dir, "out", "report.json")
	out, errOut := capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-max-conns", "8", "-seed", "11", "-http2", "-insecure", "-no-redirects",
		"-log-level", "error", "-report", reportPath,
	})
	if err != nil {
		t.Fatalf("cmdRun: %v (stderr=%q)", err, errOut.String())
	}
	got := out.String()
	for _, want := range []string{"run ", "started (script=scenario", "status: completed", "errors: none", "report written to"} {
		if !strings.Contains(got, want) {
			t.Fatalf("stdout missing %q:\n%s", want, got)
		}
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report model.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.Status != model.RunStatusCompleted || report.QPS.Total == 0 {
		t.Fatalf("report = status %q qps total %d, want completed with traffic", report.Status, report.QPS.Total)
	}
}

func TestCmdRunInterrupted(t *testing.T) {
	target := startTarget(t, 20*time.Millisecond)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	out, errOut := capture(t)
	err := runWithCancel(t, []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-users", "1", "-duration", "0", "-quiet"}, 400*time.Millisecond)
	if err != nil {
		t.Fatalf("cmdRun(interrupted): %v", err)
	}
	if !strings.Contains(errOut.String(), "stopping...") {
		t.Fatalf("stderr = %q, want stop notice", errOut.String())
	}
	if !strings.Contains(out.String(), "status: aborted") {
		t.Fatalf("stdout = %q, want aborted status", out.String())
	}
}

func TestCmdRunReportError(t *testing.T) {
	target := startTarget(t, 20*time.Millisecond)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	hook(t, &managerReport, func(*control.Manager, string) (model.Report, error) {
		return model.Report{}, errors.New("report boom")
	})
	capture(t)
	if err := runWithCancel(t, []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-duration", "0"}, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "report boom") {
		t.Fatalf("cmdRun(report error) = %v, want report boom", err)
	}
}

func TestCmdRunFailedStatus(t *testing.T) {
	target := startTarget(t, 20*time.Millisecond)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	hook(t, &managerReport, func(*control.Manager, string) (model.Report, error) {
		return model.Report{Snapshot: model.Snapshot{Status: model.RunStatusFailed}}, nil
	})
	out, _ := capture(t)
	if err := runWithCancel(t, []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-duration", "0"}, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "run failed") {
		t.Fatalf("cmdRun(failed status) = %v, want run failed", err)
	}
	if !strings.Contains(out.String(), "status: failed") {
		t.Fatalf("stdout = %q, want failed status", out.String())
	}
}

func TestCmdRunPreflightWarning(t *testing.T) {
	target := startTarget(t, 20*time.Millisecond)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	hook(t, &preflight, func(model.RunConfig, string) []model.PreflightWarning {
		return []model.PreflightWarning{{Level: "warn", Message: "test warning"}, {Level: "info", Message: "info only"}}
	})
	_, errOut := capture(t)
	if err := runWithCancel(t, []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-duration", "0"}, 300*time.Millisecond); err != nil {
		t.Fatalf("cmdRun(preflight): %v", err)
	}
	if !strings.Contains(errOut.String(), "preflight: test warning") || strings.Contains(errOut.String(), "info only") {
		t.Fatalf("stderr = %q, want only warn preflight line", errOut.String())
	}
}

func TestCmdRunReportFileError(t *testing.T) {
	target := startTarget(t, 20*time.Millisecond)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	blocker := writeTempFile(t, dir, "blocker", "x")
	capture(t)
	err := runWithCancel(t, []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-duration", "0", "-report", filepath.Join(blocker, "report.json")}, 300*time.Millisecond)
	if err == nil {
		t.Fatal("cmdRun(report file error) = nil, want error")
	}
}
