package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCmdImportHAR(t *testing.T) {
	dir := t.TempDir()
	har := writeTempFile(t, dir, "site.har", `{"log":{"entries":[{"request":{"method":"GET","url":"https://api.example.com/v1/items","headers":[{"name":"Accept","value":"application/json"}]}}]}}`)
	outPath := filepath.Join(dir, "nested", "scenario.yaml")
	out, _ := capture(t)
	if code := cmdImport([]string{"--from", "har", "--file", har, "--out", outPath}); code != exitCodeOK {
		t.Fatalf("code = %d stdout=%q", code, out.String())
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "imported-har") {
		t.Fatalf("yaml = %s", data)
	}
}

func TestCmdImportStdoutAndErrors(t *testing.T) {
	dir := t.TempDir()
	curlFile := writeTempFile(t, dir, "req.txt", "curl -X GET https://api.example.com/v1/ping")
	out, _ := capture(t)
	if code := cmdImport([]string{"--from", "curl", "--file", curlFile}); code != exitCodeOK {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(out.String(), "imported-curl") {
		t.Fatalf("stdout = %q", out.String())
	}
	capture(t)
	if code := cmdImport(nil); code != exitCodeUsage {
		t.Fatalf("missing flags code = %d", code)
	}
	if code := cmdImport([]string{"--from", "nope", "--file", curlFile}); code != exitCodeFailure {
		t.Fatalf("bad format code = %d", code)
	}
	if code := cmdImport([]string{"--from", "curl", "--file", filepath.Join(dir, "missing")}); code != exitCodeFailure {
		t.Fatalf("missing file code = %d", code)
	}
	if code := cmdImport([]string{"--from", "curl", "--file", writeTempFile(t, dir, "bad.txt", "not curl")}); code != exitCodeFailure {
		t.Fatalf("bad curl code = %d", code)
	}
	blocker := writeTempFile(t, dir, "blocker", "x")
	capture(t)
	if code := cmdImport([]string{"--from", "curl", "--file", curlFile, "--out", filepath.Join(blocker, "out.yaml")}); code != exitCodeFailure {
		t.Fatalf("bad out path code = %d", code)
	}
}

func TestCmdValidatePrintPlan(t *testing.T) {
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "plan.yaml", scenarioYAML("http://127.0.0.1:1"))
	out, _ := capture(t)
	if code := cmdValidate([]string{"-f", scenario, "--print-plan", "--base-url", "http://127.0.0.1:1"}); code != 0 {
		t.Fatalf("code = %d", code)
	}
	var plan map[string]any
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("plan json: %v (%q)", err, out.String())
	}
	if plan["kind"] != "yaml" {
		t.Fatalf("plan = %+v", plan)
	}
	star := writeTempFile(t, dir, "plan.star", `def ping():
    pass
add_task("ping", ping)
`)
	out.Reset()
	if code := cmdValidate([]string{"-f", star, "--print-plan", "--base-url", "http://127.0.0.1:1"}); code != 0 {
		t.Fatalf("starlark plan code = %d", code)
	}
	if !strings.Contains(out.String(), "starlark") {
		t.Fatalf("starlark plan = %q", out.String())
	}
	out.Reset()
	bad := writeTempFile(t, dir, "bad.yaml", "flows: [")
	if code := cmdValidate([]string{"-f", bad, "--print-plan"}); code != 1 {
		t.Fatalf("bad plan code = %d", code)
	}
}
