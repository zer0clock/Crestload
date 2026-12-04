package control

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/model"
	"crestload/internal/store"
)

// stubRuntime lets tests vary Info/BaseURL/factory behaviour without a real
// compiled scenario.
type stubRuntime struct {
	info            model.ScriptInfo
	content         string
	baseURL         string
	optionalBaseURL bool
	factory         engine.Factory
	factoryErr      error
	nilFactory      bool
}

func (r stubRuntime) Info() model.ScriptInfo                    { return r.info }
func (r stubRuntime) Summary() model.ValidationSummary          { return model.ValidationSummary{} }
func (r stubRuntime) Content() string                           { return r.content }
func (r stubRuntime) BaseURL() string                           { return r.baseURL }
func (r stubRuntime) RequiresBaseURL() bool                     { return !r.optionalBaseURL }
func (r stubRuntime) Thresholds() []model.Threshold             { return nil }
func (x stubRuntime) RenderSummary() (map[string]string, error) { return nil, nil }
func (r stubRuntime) NewFactory(model.RunConfig, string) (engine.Factory, error) {
	if r.factoryErr != nil {
		return nil, r.factoryErr
	}
	if r.nilFactory {
		return nil, nil
	}
	if r.factory != nil {
		return r.factory, nil
	}
	return fakeFactory{}, nil
}

// silentHealth reports an unclassified generator state so the manager has to
// fall back to an explicit ok state.
type silentHealth struct{ limited bool }

func (h silentHealth) Sample(time.Time) model.GeneratorSnapshot {
	return model.GeneratorSnapshot{CPU: 0.1}
}
func (h silentHealth) Current() model.GeneratorSnapshot {
	return model.GeneratorSnapshot{CPU: 0.1}
}
func (h silentHealth) Limited() bool            { return h.limited }
func (h silentHealth) State() model.HealthState { return "" }

func newConfiguredManager(t *testing.T, configure func(*Deps)) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Store: st,
		NewCollector: func(CollectorOptions) Collector {
			return newFakeCollector()
		},
		NewHealth: func(HealthOptions) HealthMonitor { return fakeHealth{} },
		Preflight: func(model.RunConfig, string) []model.PreflightWarning {
			return []model.PreflightWarning{
				{Level: "warn", Code: "preflight", Message: "preflight warning"},
				{Level: "info", Code: "noise", Message: "informational"},
			}
		},
		Environment: func() model.Environment { return model.Environment{Hostname: "unit-host"} },
		Host: func() (model.SystemSnapshot, bool) {
			return model.SystemSnapshot{Health: model.HealthOK, CPU: model.SystemCPU{Total: 0.2}}, true
		},
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		TickInterval: 20 * time.Millisecond,
	}
	if configure != nil {
		configure(&deps)
	}
	mgr, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return mgr, st
}

func quickConfig() model.RunConfig {
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 100
	cfg.DurationSeconds = 0
	cfg.Normalize()
	return cfg
}

func TestNewRequiresFactoriesAndDefaults(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New without factories must fail")
	}
	if _, err := New(Deps{NewCollector: func(CollectorOptions) Collector { return newFakeCollector() }}); err == nil {
		t.Fatal("New without a health factory must fail")
	}
	mgr, err := New(Deps{
		NewCollector: func(CollectorOptions) Collector { return newFakeCollector() },
		NewHealth:    func(HealthOptions) HealthMonitor { return fakeHealth{} },
	})
	if err != nil {
		t.Fatal(err)
	}
	if mgr.log != slog.Default() {
		t.Fatal("New must default the logger to slog.Default")
	}
	if mgr.deps.TickInterval != time.Second {
		t.Fatalf("default TickInterval = %v", mgr.deps.TickInterval)
	}
}

func TestStartRejectsNilRuntimeAndMissingBaseURL(t *testing.T) {
	mgr, _ := newConfiguredManager(t, nil)
	script := model.Script{ID: "scr_x", Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}
	if _, err := mgr.Start(context.Background(), quickConfig(), script, nil); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "nil runtime") {
		t.Fatalf("Start(nil runtime) error = %v", err)
	}
	if mgr.Active() != nil {
		t.Fatal("failed start left an active run")
	}
	if _, err := mgr.Start(context.Background(), quickConfig(), script, stubRuntime{}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("Start(missing base url) error = %v", err)
	}
}

