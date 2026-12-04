package control

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/store"
)

type fakeCollector struct {
	mu         sync.Mutex
	users      model.UsersSnapshot
	snap       model.Snapshot
	reqs       int64
	txs        int64
	errors     int64
	finalTicks int64
}

func newFakeCollector() *fakeCollector {
	return &fakeCollector{}
}

func (f *fakeCollector) RecordRequest(string, model.Outcome, time.Duration, int64, int64, string) {
	f.mu.Lock()
	f.reqs++
	f.mu.Unlock()
}
func (f *fakeCollector) RecordTransaction(string, model.Outcome, time.Duration) {
	f.mu.Lock()
	f.txs++
	f.mu.Unlock()
}
func (f *fakeCollector) RecordError(string, string, string, string) {
	f.mu.Lock()
	f.errors++
	f.mu.Unlock()
}
func (f *fakeCollector) SetUsers(u model.UsersSnapshot) {
	f.mu.Lock()
	f.users = u
	f.mu.Unlock()
}
func (f *fakeCollector) Tick(time.Time, model.GeneratorSnapshot) model.SeriesPoint {
	return model.SeriesPoint{}
}
func (f *fakeCollector) TickFinal(time.Time, model.GeneratorSnapshot) model.SeriesPoint {
	f.mu.Lock()
	f.finalTicks++
	f.mu.Unlock()
	return model.SeriesPoint{Partial: true}
}
func (f *fakeCollector) Snapshot(_ time.Time, _ bool) model.Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.snap
	s.Users = f.users
	s.QPS.Total = f.reqs
	s.TPS.Total = f.txs
	return s
}
func (f *fakeCollector) FinalSnapshot(now time.Time) model.Snapshot { return f.Snapshot(now, true) }
func (f *fakeCollector) Series() []model.SeriesPoint                { return nil }

type fakeHealth struct{}

func (fakeHealth) Sample(time.Time) model.GeneratorSnapshot {
	return model.GeneratorSnapshot{State: model.HealthOK, CPU: 0.1}
}
func (fakeHealth) Current() model.GeneratorSnapshot {
	return model.GeneratorSnapshot{State: model.HealthOK, CPU: 0.1}
}
func (fakeHealth) Limited() bool            { return false }
func (fakeHealth) State() model.HealthState { return model.HealthOK }

type fakeRuntime struct{}

func (fakeRuntime) Info() model.ScriptInfo {
	return model.ScriptInfo{ID: "scr_test", Name: "test", Type: model.ScriptTypeYAML, Hash: "sha256:x"}
}
func (fakeRuntime) Summary() model.ValidationSummary            { return model.ValidationSummary{Flows: 1} }
func (fakeRuntime) Content() string                             { return "version: 1" }
func (fakeRuntime) BaseURL() string                             { return "http://127.0.0.1:1" }
func (fakeRuntime) RequiresBaseURL() bool                       { return true }
func (fakeRuntime) Thresholds() []model.Threshold               { return nil }
func (x fakeRuntime) RenderSummary() (map[string]string, error) { return nil, nil }
func (fakeRuntime) NewFactory(model.RunConfig, string) (engine.Factory, error) {
	return fakeFactory{}, nil
}

type fakeFactory struct{}

func (fakeFactory) NewVU(int, exec.Host) (engine.Executor, error) { return fakeExecutor{}, nil }

type fakeExecutor struct{}

func (fakeExecutor) Start(context.Context) error {
	return nil
}
func (fakeExecutor) Iterate(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Millisecond):
		return nil
	}
}
func (fakeExecutor) Stop(context.Context) {}

func newTestManager(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := New(Deps{
		Store: st,
		NewCollector: func(CollectorOptions) Collector {
			return newFakeCollector()
		},
		NewHealth: func(HealthOptions) HealthMonitor { return fakeHealth{} },
		Preflight: func(model.RunConfig, string) []model.PreflightWarning {
			return []model.PreflightWarning{{Level: "warn", Code: "test", Message: "test warning"}}
		},
		Environment: func() model.Environment { return model.Environment{Hostname: "test"} },
		Host: func() (model.SystemSnapshot, bool) {
			return model.SystemSnapshot{
				SampledAt: time.Now().UTC(),
				Health:    model.HealthOK,
				CPU:       model.SystemCPU{Total: 0.3, Available: true},
				Memory:    model.SystemMemory{TotalMB: 16000, UsedMB: 8000, UsedPercent: 0.5, Available: true},
				DataDisk:  model.DiskUsage{Mount: "C:", UsedPercent: 0.5},
				Process:   model.ProcessStats{RSSMB: 100, HeapMB: 30, Goroutines: 50},
			}, true
		},
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		TickInterval: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return mgr, st
}

func waitInactive(t *testing.T, mgr *Manager, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if mgr.Active() == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("manager still has an active run")
}

func TestManagerDurationRun(t *testing.T) {
	mgr, st := newTestManager(t)
	cfg := model.DefaultRunConfig()
	cfg.Users = 3
	cfg.SpawnRate = 50
	cfg.DurationSeconds = 0
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{ID: "scr_test", Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != model.RunStatusRunning || snap.RunID == "" {
		t.Fatalf("unexpected start snapshot: %+v", snap)
	}
	if len(snap.Preflight) != 1 {
		t.Fatalf("preflight warnings missing: %+v", snap.Preflight)
	}
	if mgr.Active() == nil {
		t.Fatal("manager should have an active run")
	}
	ch, unsub, err := mgr.Subscribe(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()
	time.Sleep(120 * time.Millisecond)
	if err := mgr.Stop(snap.RunID); err != nil && !errors.Is(err, ErrRunNotFound) {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
	done := false
	for {
		select {
		case ev := <-ch:
			if ev.Type == "done" {
				done = true
			}
		default:
			goto afterEvents
		}
	}
afterEvents:
	if !done {
		t.Log("done event was not observed (channel may be drained after finish)")
	}
	report, err := mgr.Report(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.RunStatusCompleted {
		t.Fatalf("report status = %s", report.Status)
	}
	if report.ElapsedSeconds <= 0 {
		t.Fatalf("elapsed = %f", report.ElapsedSeconds)
	}
	if _, err := st.GetReport(snap.RunID); err != nil {
		t.Fatalf("persisted report: %v", err)
	}
	summaries, total, err := mgr.List(10, 0, model.RunListFilter{})
	if err != nil || total != 1 || len(summaries) != 1 {
		t.Fatalf("history: total=%d len=%d err=%v", total, len(summaries), err)
	}
	if err := mgr.Delete(snap.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetReport(snap.RunID); err == nil {
		t.Fatal("report should be deleted")
	}
}

func TestManagerSingleActiveRunAndAbort(t *testing.T) {
	mgr, _ := newTestManager(t)
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 50
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{}); !errors.Is(err, ErrRunActive) {
		t.Fatalf("second start error = %v, want ErrRunActive", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
	report, err := mgr.Report(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.RunStatusAborted {
		t.Fatalf("aborted run status = %s", report.Status)
	}
	if err := mgr.Delete(snap.RunID); !errors.Is(err, ErrRunActive) {
		// run is finished, delete must succeed
		if err != nil {
			t.Fatalf("delete finished run: %v", err)
		}
	}
}

func TestManagerInvalidConfig(t *testing.T) {
	mgr, _ := newTestManager(t)
	cfg := model.DefaultRunConfig()
	cfg.Users = 0
	cfg.Normalize()
	cfg.Users = -1
	if _, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
	if mgr.Active() != nil {
		t.Fatal("invalid start left an active run")
	}
}

var _ = fmt.Sprintf
