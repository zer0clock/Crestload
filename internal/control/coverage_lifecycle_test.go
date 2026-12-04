package control

import (
	"errors"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/model"
	"crestload/internal/store"
)

func idleEngine(t *testing.T, cfg model.RunConfig, recorder engine.Recorder) *engine.Engine {
	t.Helper()
	eng, err := engine.New(engine.Config{
		RunID: "run_manual", RunName: "manual", RunConfig: cfg,
		ScriptInfo: model.ScriptInfo{ID: "scr_x", Name: "manual", Type: model.ScriptTypeYAML},
		Factory:    fakeFactory{}, Recorder: recorder,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		BaseURL: "http://127.0.0.1:1",
	})
	if err != nil {
		t.Fatal(err)
	}
	return eng
}

func fabricatedRun(cfg model.RunConfig, eng *engine.Engine, collector Collector, health HealthMonitor) *runState {
	rs := &runState{
		id: "run_manual", name: "manual", cfg: cfg,
		startedAt: time.Now().Add(-2 * time.Second),
		collector: collector, health: health, eng: eng, content: "version: 1",
		preflight: []model.PreflightWarning{{Level: "warn", Message: "warn note"}},
		done:      make(chan struct{}),
	}
	rs.setStatus(model.RunStatusRunning)
	return rs
}

func TestRunResultStatus(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		aborted bool
		err     error
		want    model.RunStatus
	}{
		{false, nil, model.RunStatusCompleted},
		{true, nil, model.RunStatusAborted},
		{false, boom, model.RunStatusFailed},
		{true, boom, model.RunStatusFailed},
	}
	for _, tc := range cases {
		if got := runResultStatus(tc.aborted, tc.err); got != tc.want {
			t.Fatalf("runResultStatus(%v, %v) = %s, want %s", tc.aborted, tc.err, got, tc.want)
		}
	}
	if got := (&runState{}).getStatus(); got != "" {
		t.Fatalf("unset runStatus = %q, want empty", got)
	}
}

