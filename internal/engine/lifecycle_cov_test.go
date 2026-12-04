package engine

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func waitCond(t *testing.T, cond func() bool, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func runInBackground(eng *Engine, ctx context.Context) <-chan error {
	done := make(chan error, 1)
	go func() { done <- eng.Run(ctx) }()
	return done
}

func waitRun(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}
}

func loadCfg(t *testing.T) model.RunConfig {
	t.Helper()
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 1000
	cfg.DurationSeconds = 0
	cfg.Normalize()
	return cfg
}

func TestNewDefaultsAndValidation(t *testing.T) {
	cfg := loadCfg(t)
	if _, err := New(Config{RunConfig: cfg, Recorder: newFakeRecorder()}); err == nil || err.Error() != "engine: Factory is required" {
		t.Fatalf("missing factory error = %v", err)
	}
	if _, err := New(Config{RunConfig: cfg, Factory: idleFactory{}}); err == nil || err.Error() != "engine: Recorder is required" {
		t.Fatalf("missing recorder error = %v", err)
	}
	eng, err := New(Config{RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder()})
	if err != nil {
		t.Fatal(err)
	}
	if eng.logger != slog.Default() {
		t.Fatalf("nil Logger did not default to slog.Default")
	}
	if eng.cfg.Env == nil {
		t.Fatalf("nil Env was not defaulted")
	}
	if env := eng.cfg.Env("PATH"); env == "" {
		t.Fatalf("default Env is not os.Getenv")
	}
}

func TestRunTwiceRejected(t *testing.T) {
	cfg := loadCfg(t)
	cfg.Users = 1
	eng, err := New(Config{RunID: "twice", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	done := runInBackground(eng, context.Background())
	waitCond(t, func() bool { return eng.Users().Spawned == 1 }, 3*time.Second)
	eng.Stop()
	waitRun(t, done)
	if err := eng.Run(context.Background()); err == nil || err.Error() != "engine: Run called twice" {
		t.Fatalf("second Run error = %v", err)
	}
}

func TestRunStoppedByContext(t *testing.T) {
	cfg := loadCfg(t)
	cfg.Users = 1
	eng, err := New(Config{RunID: "ctx", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := runInBackground(eng, ctx)
	waitCond(t, func() bool { return eng.Users().Spawned == 1 }, 3*time.Second)
	cancel()
	waitRun(t, done)
	if !eng.Aborted() {
		t.Fatal("parent cancellation did not mark the engine aborted")
	}
}

func TestRunAborted(t *testing.T) {
	cfg := loadCfg(t)
	cfg.Users = 1
	eng, err := New(Config{RunID: "abort", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	done := runInBackground(eng, context.Background())
	waitCond(t, func() bool { return eng.Users().Spawned == 1 }, 3*time.Second)
	eng.Abort()
	waitRun(t, done)
	if !eng.Aborted() {
		t.Fatal("Abort did not mark the engine aborted")
	}
	eng.Abort() // stopOnce must stay idempotent
}

func TestZeroUsersSpawnLoopReturns(t *testing.T) {
	cfg := model.RunConfig{Users: 0, SpawnRate: 10, HTTP: model.DefaultHTTPOptions()}
	eng, err := New(Config{RunID: "zero", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := runInBackground(eng, ctx)
	time.Sleep(20 * time.Millisecond)
	cancel()
	waitRun(t, done)
	if got := eng.Users(); got.Spawned != 0 || got.Target != 0 {
		t.Fatalf("users = %+v, want zero population", got)
	}
}

func TestZeroSpawnRateUsesUsers(t *testing.T) {
	cfg := model.RunConfig{Users: 2, SpawnRate: 0, HTTP: model.DefaultHTTPOptions()}
	eng, err := New(Config{RunID: "rate", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	done := runInBackground(eng, context.Background())
	waitCond(t, func() bool { return eng.Users().Spawned == 2 }, 5*time.Second)
	eng.Stop()
	waitRun(t, done)
	if !eng.stopping.Load() {
		t.Fatal("Stop did not set the stopping flag")
	}
}

type startFailExecutor struct{ stopped *atomic.Int32 }

func (e startFailExecutor) Start(context.Context) error   { return errors.New("start boom") }
func (e startFailExecutor) Iterate(context.Context) error { return nil }
func (e startFailExecutor) Stop(context.Context)          { e.stopped.Add(1) }

type startFailFactory struct{ stopped *atomic.Int32 }

func (f startFailFactory) NewVU(int, exec.Host) (Executor, error) {
	return startFailExecutor{stopped: f.stopped}, nil
}

func (f *fakeRecorder) errorCount(class string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.errors[class]
}

func TestVUStartFailureRecorded(t *testing.T) {
	cfg := loadCfg(t)
	cfg.Users = 1
	var stopped atomic.Int32
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "start-fail", RunConfig: cfg, Factory: startFailFactory{stopped: &stopped}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	done := runInBackground(eng, context.Background())
	waitCond(t, func() bool { return rec.errorCount("vu_start") == 1 }, 3*time.Second)
	eng.Stop()
	waitRun(t, done)
	if got := stopped.Load(); got != 1 {
		t.Fatalf("failed VU Stop calls = %d, want 1", got)
	}
}

func TestWaitVUsTimeoutCancels(t *testing.T) {
	cfg := loadCfg(t)
	eng, err := New(Config{RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.cancelMu.Lock()
	eng.cancel = cancel
	eng.cancelMu.Unlock()
	eng.wg.Add(1)
	began := time.Now()
	eng.waitVUs(5 * time.Millisecond)
	if elapsed := time.Since(began); elapsed > time.Second {
		t.Fatalf("waitVUs blocked for %v", elapsed)
	}
	if ctx.Err() == nil {
		t.Fatal("waitVUs timeout did not hard-cancel the run context")
	}
	eng.wg.Done()
}
