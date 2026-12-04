package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// countingIdleExecutor iterates instantly and counts calls.
type countingIdleExecutor struct{ calls atomic.Int64 }

func (e *countingIdleExecutor) Start(context.Context) error { return nil }
func (e *countingIdleExecutor) Iterate(context.Context) error {
	e.calls.Add(1)
	return nil
}
func (e *countingIdleExecutor) Stop(context.Context) {}

// closedShedEngine builds a minimal engine whose shed gate is already closed.
func closedShedEngine(t *testing.T, recorder Recorder) *Engine {
	t.Helper()
	engine := &Engine{
		cfg:     Config{Recorder: recorder, RunID: "shed-run", Logger: testLogger()},
		shed:    newShedGate(),
		stopCh:  make(chan struct{}),
		drainCh: make(chan struct{}),
	}
	engine.shed.sleep = func(context.Context, time.Duration) bool { return true }
	engine.shed.rnd = func() float64 { return 0.5 }
	for index := 0; index < shedAfterFailures; index++ {
		engine.shed.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	return engine
}

// TestClosedVULoopRecordsShed covers the backoff branch inside the closed-model
// loop: a delayed iteration must be counted, not silently skipped.
func TestClosedVULoopRecordsShed(t *testing.T) {
	recorder := newShedRecorder()
	engine := closedShedEngine(t, recorder)
	engine.maxIter = 1
	handle := &vuHandle{id: 0, stop: make(chan struct{}), done: make(chan struct{})}
	host := &vuHost{eng: engine, vuID: 0, vars: map[string]string{}}
	executor := &countingIdleExecutor{}

	engine.closedVULoop(context.Background(), handle, executor, host)

	if executor.calls.Load() != 1 {
		t.Fatalf("iterations = %d, want 1 (backoff must not skip iterations)", executor.calls.Load())
	}
	if got := recorder.shedTotal(); got != 1 {
		t.Fatalf("shed iterations = %d, want 1", got)
	}
}

// TestArrivalWorkerRecordsShed covers the same branch in the open-model worker.
func TestArrivalWorkerRecordsShed(t *testing.T) {
	recorder := newShedRecorder()
	engine := closedShedEngine(t, recorder)
	engine.maxIter = 1
	engine.permits = make(chan arrivalPermit, 1)
	engine.permits <- arrivalPermit{at: time.Now()}
	handle := &vuHandle{id: 0, stop: make(chan struct{}), done: make(chan struct{})}
	host := &vuHost{eng: engine, vuID: 0, vars: map[string]string{}}
	executor := &countingIdleExecutor{}

	engine.arrivalWorker(context.Background(), handle, executor, host)

	if executor.calls.Load() != 1 {
		t.Fatalf("iterations = %d, want 1", executor.calls.Load())
	}
	if got := recorder.shedTotal(); got != 1 {
		t.Fatalf("shed iterations = %d, want 1", got)
	}
}

// TestShedKeepsTheLaterDeadline covers the race where a shorter backoff is
// recorded while a longer one is already pending.
func TestShedKeepsTheLaterDeadline(t *testing.T) {
	gate := newShedGate()
	gate.rnd = func() float64 { return 0.5 }
	gate.now = func() time.Time { return time.Unix(1700000000, 0) }
	gate.sleep = func(context.Context, time.Duration) bool { return true }

	// Push the deadline far into the future, then record a shorter failure
	// streak: the pending, longer deadline must survive.
	gate.openUntil.Store(time.Unix(1700000000, 0).Add(time.Hour).UnixNano())
	for index := 0; index < shedAfterFailures; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	want := time.Unix(1700000000, 0).Add(time.Hour).UnixNano()
	if got := gate.openUntil.Load(); got != want {
		t.Fatalf("deadline = %d, want the later %d", got, want)
	}
}
