package runtime

import (
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestValidateDialects(t *testing.T) {
	if r := Validate(model.ScriptTypeYAML, "version: 1\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n"); !r.Valid {
		t.Fatalf("valid yaml rejected: %+v", r)
	}
	if r := Validate(model.ScriptTypeYAML, "version: 1\nflows: []\n"); r.Valid {
		t.Fatalf("invalid yaml accepted")
	}
	star := "def t(ctx):\n    pass\nadd_task(\"t\", t)\n"
	if r := Validate(model.ScriptTypeStarlark, star); !r.Valid {
		t.Fatalf("valid starlark rejected: %+v", r)
	}
	if r := Validate(model.ScriptTypeStarlark, "def broken(:"); r.Valid {
		t.Fatalf("invalid starlark accepted")
	}
	if r := Validate(model.ScriptType("unknown"), "x"); r.Valid {
		t.Fatalf("unknown type accepted")
	}
}

func TestCompileYAMLBaseURL(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	src := "version: 1\ndefaults:\n  base_url: \"{{env.CRESTLOAD_TEST_BASE|http://127.0.0.1:1234}}\"\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n"
	compiled, err := Compile(model.Script{Name: "demo", Type: model.ScriptTypeYAML, Content: src}, cfg, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if compiled.BaseURL() != "http://127.0.0.1:1234" {
		t.Fatalf("base url = %q", compiled.BaseURL())
	}
	if compiled.Info().Name != "demo" || compiled.Info().Hash == "" || compiled.Content() == "" {
		t.Fatalf("bad info: %+v", compiled.Info())
	}
	if compiled.Summary().Requests != 1 {
		t.Fatalf("summary = %+v", compiled.Summary())
	}
	if _, err := compiled.NewFactory(cfg, "run-1"); err != nil {
		t.Fatal(err)
	}
	override := cfg
	override.BaseURL = "http://127.0.0.1:4321/"
	compiled, err = Compile(model.Script{Name: "demo", Type: model.ScriptTypeYAML, Content: src}, override, nil)
	if err != nil || compiled.BaseURL() != "http://127.0.0.1:4321" {
		t.Fatalf("override base url: %q %v", compiled.BaseURL(), err)
	}
}

func TestCompileYAMLMissingBaseURL(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	src := "version: 1\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n"
	if _, err := Compile(model.Script{Name: "demo", Type: model.ScriptTypeYAML, Content: src}, cfg, nil); err == nil {
		t.Fatal("expected missing base_url error")
	}
	if _, err := Compile(model.Script{Type: model.ScriptTypeYAML, Content: ""}, cfg, nil); err == nil {
		t.Fatal("expected empty content error")
	}
}

func TestCompileStarlark(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = "http://127.0.0.1:9999"
	cfg.Normalize()
	star := "def t(ctx):\n    pass\nadd_task(\"t\", t)\n"
	compiled, err := Compile(model.Script{Name: "star", Type: model.ScriptTypeStarlark, Content: star}, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Summary().Tasks != 1 || compiled.BaseURL() != "http://127.0.0.1:9999" {
		t.Fatalf("bad compiled: %+v %q", compiled.Summary(), compiled.BaseURL())
	}
	if _, err := compiled.NewFactory(cfg, "run-star"); err != nil {
		t.Fatal(err)
	}
	cfg.BaseURL = ""
	if _, err := Compile(model.Script{Name: "star", Type: model.ScriptTypeStarlark, Content: star}, cfg, nil); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("expected base_url error, got %v", err)
	}
}
