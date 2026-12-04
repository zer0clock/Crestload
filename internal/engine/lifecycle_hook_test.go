package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"crestload/internal/exec"
)

type hookFactory struct {
	idleFactory
	mu          sync.Mutex
	events      []string
	setupErr    error
	teardownErr error
	vuIDs       []int
}

func (f *hookFactory) record(event string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}

func (f *hookFactory) Setup(_ context.Context, host exec.Host) error {
	f.record("setup")
	if host != nil {
		f.mu.Lock()
		f.vuIDs = append(f.vuIDs, host.VUID())
		f.mu.Unlock()
	}
	return f.setupErr
}

func (f *hookFactory) Teardown(_ context.Context, host exec.Host) error {
	f.record("teardown")
	return f.teardownErr
}

func (f *hookFactory) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

func TestLifecycleHooksRunAroundRun(t *testing.T) {
	cfg := loadCfg(t)
	cfg.DurationSeconds = 1
	cfg.Normalize()
	factory := &hookFactory{}
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "hooks", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	events := factory.snapshot()
	if len(events) != 2 || events[0] != "setup" || events[1] != "teardown" {
		t.Fatalf("events = %v", events)
	}
	factory.mu.Lock()
	vuIDs := append([]int(nil), factory.vuIDs...)
	factory.mu.Unlock()
	if len(vuIDs) != 1 || vuIDs[0] != -1 {
		t.Fatalf("setup host vuIDs = %v", vuIDs)
	}
}

func TestLifecycleSetupFailureFailsRun(t *testing.T) {
	cfg := loadCfg(t)
	cfg.DurationSeconds = 1
	cfg.Normalize()
	factory := &hookFactory{setupErr: errors.New("setup boom")}
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "hooksfail", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	err = eng.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "setup hook") {
		t.Fatalf("Run err = %v", err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.errors["setup"] == 0 {
		t.Fatalf("setup error not recorded: %+v", rec.errors)
	}
}

func TestLifecycleTeardownFailureRecorded(t *testing.T) {
	cfg := loadCfg(t)
	cfg.DurationSeconds = 1
	cfg.Normalize()
	factory := &hookFactory{teardownErr: errors.New("teardown boom")}
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "hookstd", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.errors["teardown"] == 0 {
		t.Fatalf("teardown error not recorded: %+v", rec.errors)
	}
}
