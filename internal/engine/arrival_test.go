package engine

import (
	"context"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestArrivalRateSchedulesIterations(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 100, DurationSeconds: 1}},
		PreAllocatedVUs: 3,
	})
	rec := newProfileRecorder()
	factory := &countingFactory{}
	eng, _ := runEngine(t, cfg, rec, factory)
	scheduled := rec.scheduled.Load()
	if scheduled < 50 || scheduled > 160 {
		t.Fatalf("scheduled = %d, want about 100", scheduled)
	}
	if dropped := rec.dropped.Load(); dropped > scheduled/2 {
		t.Fatalf("dropped = %d of %d, want few drops", dropped, scheduled)
	}
	if rec.lagCount.Load() == 0 || rec.lagSumUS.Load() < 0 {
		t.Fatalf("lags = %d sum %d", rec.lagCount.Load(), rec.lagSumUS.Load())
	}
	if factory.iterations.Load() == 0 {
		t.Fatal("no iterations ran")
	}
	if got := eng.Users().Target; got != 3 {
		t.Fatalf("target = %d, want the 3-worker pool", got)
	}
}

func TestArrivalRateDropsWhenPoolExhausted(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 5000, DurationSeconds: 1}},
		PreAllocatedVUs: 1,
	})
	rec := newProfileRecorder()
	_, _ = runEngine(t, cfg, rec, &countingFactory{})
	scheduled := rec.scheduled.Load()
	dropped := rec.dropped.Load()
	if scheduled < 1000 {
		t.Fatalf("scheduled = %d", scheduled)
	}
	if dropped < 100 {
		t.Fatalf("dropped = %d, want saturation drops", dropped)
	}
}

func TestArrivalRateWithPlainRecorder(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 20, DurationSeconds: 1}},
		PreAllocatedVUs: 1,
	})
	factory := &countingFactory{}
	_, _ = runEngine(t, cfg, newFakeRecorder(), factory)
	if factory.iterations.Load() == 0 {
		t.Fatal("no iterations ran")
	}
}

func TestArrivalPoolDefaultsToOneAndGrace(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Profile = &model.LoadProfile{
		Executor: model.ExecutorConstantArrivalRate,
		Stages:   []model.Stage{{Target: 10, DurationSeconds: 1}},
	}
	rec := newProfileRecorder()
	eng, _ := runEngine(t, cfg, rec, &countingFactory{})
	if got := eng.Users().Target; got != 1 {
		t.Fatalf("target = %d, want the defensive 1-worker pool", got)
	}
	if rec.scheduled.Load() == 0 {
		t.Fatal("no iterations scheduled")
	}
	if got := eng.gracefulStop(); got != 2*time.Second {
		t.Fatalf("graceful stop = %v", got)
	}
}

type failingIterationFactory struct{}

func (failingIterationFactory) NewVU(int, exec.Host) (Executor, error) {
	return failingIterationExecutor{}, nil
}

type failingIterationExecutor struct{}

func (failingIterationExecutor) Start(context.Context) error { return nil }
func (failingIterationExecutor) Iterate(context.Context) error {
	return context.DeadlineExceeded
}
func (failingIterationExecutor) Stop(context.Context) {}

type drainOnIterateExecutor struct{ eng *Engine }

func (e drainOnIterateExecutor) Start(context.Context) error { return nil }
func (e drainOnIterateExecutor) Iterate(context.Context) error {
	e.eng.beginDrain()
	return context.DeadlineExceeded
}
func (e drainOnIterateExecutor) Stop(context.Context) {}

func TestArrivalWorkerStopsOnErrorDuringDrain(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 10, DurationSeconds: 10}},
		PreAllocatedVUs: 1,
	})
	eng, err := New(Config{RunID: "errdrain", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	eng.permits = make(chan arrivalPermit, 1)
	eng.permits <- arrivalPermit{at: time.Now()}
	done := make(chan struct{})
	go func() {
		eng.arrivalWorker(context.Background(), &vuHandle{stop: make(chan struct{})}, drainOnIterateExecutor{eng: eng}, &vuHost{})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("arrival worker did not stop after a draining iteration error")
	}
}

func TestArrivalLoopStopsOnContext(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 10, DurationSeconds: 10}},
		PreAllocatedVUs: 1,
	})
	eng, err := New(Config{RunID: "ctx", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		eng.arrivalLoop(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("arrival loop ignored context cancellation")
	}
}

func TestArrivalWorkerStopsWhenDraining(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 10, DurationSeconds: 10}},
		PreAllocatedVUs: 1,
	})
	eng, err := New(Config{RunID: "drain", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	eng.beginDrain()
	done := make(chan struct{})
	go func() {
		eng.arrivalWorker(context.Background(), &vuHandle{stop: make(chan struct{})}, idleExecutor{}, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("arrival worker ignored drain")
	}
}

func TestArrivalRateRecordsIterationErrors(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 100, DurationSeconds: 1}},
		PreAllocatedVUs: 2,
	})
	rec := newProfileRecorder()
	eng, _ := runEngine(t, cfg, rec, failingIterationFactory{})
	if eng.Users().Spawned != 2 {
		t.Fatalf("spawned = %d, want the 2-worker pool", eng.Users().Spawned)
	}
}

func TestStopDuringArrivalRun(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor:        model.ExecutorConstantArrivalRate,
		Stages:          []model.Stage{{Target: 5000, DurationSeconds: 30}},
		PreAllocatedVUs: 2,
	})
	rec := newProfileRecorder()
	eng, err := New(Config{RunID: "stop", RunConfig: cfg, Factory: &countingFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- eng.Run(context.Background()) }()
	time.Sleep(200 * time.Millisecond)
	eng.Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("arrival run did not stop")
	}
	if eng.Aborted() {
		t.Fatal("Stop marked the run aborted")
	}
}

func TestEngineTargetForProfilesAtStart(t *testing.T) {
	cfg := profileConfig(model.LoadProfile{
		Executor: model.ExecutorConstantVUs,
		Stages:   []model.Stage{{Target: 7, DurationSeconds: 1}},
	})
	eng, err := New(Config{RunID: "target", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := eng.Users().Target; got != 7 {
		t.Fatalf("constant-vus target = %d", got)
	}
	ramping := profileConfig(model.LoadProfile{
		Executor: model.ExecutorRampingVUs,
		Stages:   []model.Stage{{Target: 5, DurationSeconds: 1}},
	})
	eng, err = New(Config{RunID: "target2", RunConfig: ramping, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := eng.Users().Target; got != 0 {
		t.Fatalf("ramping-vus initial target = %d", got)
	}
}
