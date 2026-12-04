package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/control"
	"crestload/internal/model"
)

func TestCmdRunGatePassJSONJUnit(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	junitPath := filepath.Join(dir, "out", "junit.xml")
	out, errOut := capture(t)
	t.Cleanup(func() { _ = os.Unsetenv("CRESTLOAD_GATE_ENV") })
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-threshold", "qps>=0", "-var", "foo=bar", "-env", "CRESTLOAD_GATE_ENV=1",
		"-json", "-report-junit", junitPath, "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v (stderr=%q)", err, errOut.String())
	}
	var report model.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("stdout is not pure JSON: %v (%q)", err, out.String())
	}
	if len(report.Thresholds) != 1 || !report.Thresholds[0].Passed {
		t.Fatalf("thresholds = %+v", report.Thresholds)
	}
	if report.Config.Variables["foo"] != "bar" {
		t.Fatalf("variables = %+v", report.Config.Variables)
	}
	if os.Getenv("CRESTLOAD_GATE_ENV") != "1" {
		t.Fatal("--env was not applied")
	}
	data, err := os.ReadFile(junitPath)
	if err != nil {
		t.Fatalf("read junit: %v", err)
	}
	if !strings.Contains(string(data), "<testsuite") {
		t.Fatalf("junit = %q", string(data))
	}
}

func TestCmdRunGateExitCodes(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	baseArgs := []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-users", "2", "-spawn-rate", "100", "-duration", "1s", "-log-level", "error"}
	cases := []struct {
		name string
		hook func(*control.Manager, string) (model.Report, error)
		want int
	}{
		{
			name: "failed",
			hook: func(*control.Manager, string) (model.Report, error) {
				return model.Report{Snapshot: model.Snapshot{
					Status: model.RunStatusCompleted,
					Thresholds: []model.ThresholdResult{{
						Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 1},
						Passed:    false, Reason: "low",
					}},
				}}, nil
			},
			want: exitCodeThresholdFailed,
		},
		{
			name: "aborted",
			hook: func(*control.Manager, string) (model.Report, error) {
				return model.Report{Snapshot: model.Snapshot{Status: model.RunStatusCompleted, ThresholdAborted: true}}, nil
			},
			want: exitCodeThresholdAbort,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture(t)
			hook(t, &managerReport, tc.hook)
			err := cmdRun(context.Background(), baseArgs)
			if got := exitCodeOf(err); got != tc.want {
				t.Fatalf("exit code = %d, want %d (err=%v)", got, tc.want, err)
			}
		})
	}
}

func TestCmdRunGateFlagErrors(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	cases := []struct{ name, flag, value, want string }{
		{"bad threshold", "-threshold", "nonsense", "must look like"},
		{"bad var", "-var", "novalue", "invalid KEY=VALUE"},
		{"bad env", "-env", "=x", "invalid KEY=VALUE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture(t)
			err := cmdRun(context.Background(), []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), tc.flag, tc.value})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("cmdRun = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCmdRunJSONMarshalError(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	hook(t, &marshalIndent, func(any, string, string) ([]byte, error) { return nil, errors.New("marshal boom") })
	capture(t)
	err := cmdRun(context.Background(), []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-users", "2", "-spawn-rate", "100", "-duration", "1s", "-json", "-log-level", "error"})
	if err == nil || !strings.Contains(err.Error(), "marshal boom") {
		t.Fatalf("cmdRun = %v, want marshal boom", err)
	}
}

func TestCmdRunJUnitWriteError(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	blocker := writeTempFile(t, dir, "blocker", "x")
	capture(t)
	err := cmdRun(context.Background(), []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-users", "2", "-spawn-rate", "100", "-duration", "1s", "-report-junit", filepath.Join(blocker, "junit.xml"), "-log-level", "error"})
	if err == nil {
		t.Fatal("cmdRun(junit error) = nil, want error")
	}
}
