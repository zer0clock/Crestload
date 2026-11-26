package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// capture redirects the CLI writers to buffers for the duration of the test and
// returns the stdout and stderr buffers.
func capture(t *testing.T) (*bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	oldOut, oldErr := stdout, stderr
	stdout, stderr = &out, &errOut
	t.Cleanup(func() { stdout, stderr = oldOut, oldErr })
	return &out, &errOut
}

// hook temporarily overrides one injectable package hook and restores it when
// the test finishes.
func hook[T any](t *testing.T, target *T, value T) {
	t.Helper()
	old := *target
	*target = value
	t.Cleanup(func() { *target = old })
}

// writeTempFile writes content to dir/name (creating parent dirs) and returns
// the absolute path.
func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// scenarioYAML returns a minimal valid YAML scenario targeting baseURL.
func scenarioYAML(baseURL string) string {
	return fmt.Sprintf(`version: 1
name: e2e
defaults:
  base_url: %s
  timeout_ms: 2000
flows:
  - name: flow
    weight: 1
    steps:
      - request:
          name: GET /ok
          method: GET
          path: /ok
          expect: {status: 200}
`, baseURL)
}
