package script

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"go.starlark.net/starlark"

	"gostress/internal/exec"
	"gostress/internal/model"
)

// watchdogTimeout bounds one contiguous script operation (a task body or a
// lifecycle hook) including the HTTP calls it makes. Think-time waits are not
// counted. It is a variable so tests can shorten it.
var watchdogTimeout = 60 * time.Second

// runtimeMaxSteps bounds interpreter steps in one task/hook invocation. It is
// a safety net on top of the wall-clock watchdog; registration uses
// Options.MaxValidationSteps instead.
var runtimeMaxSteps uint64 = 100_000_000

const (
	minWatchdogInterval = 2 * time.Millisecond
	maxWatchdogInterval = 500 * time.Millisecond
)

// VU is one virtual user executing a compiled Program. A VU is not safe for
// concurrent use; the engine drives Start, Iterate and Stop from one goroutine.
type VU struct {
	prog      *Program
	host      exec.Host
	ctx       context.Context
	ctxv      *ctxValue
	rng       *rand.Rand
	localVars map[string]string

	thread    *starlark.Thread
	iteration int64
	started   bool
	stopped   bool

	// Transaction bookkeeping for the current operation.
	txnDepth    int
	txnOutcome  model.Outcome
	iterOutcome model.Outcome

	// Watchdog state, guarded by watchMu. opCancel is closed when the watchdog
	// cancels the running operation so blocking builtins can bail out.
	watchMu   sync.Mutex
	busy      bool
	opStart   time.Time
	opCancel  chan struct{}
	fired     bool
	watchOn   bool
	watchStop chan struct{}
	watchDone chan struct{}
}

// NewVU creates a virtual user bound to host. The host is implemented per VU by
// the engine; nil hosts are tolerated for offline use but perform no HTTP.
func (p *Program) NewVU(host exec.Host) *VU {
	v := &VU{
		prog:      p,
		host:      host,
		localVars: make(map[string]string),
		rng:       rand.New(rand.NewSource(vuSeed(host))),
	}
	v.ctxv = newCtxValue(v)
	threadName := "gostress-vu"
	if host != nil {
		threadName = fmt.Sprintf("gostress-vu-%d", host.VUID())
	}
	v.thread = &starlark.Thread{
		Name:  threadName,
		Print: v.print,
	}
	v.thread.SetLocal(threadStateKey, &threadState{vu: v})
	return v
}

