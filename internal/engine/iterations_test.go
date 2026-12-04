package engine

import (
	"context"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestMaxIterationsStopsRun(t *testing.T) {
	cfg := loadCfg(t)
	cfg.DurationSeconds = 30
	cfg.Users = 1
	cfg.MaxIterations = 5
	cfg.Normalize()
	factory := &countingFactory{}
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "iters", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	started := time.Now()
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("iteration cap took %v", elapsed)
	}
	if got := factory.iterations.Load(); got != 5 {
		t.Fatalf("iterations = %d, want 5", got)
	}
}

func TestMaxIterationsArrivalRate(t *testing.T) {
	cfg := loadCfg(t)
	cfg.MaxIterations = 4
	cfg.Normalize()
	cfg.Profile = &model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 200, DurationSeconds: 30}},
		PreAllocatedVUs: 2,
	}
	factory := &countingFactory{}
	eng, err := New(Config{RunID: "iters-arrival", RunConfig: cfg, Factory: factory, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := factory.iterations.Load(); got < 4 || got > 6 {
		t.Fatalf("arrival iterations = %d, want about 4", got)
	}
}
