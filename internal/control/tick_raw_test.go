package control

import (
	"context"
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

// tickRecorder captures both the timestamp Tick was given and the wall-clock
// time at which the call actually happened.
type tickRecorder struct {
	*fakeCollector
	mu       sync.Mutex
	received []time.Time
	called   []time.Time
}

func newTickRecorder() *tickRecorder {
	return &tickRecorder{fakeCollector: newFakeCollector()}
}

func (c *tickRecorder) Tick(now time.Time, _ model.GeneratorSnapshot) model.SeriesPoint {
	c.mu.Lock()
	c.received = append(c.received, now)
	c.called = append(c.called, time.Now())
	c.mu.Unlock()
	return model.SeriesPoint{}
}

func (c *tickRecorder) samples() ([]time.Time, []time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Time(nil), c.received...), append([]time.Time(nil), c.called...)
}

// burstyHealth makes exactly one health sample slow, which is the condition
// that used to desynchronise the Tick timestamp from the counter swap.
type burstyHealth struct {
	mu     sync.Mutex
	sample int
	delay  time.Duration
}

func (h *burstyHealth) Sample(time.Time) model.GeneratorSnapshot {
	h.mu.Lock()
	h.sample++
	n := h.sample
	h.mu.Unlock()
	if n == 2 {
		time.Sleep(h.delay)
	}
	return model.GeneratorSnapshot{State: model.HealthOK, CPU: 0.1}
}

func (h *burstyHealth) Current() model.GeneratorSnapshot {
	return model.GeneratorSnapshot{State: model.HealthOK, CPU: 0.1}
}
func (h *burstyHealth) Limited() bool            { return false }
func (h *burstyHealth) State() model.HealthState { return model.HealthOK }

// rawRuntime reuses fakeRuntime but hands the engine a factory whose executor
// records a transaction every iteration, so raw sampling has something to push.
type rawRuntime struct{ fakeRuntime }

func (rawRuntime) NewFactory(model.RunConfig, string) (engine.Factory, error) {
	return rawFactory{}, nil
}

type rawFactory struct{}

func (rawFactory) NewVU(_ int, host exec.Host) (engine.Executor, error) {
	return rawExecutor{host: host}, nil
}

type rawExecutor struct{ host exec.Host }

func (rawExecutor) Start(context.Context) error { return nil }
func (rawExecutor) Stop(context.Context)        {}
func (e rawExecutor) Iterate(ctx context.Context) error {
	e.host.RecordAutoTransaction(ctx, "flow:test", time.Now(), model.OutcomeSuccess)
	time.Sleep(time.Millisecond)
	return nil
}

// TestManagerPassesRawOptionsToEngine guards the wiring of Deps.Raw: without it
// the engine never creates its raw ring and every --out file stays empty.
func TestManagerPassesRawOptionsToEngine(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var samples int
	mgr, err := New(Deps{
		Store:        st,
		NewCollector: func(CollectorOptions) Collector { return newFakeCollector() },
		NewHealth:    func(HealthOptions) HealthMonitor { return fakeHealth{} },
		Raw: &engine.RawOptions{SampleRate: 1, Sink: func(batch []engine.RawSample) error {
			mu.Lock()
			samples += len(batch)
			mu.Unlock()
			return nil
		}},
		Environment:  func() model.Environment { return model.Environment{Hostname: "test"} },
		Host:         func() (model.SystemSnapshot, bool) { return model.SystemSnapshot{}, false },
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		TickInterval: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 50
	cfg.DurationSeconds = 0
	cfg.Profile = &model.LoadProfile{
		Executor: model.ExecutorConstantVUs,
		Stages:   []model.Stage{{Target: 1, DurationSeconds: 60}},
	}
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, rawRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
	mu.Lock()
	got := samples
	mu.Unlock()
	if got == 0 {
		t.Fatal("raw sink received no samples: Deps.Raw is not wired into the engine")
	}
}

// TestRunLoopTickUsesCloseTimeAfterHealthSample guards TD-050: the interval
// timestamp handed to Tick must be taken after the health sample, so the counts
// exchanged inside Tick and the dt derived from that timestamp cover the same
// window. A slow sample must not shift the timestamp backwards.
func TestRunLoopTickUsesCloseTimeAfterHealthSample(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var collector *tickRecorder
	mgr, err := New(Deps{
		Store: st,
		NewCollector: func(CollectorOptions) Collector {
			collector = newTickRecorder()
			return collector
		},
		NewHealth:    func(HealthOptions) HealthMonitor { return &burstyHealth{delay: 150 * time.Millisecond} },
		Environment:  func() model.Environment { return model.Environment{Hostname: "test"} },
		Host:         func() (model.SystemSnapshot, bool) { return model.SystemSnapshot{}, false },
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		TickInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 50
	cfg.DurationSeconds = 0
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)

	received, called := collector.samples()
	if len(received) < 3 {
		t.Fatalf("only %d ticks observed, want at least 3", len(received))
	}
	for i := range received {
		lag := called[i].Sub(received[i])
		if lag < 0 || lag > 30*time.Millisecond {
			t.Fatalf("tick %d timestamp lagged the counter swap by %v (want <= 30ms): the interval timestamp must be taken after the health sample", i, lag)
		}
	}
}