// Start runs the optional vu_start hook.
func (v *VU) Start(ctx context.Context) error {
	if v.started {
		return fmt.Errorf("script: VU already started")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.ctx = ctx
	v.started = true
	v.startWatchdog()
	if v.prog.vuStart == nil {
		return nil
	}
	err := v.runScriptOp(func() error { return v.callWithCtx(v.prog.vuStart) })
	if err != nil {
		// The engine may not call Stop for a VU whose Start failed; do not leak
		// the monitor goroutine.
		v.stopWatchdog()
		return v.failScript(err)
	}
	return nil
}

// Iterate selects a weighted task, executes it, applies think time and returns
// any script error. HTTP errors are visible on the response (r.ok), not as Go
// errors.
func (v *VU) Iterate(ctx context.Context) error {
	if !v.started {
		return fmt.Errorf("script: VU Iterate called before Start")
	}
	if v.stopped {
		return fmt.Errorf("script: VU already stopped")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.ctx = ctx
	if err := ctx.Err(); err != nil {
		return err
	}

	task := v.pickTask()
	v.iteration++
	v.iterOutcome = model.OutcomeSuccess

	started := time.Now()
	txnBefore := 0
	if v.host != nil {
		txnBefore = v.host.TransactionsStarted()
	}
	err := v.runScriptOp(func() error { return v.callWithCtx(task.fn) })

	// Auto transaction: only when the task did not open an explicit one.
	if v.host != nil && ctx.Err() == nil && v.host.TransactionsStarted() == txnBefore {
		outcome := v.iterOutcome
		if err != nil {
			outcome = model.OutcomeGeneratorError
		}
		v.host.RecordAutoTransaction(ctx, task.Name, started, outcome)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return v.failScript(err)
	}
	if err := v.wait(ctx, &task.Task); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

// Stop runs the optional vu_stop hook and releases the watchdog. It never
// returns an error; hook failures are recorded through the host. A cancelled
// context still gets a short grace period so best-effort cleanup can run.
func (v *VU) Stop(ctx context.Context) {
	if v.stopped {
		return
	}
	v.stopped = true
	if ctx == nil {
		ctx = context.Background()
	}
	hookCtx := ctx
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		hookCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
	}
	defer v.stopWatchdog()
	if !v.started || v.prog.vuStop == nil {
		v.ctx = ctx
		return
	}
	v.ctx = hookCtx
	err := v.runScriptOp(func() error { return v.callWithCtx(v.prog.vuStop) })
	if err != nil {
		// Report cleanup failures even when the run context was already
		// cancelled; failScript uses the grace context we just ran with.
		_ = v.failScript(err)
	}
	v.ctx = ctx
}

// pickTask returns a weighted-random task.
func (v *VU) pickTask() *registeredTask {
	if len(v.prog.tasks) == 1 {
		return &v.prog.tasks[0]
	}
	n := v.rng.Intn(v.prog.totalWeight)
	for i := range v.prog.tasks {
		n -= v.prog.tasks[i].Weight
		if n < 0 {
			return &v.prog.tasks[i]
		}
	}
	return &v.prog.tasks[len(v.prog.tasks)-1]
}

// callWithCtx invokes a task/hook, passing ctx when the function accepts one.
func (v *VU) callWithCtx(fn starlark.Callable) error {
	args := starlark.Tuple{}
	if takesCtx(fn) {
		args = starlark.Tuple{v.ctxv}
	}
	_, err := starlark.Call(v.thread, fn, args, nil)
	return err
}

// takesCtx reports whether the callable wants the ctx argument. Functions
// declared with zero parameters (and no *args) are called without it.
func takesCtx(fn starlark.Callable) bool {
	if f, ok := fn.(*starlark.Function); ok {
		return f.NumParams() > 0 || f.HasVarargs()
	}
	return true
}

// wait applies the task think time: uniform in [WaitMinMS, WaitMaxMS].
func (v *VU) wait(ctx context.Context, task *Task) error {
	if task.WaitMaxMS <= 0 {
		return nil
	}
	lo := task.WaitMinMS
	if lo < 0 {
		lo = 0
	}
	hi := task.WaitMaxMS
	ms := lo
	if hi > lo {
		ms += v.rng.Intn(hi - lo + 1)
	}
	if ms <= 0 {
		return nil
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// doRequest executes one HTTP request through the host and classifies failures
// for the enclosing transaction/iteration.
func (v *VU) doRequest(req *exec.HTTPRequest) *responseValue {
	if v.host == nil {
		return newResponseValue(&exec.HTTPResponse{
			Err:     errors.New("no exec.Host available"),
			Outcome: model.OutcomeGeneratorError,
		})
	}
	resp := v.host.Do(v.context(), req)
	rv := newResponseValue(resp)
	if !rv.ok {
		v.recordFailure(responseOutcome(resp))
	}
	return rv
}

// responseOutcome classifies a host response for transaction accounting.
func responseOutcome(resp *exec.HTTPResponse) model.Outcome {
	if resp == nil {
		return model.OutcomeGeneratorError
	}
	switch resp.Outcome {
	case model.OutcomeGeneratorError, model.OutcomeTargetError:
		return resp.Outcome
	}
	if resp.Err != nil {
		return model.OutcomeTargetError
	}
	return model.OutcomeSuccess
}

func (v *VU) recordFailure(outcome model.Outcome) {
	v.iterOutcome = mergeOutcome(v.iterOutcome, outcome)
	if v.txnDepth > 0 {
		v.txnOutcome = mergeOutcome(v.txnOutcome, outcome)
	}
}

func mergeOutcome(a, b model.Outcome) model.Outcome {
	if a == model.OutcomeGeneratorError || b == model.OutcomeGeneratorError {
		return model.OutcomeGeneratorError
	}
	if a == model.OutcomeTargetError || b == model.OutcomeTargetError {
		return model.OutcomeTargetError
	}
	return model.OutcomeSuccess
}

// failScript formats, records and returns err as a script error. A cancelled
// run context is returned as-is and not recorded as a script bug.
func (v *VU) failScript(err error) error {
	if err == nil {
		return nil
	}
	ctx := v.context()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	fe := formatScriptError(v.prog.filename, err)
	if v.host != nil {
		v.host.RecordScriptError(ctx, "script", fe)
	}
	return fe
}

// recordScriptError records a handled script error (continue_on_error path).
func (v *VU) recordScriptError(err error) {
	if err == nil || v.host == nil {
		return
	}
	fe := formatScriptError(v.prog.filename, err)
	v.host.RecordScriptError(v.context(), "script", fe)
}

// runScriptOp executes fn under the watchdog and interpreter step budget.
func (v *VU) runScriptOp(fn func() error) error {
	v.beginScriptOp()
	defer v.endScriptOp()
	return fn()
}

func (v *VU) beginScriptOp() {
	v.watchMu.Lock()
	if v.thread != nil {
		v.thread.Uncancel()
		base := v.thread.ExecutionSteps()
		limit := runtimeMaxSteps
		if base > ^uint64(0)-limit {
			limit = ^uint64(0)
		} else {
			limit += base
		}
		v.thread.SetMaxExecutionSteps(limit)
	}
	v.busy = true
	v.opStart = time.Now()
	v.fired = false
	v.opCancel = make(chan struct{})
	v.watchMu.Unlock()
}

func (v *VU) endScriptOp() {
	v.watchMu.Lock()
	v.busy = false
	v.opCancel = nil
	v.watchMu.Unlock()
}

// operationCancel returns the channel closed when the watchdog cancels the
// running operation (nil when no operation is active).
func (v *VU) operationCancel() <-chan struct{} {
	v.watchMu.Lock()
	defer v.watchMu.Unlock()
	return v.opCancel
}

func (v *VU) startWatchdog() {
	v.watchMu.Lock()
	if v.watchOn {
		v.watchMu.Unlock()
		return
	}
	v.watchOn = true
	v.watchStop = make(chan struct{})
	v.watchDone = make(chan struct{})
	stop, done := v.watchStop, v.watchDone
	v.watchMu.Unlock()
	go v.watchLoop(stop, done)
}

func (v *VU) watchLoop(stop, done chan struct{}) {
	timeout := watchdogTimeout
	interval := timeout / 8
	if interval < minWatchdogInterval {
		interval = minWatchdogInterval
	}
	if interval > maxWatchdogInterval {
		interval = maxWatchdogInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			v.watchMu.Lock()
			if v.busy && !v.fired && time.Since(v.opStart) > timeout {
				v.fired = true
				v.thread.Cancel(fmt.Sprintf("watchdog: script operation exceeded %s", timeout))
				if v.opCancel != nil {
					close(v.opCancel)
				}
			}
			v.watchMu.Unlock()
		}
	}
}

func (v *VU) stopWatchdog() {
	v.watchMu.Lock()
	if !v.watchOn {
		v.watchMu.Unlock()
		return
	}
	v.watchOn = false
	stop, done := v.watchStop, v.watchDone
	v.watchMu.Unlock()
	close(stop)
	<-done
}

// ---- host plumbing -------------------------------------------------------

func (v *VU) context() context.Context {
	if v.ctx != nil {
		return v.ctx
	}
	return context.Background()
}

func (v *VU) vuID() int {
	if v.host == nil {
		return 0
	}
	return v.host.VUID()
}

// baseURL returns the runtime base URL. The per-VU host wins when it has one
// (the engine knows the run configuration); the compile-time option is the
// fallback for offline use and tests.
func (v *VU) baseURL() string {
	if v.host != nil {
		if b := v.host.BaseURL(); b != "" {
			return b
		}
	}
	return v.prog.baseURL
}

// vars returns the live per-VU variable map. It prefers host.Vars() so the
// engine and the script share state; a private fallback is used when the host
// has no map.
func (v *VU) vars() map[string]string {
	if v.host != nil {
		if m := v.host.Vars(); m != nil {
			return m
		}
	}
	return v.localVars
}

func (v *VU) varsLookup(key string) (string, bool) {
	val, ok := v.vars()[key]
	return val, ok
}

func (v *VU) varsSet(key, val string) { v.vars()[key] = val }

func (v *VU) varsDelete(key string) bool {
	m := v.vars()
	if _, ok := m[key]; !ok {
		return false
	}
	delete(m, key)
	return true
}

func (v *VU) print(_ *starlark.Thread, msg string) {
	if v.host == nil {
		return
	}
	// host.Logf is documented as rate-limited; script print shares that budget
	// so a chatty loop cannot flood the run log.
	v.host.Logf(v.context(), "%s", msg)
}

// vuSeed derives a deterministic, well-mixed RNG seed from the VU id so runs
// with the same configuration are reproducible.
func vuSeed(host exec.Host) int64 {
	var id uint64
	if host != nil && host.VUID() > 0 {
		id = uint64(host.VUID())
	}
	return int64(mix64(id + 1))
}

func mix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
