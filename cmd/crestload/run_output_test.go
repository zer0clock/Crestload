package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write boom") }

func TestCmdRunJSONStdoutWriteError(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	capture(t)
	stdout = failingWriter{}
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-json", "-log-level", "error",
	})
	if err == nil || !strings.Contains(err.Error(), "write boom") {
		t.Fatalf("cmdRun = %v, want write boom", err)
	}
}

func TestCmdRunHTMLWrittenLine(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	htmlPath := filepath.Join(dir, "report.html")
	out, _ := capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-report-html", htmlPath, "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v", err)
	}
	if !strings.Contains(out.String(), "html report written to") {
		t.Fatalf("stdout = %q", out.String())
	}
	blocker := writeTempFile(t, dir, "blocker", "x")
	if err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-report-html", filepath.Join(blocker, "report.html"), "-log-level", "error",
	}); err == nil {
		t.Fatal("cmdRun(html error) = nil, want error")
	}
}

func TestCmdRunJUnitWrittenLine(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	junitPath := filepath.Join(dir, "junit.xml")
	out, _ := capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-report-junit", junitPath, "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v", err)
	}
	if !strings.Contains(out.String(), "junit report written to") {
		t.Fatalf("stdout = %q", out.String())
	}
}
