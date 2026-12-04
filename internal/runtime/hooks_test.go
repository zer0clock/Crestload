package runtime

import (
	"context"
	"testing"

	"crestload/internal/engine"
	"crestload/internal/model"
)

func TestStarlarkLifecycleAndSummary(t *testing.T) {
	content := `
def setup():
    pass

def teardown():
    pass

def summary():
    return {"report.md": "hello"}

def task():
    pass
add_setup(setup)
add_teardown(teardown)
add_summary(summary)
add_task("task", task)
`
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	compiled, err := Compile(model.Script{Name: "hooks", Type: model.ScriptTypeStarlark, Content: content}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	factory, err := compiled.NewFactory(cfg, "run")
	if err != nil {
		t.Fatalf("NewFactory: %v", err)
	}
	hooks, ok := factory.(engine.LifecycleHooks)
	if !ok {
		t.Fatal("starlark factory does not implement lifecycle hooks")
	}
	if err := hooks.Setup(context.Background(), nil); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := hooks.Teardown(context.Background(), nil); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	artifacts, err := compiled.RenderSummary()
	if err != nil || artifacts["report.md"] != "hello" {
		t.Fatalf("artifacts = %v %v", artifacts, err)
	}
}

func TestYAMLCompiledHasNoSummary(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	content := `version: 1
flows:
  - name: f
    steps:
      - request: {path: /x}
`
	compiled, err := Compile(model.Script{Name: "y", Type: model.ScriptTypeYAML, Content: content}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	artifacts, err := compiled.RenderSummary()
	if err != nil || artifacts != nil {
		t.Fatalf("yaml summary = %v %v", artifacts, err)
	}
	factory, err := compiled.NewFactory(cfg, "run")
	if err != nil {
		t.Fatalf("NewFactory: %v", err)
	}
	if _, ok := factory.(engine.LifecycleHooks); ok {
		t.Fatal("yaml factory unexpectedly implements lifecycle hooks")
	}
}
