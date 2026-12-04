package control

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/store"
)

// demandRuntime is a compiled runtime that also exposes a socket demand.
type demandRuntime struct {
	fakeRuntime
	demand model.SocketDemand
}

func (r demandRuntime) SocketDemand() model.SocketDemand { return r.demand }

func newPreflightManager(t *testing.T, withDemand bool, collected *[]model.SocketDemand) *Manager {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Store:        st,
		NewCollector: func(CollectorOptions) Collector { return newFakeCollector() },
		NewHealth:    func(HealthOptions) HealthMonitor { return fakeHealth{} },
		Preflight: func(model.RunConfig, string) []model.PreflightWarning {
			return []model.PreflightWarning{{Level: "warn", Code: "legacy"}}
		},
		Environment:  func() model.Environment { return model.Environment{Hostname: "test"} },
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		TickInterval: 25 * time.Millisecond,
	}
	if withDemand {
		deps.PreflightWithDemand = func(_ model.RunConfig, _ string, demand model.SocketDemand) []model.PreflightWarning {
			*collected = append(*collected, demand)
			return []model.PreflightWarning{{Level: "warn", Code: "demand"}}
		}
	}
	mgr, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	return mgr
}

func startAndStop(t *testing.T, mgr *Manager, rt Runtime) model.Snapshot {
	t.Helper()
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 50
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{ID: "scr_test", Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, rt)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := mgr.Stop(snap.RunID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	waitInactive(t, mgr, 5*time.Second)
	return snap
}

// TestPreflightReceivesSocketDemand pins the data flow from the compiled
// scenario to the socket-aware preflight.
func TestPreflightReceivesSocketDemand(t *testing.T) {
	collected := make([]model.SocketDemand, 0, 1)
	mgr := newPreflightManager(t, true, &collected)
	want := model.SocketDemand{PerVU: 3, ReusedWebSockets: 2, WebSocketEndpoints: 2}
	snap := startAndStop(t, mgr, demandRuntime{fakeRuntime: fakeRuntime{}, demand: want})
	if len(collected) != 1 || collected[0] != want {
		t.Fatalf("demand = %+v, want %+v", collected, want)
	}
	if len(snap.Preflight) == 0 || snap.Preflight[0].Code != "demand" {
		t.Fatalf("preflight = %+v, want the socket-aware warnings", snap.Preflight)
	}
}

// TestPreflightDemandZeroForUnknownRuntime keeps generic runtimes working.
func TestPreflightDemandZeroForUnknownRuntime(t *testing.T) {
	collected := make([]model.SocketDemand, 0, 1)
	mgr := newPreflightManager(t, true, &collected)
	startAndStop(t, mgr, fakeRuntime{})
	if len(collected) != 1 || collected[0] != (model.SocketDemand{}) {
		t.Fatalf("demand = %+v, want zero for a runtime without SocketDemand", collected)
	}
}

// TestPreflightFallsBackToLegacy keeps embedders that only set Preflight working.
func TestPreflightFallsBackToLegacy(t *testing.T) {
	mgr := newPreflightManager(t, false, nil)
	snap := startAndStop(t, mgr, fakeRuntime{})
	if len(snap.Preflight) != 1 || snap.Preflight[0].Code != "legacy" {
		t.Fatalf("preflight = %+v, want the legacy warning", snap.Preflight)
	}
}
