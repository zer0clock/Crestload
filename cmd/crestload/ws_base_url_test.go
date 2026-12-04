package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

const wsBasePlanScenario = `version: 2
name: ws-plan
defaults:
  base_url: http://127.0.0.1:1
endpoints:
  - name: http
    protocol: http
    http: {path: /x}
  - name: ws
    protocol: websocket
    websocket: {url: "ws://127.0.0.1:2/ws", send: hi}
transactions:
  - name: t
    steps: [{endpoint: http}, {endpoint: ws}]
`

func TestCmdValidatePrintPlanWSBaseURL(t *testing.T) {
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "ws.yaml", wsBasePlanScenario)
	out, errOut := capture(t)
	code := cmdValidate([]string{
		"-f", scenario, "--print-plan",
		"--base-url", "http://127.0.0.1:1",
		"--ws-base-url", "ws://127.0.0.1:2",
	})
	if code != 0 {
		t.Fatalf("code = %d stderr = %s", code, errOut.String())
	}
	var plan map[string]any
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("plan json: %v (%s)", err, out.String())
	}
	if plan["ws_base_url"] != "ws://127.0.0.1:2" {
		t.Fatalf("plan ws_base_url = %v", plan["ws_base_url"])
	}
}

func TestCmdValidatePrintPlanInvalidWSBaseURL(t *testing.T) {
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "ws.yaml", wsBasePlanScenario)
	_, errOut := capture(t)
	code := cmdValidate([]string{
		"-f", scenario, "--print-plan",
		"--base-url", "http://127.0.0.1:1",
		"--ws-base-url", "http://127.0.0.1:2",
	})
	if code != 1 || !strings.Contains(errOut.String(), "ws_base_url") {
		t.Fatalf("code = %d stderr = %s", code, errOut.String())
	}
}

func TestCmdRunWSBaseURL(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	out, errOut := capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "1", "-spawn-rate", "1", "-duration", "1s",
		"-ws-base-url", "ws://127.0.0.1:1", "-json", "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v (stderr=%s)", err, errOut.String())
	}
	var report model.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("report json: %v (%s)", err, out.String())
	}
	if report.Config.WSBaseURL != "ws://127.0.0.1:1" {
		t.Fatalf("config.ws_base_url = %q", report.Config.WSBaseURL)
	}
}

func TestCmdRunInvalidWSBaseURL(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "1", "-duration", "1s",
		"-ws-base-url", "http://127.0.0.1:1",
	})
	if err == nil || !strings.Contains(err.Error(), "ws_base_url") {
		t.Fatalf("err = %v", err)
	}
}

func TestUsageIncludesWSBaseURL(t *testing.T) {
	var buf strings.Builder
	printUsage(&buf)
	if !strings.Contains(buf.String(), "--ws-base-url") {
		t.Fatalf("usage missing --ws-base-url: %s", buf.String())
	}
}
