package script

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"testing"
	"time"

	"go.starlark.net/starlark"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func simpleProg(t *testing.T) *Program {
	t.Helper()
	return compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{Filename: "vu.star"})
}

func findSeed(t *testing.T, pick func(rng *rand.Rand) bool) int64 {
	t.Helper()
	for seed := int64(1); seed < 5000; seed++ {
		if pick(rand.New(rand.NewSource(seed))) {
			return seed
		}
	}
	t.Fatal("no deterministic seed found")
	return 0
}

func TestVUStartNilContextAndStop(t *testing.T) {
	prog := simpleProg(t)
	vu := prog.NewVU(newFakeHost(1))
	if err := vu.Start(nil); err != nil {
		t.Fatalf("Start(nil): %v", err)
	}
	if vu.ctx == nil {
		t.Fatal("Start(nil) did not install a background context")
	}
	vu.Stop(nil)
	vu.Stop(t.Context()) // second Stop early-returns
}

func TestVUStartHookFailure(t *testing.T) {
	src := "def start(ctx):\n    fail(\"start boom\")\ndef t(ctx):\n    pass\nadd_task(\"t\", t)\nadd_vu_start(start)\n"
	prog := compileOK(t, src, Options{Filename: "hook.star"})
	host := newFakeHost(1)
	vu := prog.NewVU(host)
	err := vu.Start(t.Context())
	if err == nil || !strings.Contains(err.Error(), "start boom") {
		t.Fatalf("Start error = %v", err)
	}
	if len(host.errors()) != 1 {
		t.Fatalf("script errors = %+v", host.errors())
	}
	if vu.watchOn {
		t.Fatal("watchdog leaked after failed Start")
	}
}

func TestVUIterateNilAndCanceledContext(t *testing.T) {
	prog := simpleProg(t)
	vu := prog.NewVU(newFakeHost(1))
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := vu.Iterate(nil); err != nil {
		t.Fatalf("Iterate(nil): %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := vu.Iterate(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Iterate(canceled) = %v", err)
	}
	vu.Stop(t.Context())
}

func TestVUWaitBranches(t *testing.T) {
	vu := &VU{rng: rand.New(rand.NewSource(1))}
	if err := vu.wait(context.Background(), &Task{}); err != nil {
		t.Fatalf("zero wait: %v", err)
	}
	seed := findSeed(t, func(rng *rand.Rand) bool { return rng.Intn(2) == 0 })
	vu.rng = rand.New(rand.NewSource(seed))
	if err := vu.wait(context.Background(), &Task{WaitMinMS: -5, WaitMaxMS: 1}); err != nil {
		t.Fatalf("clamped random wait: %v", err)
	}
	if err := vu.wait(context.Background(), &Task{WaitMinMS: 1, WaitMaxMS: 1}); err != nil {
		t.Fatalf("timer wait: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := vu.wait(ctx, &Task{WaitMaxMS: 30}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled wait = %v", err)
	}
}

func TestVUPickTaskFallback(t *testing.T) {
	prog := &Program{
		tasks: []registeredTask{
			{Task: Task{Name: "a", Weight: 1}},
			{Task: Task{Name: "b", Weight: 1}},
		},
		totalWeight: 5,
	}
	seed := findSeed(t, func(rng *rand.Rand) bool { return rng.Intn(5) >= 2 })
	vu := &VU{prog: prog, rng: rand.New(rand.NewSource(seed))}
	if got := vu.pickTask(); got != &prog.tasks[1] {
		t.Fatalf("pickTask = %+v, want fallback last task", got)
	}
}

func TestTakesCtxNonFunction(t *testing.T) {
	builtin := starlark.NewBuiltin("noop", func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error) {
		return starlark.None, nil
	})
	if !takesCtx(builtin) {
		t.Fatal("builtin should be called with ctx")
	}
}

func TestResponseOutcomeAndMergeBranches(t *testing.T) {
	if got := responseOutcome(nil); got != model.OutcomeGeneratorError {
		t.Fatalf("nil response outcome = %s", got)
	}
	if got := responseOutcome(&exec.HTTPResponse{Outcome: model.OutcomeSuccess, Err: errors.New("boom")}); got != model.OutcomeTargetError {
		t.Fatalf("error response outcome = %s", got)
	}
	if got := responseOutcome(&exec.HTTPResponse{Outcome: model.OutcomeSuccess}); got != model.OutcomeSuccess {
		t.Fatalf("success response outcome = %s", got)
	}
	if got := mergeOutcome(model.OutcomeSuccess, model.OutcomeSuccess); got != model.OutcomeSuccess {
		t.Fatalf("mergeOutcome success = %s", got)
	}
}

