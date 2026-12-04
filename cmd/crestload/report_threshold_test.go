package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestPrintThresholds(t *testing.T) {
	out, _ := capture(t)
	printThresholds(model.Report{})
	if out.Len() != 0 {
		t.Fatalf("empty thresholds printed %q", out.String())
	}
	printThresholds(model.Report{Snapshot: model.Snapshot{
		Thresholds: []model.ThresholdResult{
			{Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 10}, Actual: 20, Passed: true},
			{Threshold: model.Threshold{Scope: "request", Name: "GET /x", Stat: "p95", Op: "lt", Value: 100}, Actual: 200, Passed: false, Reason: "too slow"},
		},
		ThresholdAborted: true,
	}})
	got := out.String()
	if !strings.Contains(got, "PASS qps") || !strings.Contains(got, "FAIL request:GET /x.p95") {
		t.Fatalf("printThresholds = %q", got)
	}
	if !strings.Contains(got, "aborted by a failing threshold") {
		t.Fatalf("aborted note missing: %q", got)
	}
}

func TestWriteHTMLFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.html")
	report := model.Report{Snapshot: model.Snapshot{RunID: "run_1", Status: model.RunStatusCompleted}}
	if err := writeHTMLFile(path, report); err != nil {
		t.Fatalf("writeHTMLFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "<!doctype html>") {
		t.Fatalf("html content = %q", string(data))
	}
	blocker := writeTempFile(t, t.TempDir(), "blocker", "x")
	if err := writeHTMLFile(filepath.Join(blocker, "report.html"), report); err == nil {
		t.Fatal("writeHTMLFile under a file = nil, want mkdir error")
	}
	if err := writeHTMLFile(t.TempDir(), report); err == nil {
		t.Fatal("writeHTMLFile(directory) = nil, want write error")
	}
}

func TestWriteJUnitFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "junit.xml")
	report := model.Report{Snapshot: model.Snapshot{RunID: "run_1", Status: model.RunStatusCompleted}}
	if err := writeJUnitFile(path, report); err != nil {
		t.Fatalf("writeJUnitFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "<testsuite") || !strings.Contains(string(data), "run.completed") {
		t.Fatalf("junit content = %q", string(data))
	}
	if err := writeJUnitFile(t.TempDir(), report); err == nil {
		t.Fatal("writeJUnitFile(directory) = nil, want error")
	}
}