func TestFinishAbortedCompletedFallbacks(t *testing.T) {
	mgr, st := newConfiguredManager(t, nil)
	cfg := quickConfig()
	recorder := newFakeCollector()
	eng := idleEngine(t, cfg, recorder)
	eng.Abort()
	rs := fabricatedRun(cfg, eng, recorder, silentHealth{limited: true})
	if err := st.CreateRun(store.RunRecord{SchemaVersion: 1, RunID: rs.id, Name: rs.name, Status: model.RunStatusRunning, StartedAt: rs.startedAt}, "version: 1"); err != nil {
		t.Fatal(err)
	}
	mgr.finish(rs, nil, model.RunStatusCompleted)
	if got := rs.getStatus(); got != model.RunStatusAborted {
		t.Fatalf("aborted engine must finish as aborted, got %s", got)
	}
	report, err := st.GetReport(rs.id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.RunStatusAborted || report.FinishedAt == nil {
		t.Fatalf("report status = %+v", report.Status)
	}
	if !slicesContains(report.Quality.Notes, "run was aborted") {
		t.Fatalf("abort note missing: %v", report.Quality.Notes)
	}
	if report.Quality.HealthState != model.HealthOK {
		t.Fatalf("health state = %q, want ok", report.Quality.HealthState)
	}
	if !report.Quality.GeneratorLimited {
		t.Fatal("limited health monitor must mark the run generator limited")
	}
	if report.Generator.System == nil {
		t.Fatal("host metrics missing from report")
	}
	if report.ElapsedSeconds <= 0 {
		t.Fatalf("elapsed = %v", report.ElapsedSeconds)
	}
}

func TestFinishEngineErrorNote(t *testing.T) {
	mgr, st := newConfiguredManager(t, nil)
	cfg := quickConfig()
	recorder := newFakeCollector()
	rs := fabricatedRun(cfg, idleEngine(t, cfg, recorder), recorder, fakeHealth{})
	if err := st.CreateRun(store.RunRecord{SchemaVersion: 1, RunID: rs.id, Status: model.RunStatusRunning, StartedAt: rs.startedAt}, "v"); err != nil {
		t.Fatal(err)
	}
	mgr.finish(rs, errors.New("boom"), model.RunStatusFailed)
	report, err := st.GetReport(rs.id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.RunStatusFailed {
		t.Fatalf("report status = %s", report.Status)
	}
	if !slicesContains(report.Quality.Notes, "engine error: boom") {
		t.Fatalf("engine error note missing: %v", report.Quality.Notes)
	}
	if report.Quality.HealthState != model.HealthOK {
		t.Fatalf("health state = %q, want ok", report.Quality.HealthState)
	}
}

// TestFinishUsesFinalTick pins that a stopping run closes its last, partial
// interval through TickFinal so current rates only average complete seconds.
func TestFinishUsesFinalTick(t *testing.T) {
	mgr, st := newConfiguredManager(t, nil)
	cfg := quickConfig()
	recorder := newFakeCollector()
	rs := fabricatedRun(cfg, idleEngine(t, cfg, recorder), recorder, fakeHealth{})
	if err := st.CreateRun(store.RunRecord{SchemaVersion: 1, RunID: rs.id, Status: model.RunStatusRunning, StartedAt: rs.startedAt}, "v"); err != nil {
		t.Fatal(err)
	}
	mgr.finish(rs, nil, model.RunStatusCompleted)
	recorder.mu.Lock()
	got := recorder.finalTicks
	recorder.mu.Unlock()
	if got != 1 {
		t.Fatalf("final ticks = %d, want 1", got)
	}
}

func TestFinishPersistFailureAndFallbacks(t *testing.T) {
	mgr, st := newConfiguredManager(t, func(d *Deps) {
		d.Environment = nil
		d.Host = nil
	})
	cfg := quickConfig()
	recorder := newFakeCollector()
	// No run directory: persisting the report fails but the manager must not panic.
	missing := fabricatedRun(cfg, idleEngine(t, cfg, recorder), recorder, fakeHealth{})
	missing.id = "run_missing"
	mgr.finish(missing, errors.New("boom"), model.RunStatusFailed)
	if _, err := st.GetReport(missing.id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("report unexpectedly persisted: %v", err)
	}

	persisted := fabricatedRun(cfg, idleEngine(t, cfg, recorder), recorder, fakeHealth{})
	persisted.id = "run_env"
	if err := st.CreateRun(store.RunRecord{SchemaVersion: 1, RunID: persisted.id, Status: model.RunStatusRunning, StartedAt: persisted.startedAt}, "v"); err != nil {
		t.Fatal(err)
	}
	mgr.finish(persisted, nil, model.RunStatusCompleted)
	report, err := st.GetReport(persisted.id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Environment.Hostname == "" || report.Environment.OS != runtime.GOOS {
		t.Fatalf("fallback environment = %+v", report.Environment)
	}
	if report.Generator.System != nil {
		t.Fatal("nil host provider must not attach system metrics")
	}
}

func TestBuildSnapshotFallbacks(t *testing.T) {
	mgr, _ := newConfiguredManager(t, nil)
	cfg := quickConfig()
	recorder := newFakeCollector()
	rs := fabricatedRun(cfg, idleEngine(t, cfg, recorder), recorder, silentHealth{})
	snap := mgr.buildSnapshot(rs, time.Now(), false)
	if snap.Quality.HealthState != model.HealthOK {
		t.Fatalf("health state fallback = %q, want ok", snap.Quality.HealthState)
	}
	if len(snap.Quality.Notes) != 1 || snap.Quality.Notes[0] != "warn note" {
		t.Fatalf("preflight notes = %v", snap.Quality.Notes)
	}
	rs.preflight = nil
	snap = mgr.buildSnapshot(rs, time.Now(), false)
	if len(snap.Quality.Notes) != 0 {
		t.Fatalf("notes without preflight = %v", snap.Quality.Notes)
	}
}

func TestActiveSnapshotFabrication(t *testing.T) {
	mgr, st := newConfiguredManager(t, nil)
	mgr.mu.Lock()
	mgr.run = &runState{}
	mgr.mu.Unlock()
	if mgr.Active() != nil {
		t.Fatal("run without a snapshot must not be active")
	}
	mgr.mu.Lock()
	mgr.run = &runState{id: "run_live"}
	mgr.mu.Unlock()
	if mgr.Active() != nil {
		t.Fatal("run without a snapshot must not be active")
	}
	if _, err := mgr.Get("run_live"); err == nil {
		t.Fatal("Get on a snapshot-less live run must fall back and fail")
	}
	if _, err := mgr.Snapshot("run_live", 0); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Snapshot without snapshot = %v", err)
	}
	mgr.mu.Lock()
	mgr.run = nil
	mgr.mu.Unlock()

	if err := st.CreateRun(store.RunRecord{SchemaVersion: 1, RunID: "run_hist", Status: model.RunStatusCompleted}, "v"); err != nil {
		t.Fatal(err)
	}
	report := model.Report{Snapshot: model.Snapshot{
		RunID: "run_hist", Status: model.RunStatusCompleted,
		Series: []model.SeriesPoint{{T: 1}, {T: 2}, {T: 3}},
	}}
	if err := st.FinishRun(report); err != nil {
		t.Fatal(err)
	}
	limited, err := mgr.Snapshot("run_hist", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited.Series) != 2 || limited.Series[1].T != 3 {
		t.Fatalf("limited series = %+v", limited.Series)
	}
	full, err := mgr.Snapshot("run_hist", 0)
	if err != nil || len(full.Series) != 3 {
		t.Fatalf("full series = %d, %v", len(full.Series), err)
	}
	if _, err := mgr.Snapshot("run_missing", 0); err == nil {
		t.Fatal("Snapshot for a missing persisted run must fail")
	}
}

func slicesContains(items []string, want string) bool {
	for _, item := range items {
		if strings.Contains(item, want) {
			return true
		}
	}
	return false
}
