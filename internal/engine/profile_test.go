package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// profileRecorder implements the optional drop/schedule/lag recorder interfaces.
type profileRecorder struct {
	*fakeRecorder
	scheduled atomic.Int64
	dropped   atomic.Int64
	lagCount  atomic.Int64
	lagSumUS  atomic.Int64
}

type countingFactory struct {
	iterations atomic.Int64
}

func (f *countingFactory) NewVU(int, exec.Host) (Executor, error) {
	return &countingExecutor{count: &f.iterations}, nil
}

type countingExecutor struct{ count *atomic.Int64 }

func (e *countingExecutor) Start(context.Context) error { return nil }

func (e *countingExecutor) Iterate(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Millisecond):
	}
	e.count.Add(1)
	return nil
}

func (e *countingExecutor) Stop(context.Context) {}

func newProfileRecorder() *profileRecorder {
	return &profileRecorder{fakeRecorder: newFakeRecorder()}
}

func (r *profileRecorder) RecordScheduled(n int64) { r.scheduled.Add(n) }
func (r *profileRecorder) RecordDropped(n int64)   { r.dropped.Add(n) }

func (r *profileRecorder) RecordIterationLag(d time.Duration) {
	r.lagCount.Add(1)
	r.lagSumUS.Add(d.Microseconds())
}

func profileConfig(profile model.LoadProfile) model.RunConfig {
	cfg := model.DefaultRunConfig()
	cfg.Profile = &profile
	cfg.Normalize()
	return cfg
}

func runEngine(t *testing.T, cfg model.RunConfig, rec Recorder, factory Factory) (*Engine, time.Duration) {
	t.Helper()
	eng, err := New(Config{RunID: "profile", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	started := time.Now()
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	return eng, time.Since(started)
}

func TestRampingProfileUpAndDown(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor: model.ExecutorRampingVUs,
		Stages: []model.Stage{
			{Target: 4, DurationSeconds: 1},
			{Target: 0, DurationSeconds: 1},
		},
	})
	rec := newProfileRecorder()
	factory := &countingFactory{}
	eng, elapsed := runEngine(t, cfg, rec, factory)
	if elapsed < 1800*time.Millisecond || elapsed > 5*time.Second {
		t.Fatalf("elapsed = %v", elapsed)
	}
	if spawned := eng.Users().Spawned; spawned < 4 {
		t.Fatalf("spawned = %d, want the ramp to reach 4 VUs", spawned)
	}
	if got := eng.Users().Target; got != 0 {
		t.Fatalf("final target = %d, want 0 after ramp-down", got)
	}
	if factory.iterations.Load() == 0 {
		t.Fatal("no iterations ran")
	}
}
