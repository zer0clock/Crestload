package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func writeReportJSON(t *testing.T, dir, name string, report model.Report) string {
	t.Helper()
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	return writeTempFile(t, dir, name, string(data))
}

func compareReports() (model.Report, model.Report) {
	base := model.Report{SchemaVersion: model.ReportSchemaVersion, Snapshot: model.Snapshot{
		RunID: "base", Status: model.RunStatusCompleted,
		Script:  model.ScriptInfo{Name: "s", Hash: "sha256:s"},
		QPS:     model.Rate{Avg: 1000, FailureRate: 0.01},
		TPS:     model.Rate{Avg: 100},
		Latency: model.LatencySnapshot{Request: model.Quantiles{P95MS: 50, P99MS: 80}},
	}}
	next := base
	next.RunID = "next"
	return base, next
}

func TestRealMainCompare(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	out, _ := capture(t)
	if code := realMain(context.Background(), []string{"compare", "--base", basePath, "--new", nextPath}); code != exitCodeOK {
		t.Fatalf("realMain compare = %d", code)
	}
	if !strings.Contains(out.String(), "no regressions") {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestCmdCompareNoRegression(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	next.QPS.Avg = 1100
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	out, _ := capture(t)
	code := cmdCompare([]string{"--base", basePath, "--new", nextPath})
	if code != exitCodeOK {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(out.String(), "no regressions detected") {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestCmdCompareRegressionFails(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	next.QPS.Avg = 500
	next.Latency.Request.P95MS = 200
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	out, _ := capture(t)
	code := cmdCompare([]string{"--base", basePath, "--new", nextPath, "--max-regress-pct", "5", "--fail-on-regression"})
	if code != exitCodeThresholdFailed {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(out.String(), "regressions:") {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestCmdCompareJSON(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	next.QPS.Avg = 1500
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	out, _ := capture(t)
	if code := cmdCompare([]string{"--base", basePath, "--new", nextPath, "--json"}); code != exitCodeOK {
		t.Fatalf("code = %d", code)
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("stdout not JSON: %v (%q)", err, out.String())
	}
	if result["base_run_id"] != "base" || result["next_run_id"] != "next" {
		t.Fatalf("result = %+v", result)
	}
}

func TestCmdCompareErrors(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	badJSON := writeTempFile(t, dir, "bad.json", "{")
	capture(t)
	cases := []struct {
		args []string
		want int
	}{
		{[]string{}, exitCodeUsage},
		{[]string{"--nope"}, exitCodeUsage},
		{[]string{"--base", basePath}, exitCodeUsage},
		{[]string{"--base", filepath.Join(dir, "missing.json"), "--new", nextPath}, exitCodeFailure},
		{[]string{"--base", badJSON, "--new", nextPath}, exitCodeFailure},
		{[]string{"--base", basePath, "--new", filepath.Join(dir, "missing.json")}, exitCodeFailure},
	}
	for _, tc := range cases {
		if code := cmdCompare(tc.args); code != tc.want {
			t.Fatalf("cmdCompare(%v) = %d, want %d", tc.args, code, tc.want)
		}
	}
}

func TestCmdCompareJSONMarshalError(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	hook(t, &marshalIndent, func(any, string, string) ([]byte, error) { return nil, errors.New("boom") })
	capture(t)
	if code := cmdCompare([]string{"--base", basePath, "--new", nextPath, "--json"}); code != exitCodeFailure {
		t.Fatalf("code = %d", code)
	}
}

func TestCmdCompareJSONWriteError(t *testing.T) {
	dir := t.TempDir()
	base, next := compareReports()
	basePath := writeReportJSON(t, dir, "base.json", base)
	nextPath := writeReportJSON(t, dir, "next.json", next)
	capture(t)
	stdout = failingWriter{}
	if code := cmdCompare([]string{"--base", basePath, "--new", nextPath, "--json"}); code != exitCodeFailure {
		t.Fatalf("code = %d", code)
	}
	_ = os.Stdout
}