func TestStartFallsBackToConfigURLAndScriptIdentity(t *testing.T) {
	mgr, _ := newConfiguredManager(t, nil)
	cfg := quickConfig()
	cfg.BaseURL = "http://127.0.0.1:1"
	script := model.Script{ID: "scr_x", Type: model.ScriptTypeYAML, Content: "version: 1"}
	snap, err := mgr.Start(context.Background(), cfg, script, stubRuntime{content: "version: 1"})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Name != "run" {
		t.Fatalf("fallback run name = %q, want run", snap.Name)
	}
	if snap.Script.ID != "scr_x" || snap.Script.Type != model.ScriptTypeYAML {
		t.Fatalf("fallback script info = %+v", snap.Script)
	}
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
}

func TestStartRuntimeFactoryErrors(t *testing.T) {
	mgr, _ := newConfiguredManager(t, nil)
	cfg := quickConfig()
	script := model.Script{ID: "scr_x", Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}
	if _, err := mgr.Start(context.Background(), cfg, script, stubRuntime{
		baseURL: "http://127.0.0.1:1", factoryErr: errors.New("factory broken"),
	}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "factory broken") {
		t.Fatalf("Start(factory error) = %v", err)
	}
	if _, err := mgr.Start(context.Background(), cfg, script, stubRuntime{
		baseURL: "http://127.0.0.1:1", nilFactory: true,
	}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "Factory is required") {
		t.Fatalf("Start(nil factory) = %v", err)
	}
	if mgr.Active() != nil {
		t.Fatal("failed start left an active run")
	}
}

func TestStartHealthThresholdsAndOkFallback(t *testing.T) {
	var gotHealth HealthOptions
	var gotDataDir string
	mgr, st := newConfiguredManager(t, func(d *Deps) {
		d.NewHealth = func(o HealthOptions) HealthMonitor {
			gotHealth = o
			return silentHealth{}
		}
		d.Preflight = func(_ model.RunConfig, dataDir string) []model.PreflightWarning {
			gotDataDir = dataDir
			return []model.PreflightWarning{
				{Level: "warn", Code: "w", Message: "warn note"},
				{Level: "debug", Code: "d", Message: "debug note"},
			}
		}
	})
	cfg := quickConfig()
	cfg.Health = &model.HealthThresholds{CPUWarn: 0.9}
	snap, err := mgr.Start(context.Background(), cfg, model.Script{ID: "scr_x", Name: "test", Type: model.ScriptTypeYAML, Content: "v"}, stubRuntime{baseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if gotHealth.Thresholds.CPUWarn != 0.9 {
		t.Fatalf("health thresholds not forwarded: %+v", gotHealth.Thresholds)
	}
	if gotDataDir != st.Root() {
		t.Fatalf("preflight data dir = %q, want %q", gotDataDir, st.Root())
	}
	if snap.Quality.HealthState != model.HealthOK {
		t.Fatalf("empty health state must fall back to ok, got %q", snap.Quality.HealthState)
	}
	if len(snap.Quality.Notes) != 1 || snap.Quality.Notes[0] != "warn note" {
		t.Fatalf("quality notes = %v", snap.Quality.Notes)
	}
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
}

func TestStartCreateRunFailureClearsReservation(t *testing.T) {
	mgr, st := newConfiguredManager(t, nil)
	if err := os.RemoveAll(filepath.Join(st.Root(), "runs")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Root(), "runs"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := mgr.Start(context.Background(), quickConfig(), model.Script{ID: "scr_x", Name: "test", Type: model.ScriptTypeYAML, Content: "v"}, stubRuntime{baseURL: "http://127.0.0.1:1"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Start with broken store error = %v", err)
	}
	if mgr.Active() != nil {
		t.Fatal("failed start left an active run")
	}
}
