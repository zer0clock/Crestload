package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// covHost is a minimal exec.Host used to exercise the Starlark executor wiring.
type covHost struct {
	vuid    int
	baseURL string
	vars    map[string]string
	reqs    []*exec.HTTPRequest
}

func newCovHost(vuid int, baseURL string) *covHost {
	return &covHost{vuid: vuid, baseURL: baseURL, vars: map[string]string{}}
}

func (h *covHost) VUID() int               { return h.vuid }
func (h *covHost) Iteration() int64        { return 0 }
func (h *covHost) Vars() map[string]string { return h.vars }
func (h *covHost) BaseURL() string         { return h.baseURL }

func (h *covHost) Do(_ context.Context, req *exec.HTTPRequest) *exec.HTTPResponse {
	h.reqs = append(h.reqs, req)
	return &exec.HTTPResponse{
		Status:  200,
		Header:  map[string][]string{"Content-Type": {"application/json"}},
		Body:    []byte("{}"),
		Outcome: model.OutcomeSuccess,
	}
}

func (h *covHost) BeginTransaction(context.Context, string) error { return nil }
func (h *covHost) EndTransaction(context.Context, model.Outcome)  {}
func (h *covHost) RecordAutoTransaction(context.Context, string, time.Time, model.Outcome) {
}
func (h *covHost) TransactionsStarted() int                      { return 0 }
func (h *covHost) RecordCustom(name, kind string, value float64) {}

func (h *covHost) RecordScriptError(context.Context, string, error) {}
func (h *covHost) Logf(context.Context, string, ...any)             {}

func TestCompileErrorPaths(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = "http://127.0.0.1:1"
	cfg.Normalize()
	validBase := func(string) string { return "" }

	t.Run("yaml parse after base url override", func(t *testing.T) {
		src := model.Script{Name: "bad", Type: model.ScriptTypeYAML, Content: "version: [broken"}
		if _, err := Compile(src, cfg, validBase); err == nil || !strings.Contains(err.Error(), "line") {
			t.Fatalf("Compile error = %v, want YAML decode error", err)
		}
	})
	t.Run("starlark compile after base url override", func(t *testing.T) {
		src := model.Script{Name: "bad", Type: model.ScriptTypeStarlark, Content: "def broken(:"}
		if _, err := Compile(src, cfg, validBase); err == nil {
			t.Fatal("expected Starlark compile error")
		}
	})
	t.Run("unsupported script type", func(t *testing.T) {
		src := model.Script{Name: "bad", Type: model.ScriptType("python"), Content: "print(1)"}
		_, err := Compile(src, cfg, validBase)
		if err == nil || !strings.Contains(err.Error(), "unsupported script type") {
			t.Fatalf("Compile error = %v, want unsupported type", err)
		}
	})
}

func TestResolveBaseURLErrorPaths(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = ""
	cfg.Normalize()
	emptyEnv := func(string) string { return "" }

	if _, err := Compile(model.Script{
		Name: "bad", Type: model.ScriptTypeYAML, Content: "version: [broken",
	}, cfg, emptyEnv); err == nil || !strings.Contains(err.Error(), "yaml") {
		t.Fatalf("parse error = %v, want YAML diagnostics", err)
	}

	renderErr := "version: 1\ndefaults:\n  base_url: \"{{env.CRESTLOAD_MISSING_ENV_XYZ}}\"\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n"
	if _, err := Compile(model.Script{
		Name: "render", Type: model.ScriptTypeYAML, Content: renderErr,
	}, cfg, emptyEnv); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("render error = %v, want base_url template failure", err)
	}

	blank := "version: 1\ndefaults:\n  base_url: \"{{env.CRESTLOAD_MISSING_ENV_XYZ|   }}\"\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n"
	_, err := Compile(model.Script{Name: "blank", Type: model.ScriptTypeYAML, Content: blank}, cfg, emptyEnv)
	if err == nil || err.Error() != "base_url is required" {
		t.Fatalf("blank base url error = %v, want plain required error", err)
	}
}

func TestNewFactoryNotCompiled(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	if _, err := (&Compiled{}).NewFactory(cfg, "run-none"); err == nil || !strings.Contains(err.Error(), "not compiled") {
		t.Fatalf("NewFactory error = %v, want not compiled", err)
	}
}

func TestStarlarkFactoryExecutorLifecycle(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = "http://127.0.0.1:9876"
	cfg.Normalize()
	star := "def t(ctx):\n    http.get(\"/ping\")\nadd_task(\"t\", t)\n"
	compiled, err := Compile(model.Script{Name: "star", Type: model.ScriptTypeStarlark, Content: star}, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	factory, err := compiled.NewFactory(cfg, "run-star")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := factory.(*starlarkFactory); !ok {
		t.Fatalf("factory = %T, want *starlarkFactory", factory)
	}
	host := newCovHost(3, "http://127.0.0.1:9876")
	ex, err := factory.NewVU(3, host)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := ex.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := ex.Iterate(ctx); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	ex.Stop(ctx)
	if len(host.reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(host.reqs))
	}
	if host.reqs[0].URL != "http://127.0.0.1:9876/ping" {
		t.Fatalf("request url = %q", host.reqs[0].URL)
	}
}