func TestFailScriptBranches(t *testing.T) {
	host := newFakeHost(1)
	vu := &VU{prog: &Program{filename: "fail.star"}, host: host, ctx: context.Background()}
	if err := vu.failScript(nil); err != nil {
		t.Fatalf("failScript(nil) = %v", err)
	}
	err := vu.failScript(errors.New("boom"))
	if err == nil || !strings.Contains(err.Error(), "fail.star") {
		t.Fatalf("failScript error = %v", err)
	}
	if len(host.errors()) != 1 {
		t.Fatalf("script errors = %+v", host.errors())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	vu.ctx = ctx
	if got := vu.failScript(errors.New("boom")); !errors.Is(got, context.Canceled) {
		t.Fatalf("canceled failScript = %v", got)
	}
	if len(host.errors()) != 1 {
		t.Fatalf("canceled error was recorded: %+v", host.errors())
	}
	vu.host = nil
	vu.ctx = context.Background()
	if got := vu.failScript(errors.New("nohost")); got == nil {
		t.Fatal("failScript without host returned nil")
	}
	vu.recordScriptError(nil)
	vu.recordScriptError(errors.New("ignored without host"))
}

func TestVUFallbackAccessors(t *testing.T) {
	vu := &VU{
		prog:      &Program{filename: "p.star", baseURL: "http://fallback.test"},
		localVars: map[string]string{"a": "1"},
	}
	if vu.context() != context.Background() {
		t.Fatal("nil ctx did not fall back to Background")
	}
	if vu.vuID() != 0 {
		t.Fatalf("nil host vuID = %d", vu.vuID())
	}
	if got := vu.vars(); got["a"] != "1" {
		t.Fatalf("local vars = %+v", got)
	}
	if got := vu.baseURL(); got != "http://fallback.test" {
		t.Fatalf("fallback base URL = %q", got)
	}
	vu.print(nil, "ignored without host")
}

func TestWatchdogIdempotentAndIntervalClamp(t *testing.T) {
	old := watchdogTimeout
	t.Cleanup(func() { watchdogTimeout = old })

	vu := &VU{}
	vu.startWatchdog()
	vu.startWatchdog() // already running, early return
	vu.stopWatchdog()
	vu.stopWatchdog() // already stopped, early return

	watchdogTimeout = 8 * time.Millisecond // interval = 1ms, clamped to the minimum
	short := &VU{}
	short.startWatchdog()
	time.Sleep(5 * time.Millisecond)
	short.stopWatchdog()
}

// scriptedCtx returns a scripted sequence of Err values; Done is nil unless
// closedDone is set. It lets tests reach the post-wait cancellation check
// without timing races.
type scriptedCtx struct {
	errs   []error
	done   chan struct{}
	closed bool
	calls  int
}

func (c *scriptedCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *scriptedCtx) Done() <-chan struct{} {
	if c.closed {
		return c.done
	}
	return nil
}
func (c *scriptedCtx) Err() error {
	if c.calls < len(c.errs) {
		err := c.errs[c.calls]
		c.calls++
		return err
	}
	return c.errs[len(c.errs)-1]
}
func (c *scriptedCtx) Value(any) any { return nil }

func TestIterateWaitErrorPath(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{})
	host := newFakeHost(1)
	vu := prog.NewVU(host)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer vu.Stop(t.Context())
	ctx := &scriptedCtx{errs: []error{nil, nil, nil, context.Canceled}, done: make(chan struct{}), closed: true}
	close(ctx.done)
	err := iterateWithWait(t, vu, ctx, 1000)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("wait error path = %v", err)
	}
}

func TestIterateCanceledAfterWait(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{})
	host := newFakeHost(1)
	vu := prog.NewVU(host)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer vu.Stop(t.Context())
	ctx := &scriptedCtx{errs: []error{nil, nil, nil, context.Canceled}}
	err := iterateWithWait(t, vu, ctx, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("post-wait cancellation = %v", err)
	}
}

// iterateWithWait runs one iteration with a task whose think time is
// waitMaxMS, using the provided context.
func iterateWithWait(t *testing.T, v *VU, ctx context.Context, waitMaxMS int) error {
	t.Helper()
	v.prog.tasks[0].Task.WaitMaxMS = waitMaxMS
	v.prog.tasks[0].Task.WaitMinMS = waitMaxMS
	return v.Iterate(ctx)
}
