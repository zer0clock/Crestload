package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/control"
	"crestload/internal/engine"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestCmdImportFlagParseError(t *testing.T) {
	capture(t)
	if code := cmdImport([]string{"--bogus"}); code != exitCodeUsage {
		t.Fatalf("code = %d", code)
	}
}

func TestCmdImportStdin(t *testing.T) {
	old := stdinReader
	stdinReader = strings.NewReader("curl https://x/a")
	t.Cleanup(func() { stdinReader = old })
	out, _ := capture(t)
	if code := cmdImport([]string{"--from", "curl", "--file", "-"}); code != exitCodeOK {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(out.String(), "imported-curl") {
		t.Fatalf("stdout = %q", out.String())
	}
	stdinReader = errorReader{}
	capture(t)
	if code := cmdImport([]string{"--from", "curl", "--file", "-"}); code != exitCodeFailure {
		t.Fatalf("stdin error code = %d", code)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("stdin boom") }

func TestCmdImportOutputErrors(t *testing.T) {
	dir := t.TempDir()
	source := writeTempFile(t, dir, "req.txt", "curl https://x/a")
	capture(t)
	stdout = failingWriter{}
	if code := cmdImport([]string{"--from", "curl", "--file", source}); code != exitCodeFailure {
		t.Fatalf("stdout write error code = %d", code)
	}
	if code := cmdImport([]string{"--from", "curl", "--file", source, "--out", dir}); code != exitCodeFailure {
		t.Fatalf("write to directory code = %d", code)
	}
}

func TestValidatePrintPlanUnsupported(t *testing.T) {
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "plan.yaml", scenarioYAML("http://127.0.0.1:1"))
	hook(t, &compile, func(model.Script, model.RunConfig) (control.Runtime, error) {
		return stubPlanRuntime{}, nil
	})
	capture(t)
	if code := cmdValidate([]string{"-f", scenario, "--print-plan"}); code != 1 {
		t.Fatalf("unsupported plan code = %d", code)
	}
}

type stubPlanRuntime struct{}

func (stubPlanRuntime) Info() model.ScriptInfo                    { return model.ScriptInfo{} }
func (stubPlanRuntime) Summary() model.ValidationSummary          { return model.ValidationSummary{} }
func (stubPlanRuntime) Content() string                           { return "" }
func (stubPlanRuntime) BaseURL() string                           { return "" }
func (stubPlanRuntime) RequiresBaseURL() bool                     { return false }
func (stubPlanRuntime) Thresholds() []model.Threshold             { return nil }
func (stubPlanRuntime) RenderSummary() (map[string]string, error) { return nil, nil }
func (stubPlanRuntime) NewFactory(model.RunConfig, string) (engine.Factory, error) {
	return nil, nil
}

func TestValidatePrintPlanEncodeError(t *testing.T) {
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "plan.yaml", scenarioYAML("http://127.0.0.1:1"))
	capture(t)
	stdout = failingWriter{}
	if code := cmdValidate([]string{"-f", scenario, "--print-plan", "--base-url", "http://127.0.0.1:1"}); code != 1 {
		t.Fatalf("encode error code = %d", code)
	}
	_ = os.Stdout
}

func TestCmdImportValidationFailure(t *testing.T) {
	dir := t.TempDir()
	source := writeTempFile(t, dir, "req.txt", "curl https://x/a")
	hook(t, &parseScenario, func([]byte) (*scenario.Scenario, error) { return nil, errors.New("generated invalid") })
	capture(t)
	if code := cmdImport([]string{"--from", "curl", "--file", source}); code != exitCodeFailure {
		t.Fatalf("validation failure code = %d", code)
	}
}

func TestRealMainImport(t *testing.T) {
	dir := t.TempDir()
	source := writeTempFile(t, dir, "req.txt", "curl https://x/a")
	outPath := filepath.Join(dir, "out.yaml")
	capture(t)
	if code := realMain(t.Context(), []string{"import", "--from", "curl", "--file", source, "--out", outPath}); code != 0 {
		t.Fatalf("realMain import code = %d", code)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("generated file: %v", err)
	}
}
