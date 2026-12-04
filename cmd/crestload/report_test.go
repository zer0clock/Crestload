package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestPrintSnapshot(t *testing.T) {
	out, _ := capture(t)
	printSnapshot(model.Snapshot{
		ElapsedSeconds: 1,
		Users:          model.UsersSnapshot{Active: 2},
		QPS:            model.Rate{Current: 12.5},
	})
	if !strings.Contains(out.String(), "users=2") || !strings.Contains(out.String(), "health=") {
		t.Fatalf("printSnapshot stdout = %q", out.String())
	}
	if strings.Contains(out.String(), "host:") {
		t.Fatalf("printSnapshot without system should not print host line: %q", out.String())
	}
	printSnapshot(model.Snapshot{Generator: model.GeneratorSnapshot{System: &model.SystemSnapshot{CPU: model.SystemCPU{Total: 0.5}, Memory: model.SystemMemory{UsedPercent: 0.25}}}})
	if !strings.Contains(out.String(), "host: cpu=") {
		t.Fatalf("printSnapshot with system missing host line: %q", out.String())
	}
}

func TestPrintFinalErrorsNone(t *testing.T) {
	out, _ := capture(t)
	printFinal(model.Report{Snapshot: model.Snapshot{Status: model.RunStatusCompleted}})
	got := out.String()
	if !strings.Contains(got, "status: completed") {
		t.Fatalf("printFinal missing status: %q", got)
	}
	if !strings.Contains(got, "errors: none") {
		t.Fatalf("printFinal missing errors none: %q", got)
	}
}

func TestPrintFinalFull(t *testing.T) {
	out, _ := capture(t)
	errs := make([]model.ErrorStat, 0, 12)
	for i := 0; i < 12; i++ {
		errs = append(errs, model.ErrorStat{Class: "cf", Side: "target", Count: 3, Message: strings.Repeat("m", 200)})
	}
	report := model.Report{Snapshot: model.Snapshot{
		Status:         model.RunStatusFailed,
		ElapsedSeconds: 2.5,
		Generator: model.GeneratorSnapshot{State: model.HealthWarn, System: &model.SystemSnapshot{
			Health: model.HealthWarn, Warnings: []string{"low disk"},
		}},
		Quality: model.Quality{GeneratorLimited: true, Notes: []string{"note one"}},
		Errors:  errs,
	}}
	printFinal(report)
	got := out.String()
	if !strings.Contains(got, "status: failed") || !strings.Contains(got, "host warning: low disk") || !strings.Contains(got, "note: note one") {
		t.Fatalf("printFinal missing sections: %q", got)
	}
	if strings.Count(got, "error: class=") != 10 {
		t.Fatalf("printFinal error lines = %d, want 10 (max): %q", strings.Count(got, "error: class="), got)
	}
	if !strings.Contains(got, "...") {
		t.Fatalf("printFinal long message was not truncated: %q", got)
	}
}

func TestPrintFinalShortError(t *testing.T) {
	out, _ := capture(t)
	printFinal(model.Report{Snapshot: model.Snapshot{
		Status: model.RunStatusCompleted,
		Errors: []model.ErrorStat{{Class: "cf", Side: "target", Count: 1, Message: "short message"}},
	}})
	got := out.String()
	if !strings.Contains(got, "short message") || strings.Contains(got, "short message...") {
		t.Fatalf("printFinal short message handling wrong: %q", got)
	}
}

func TestWriteReportFileSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.json")
	if err := writeReportFile(path, model.Report{Snapshot: model.Snapshot{RunID: "run_1"}}); err != nil {
		t.Fatalf("writeReportFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var got model.Report
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if got.RunID != "run_1" {
		t.Fatalf("report RunID = %q, want run_1", got.RunID)
	}
}

func TestWriteReportFileMarshalError(t *testing.T) {
	hook(t, &marshalIndent, func(any, string, string) ([]byte, error) { return nil, errors.New("marshal boom") })
	path := filepath.Join(t.TempDir(), "report.json")
	if err := writeReportFile(path, model.Report{}); err == nil || !strings.Contains(err.Error(), "marshal boom") {
		t.Fatalf("writeReportFile marshal error = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("report file should not exist after marshal error")
	}
}

func TestWriteReportFileMkdirError(t *testing.T) {
	blocker := writeTempFile(t, t.TempDir(), "blocker", "x")
	if err := writeReportFile(filepath.Join(blocker, "report.json"), model.Report{}); err == nil {
		t.Fatal("writeReportFile with file parent = nil error, want mkdir error")
	}
}

func TestWriteReportFileWriteError(t *testing.T) {
	if err := writeReportFile(t.TempDir(), model.Report{}); err == nil {
		t.Fatal("writeReportFile(directory) = nil error, want write error")
	}
}
