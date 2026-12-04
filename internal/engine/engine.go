// Package engine runs load-test VUs, executes compiled scenarios and records
// request/transaction results through a Recorder.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/proto"
)

// Recorder is the metrics sink used by the engine. It must be safe for
// concurrent use.
type Recorder interface {
	RecordRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, errClass string)
	RecordTransaction(name string, outcome model.Outcome, elapsed time.Duration)
	RecordError(class, side, message, sample string)
	SetUsers(users model.UsersSnapshot)
}

// Optional recorder extensions. The engine type-asserts them so existing
// implementations keep working unchanged.
type (
	// ScheduleRecorder counts scheduled iterations (arrival-rate executors).
	ScheduleRecorder interface{ RecordScheduled(n int64) }
	// DropRecorder counts iterations that could not start in time.
	DropRecorder interface{ RecordDropped(n int64) }
	// LagRecorder records the delay between the scheduled and actual start.
	LagRecorder interface{ RecordIterationLag(d time.Duration) }
	// StatusRecorder counts HTTP response status codes.
	StatusRecorder interface{ RecordStatus(code int) }
	// TimingRecorder records connection phase durations of one request.
	TimingRecorder interface {
		RecordTiming(dns, connect, tls, ttfb, transfer time.Duration)
	}
	// CustomRecorder records user-defined metric samples from scripts.
	CustomRecorder interface {
		RecordCustom(name, kind string, value float64)
	}
	// ShedRecorder counts iterations the generator delayed on purpose because
	// it had exhausted a local resource.
	ShedRecorder interface {
		RecordShed(n int64)
	}
	// GroupRecorder aggregates metrics by scenario group.
	GroupRecorder interface {
		RecordRequestGroup(group, name string, outcome model.Outcome, elapsed time.Duration)
		RecordTransactionGroup(group, name string, outcome model.Outcome, elapsed time.Duration)
	}
)

// Executor runs one VU's workload.
type Executor interface {
	Start(ctx context.Context) error
	Iterate(ctx context.Context) error
	Stop(ctx context.Context)
}

// Factory creates a per-VU executor bound to a Host.
type Factory interface {
	NewVU(vuID int, host exec.Host) (Executor, error)
}

// LifecycleHooks is an optional factory extension: Setup runs once before any
// VU starts, Teardown runs once after all VUs stopped.
type LifecycleHooks interface {
	Setup(ctx context.Context, host exec.Host) error
	Teardown(ctx context.Context, host exec.Host) error
}

// Lifecycle hook budgets.
const (
	setupTimeout    = 60 * time.Second
	teardownTimeout = 10 * time.Second
)

// Config is the immutable input of one engine run.
type Config struct {
	RunID      string
	RunName    string
	RunConfig  model.RunConfig
	ScriptInfo model.ScriptInfo
	Factory    Factory
	Recorder   Recorder
	Logger     *slog.Logger
	Env        func(string) string
	BaseURL    string
	// Raw enables optional raw request/transaction sampling.
	Raw *RawOptions
}

type vuHandle struct {
	id     int
	stop   chan struct{}
	done   chan struct{}
	stopMu sync.Once
}

func (h *vuHandle) requestStop() { h.stopMu.Do(func() { close(h.stop) }) }

func (h *vuHandle) stopped() bool {
	select {
	case <-h.stop:
		return true
	default:
		return false
	}
}

// Engine owns the VU population and the shared HTTP client for one run.
type Engine struct {
	cfg       Config
	logger    *slog.Logger
	client    *httpClient
	protocols *proto.Runtime
	profile   model.LoadProfile

	stopOnce  sync.Once
	drainOnce sync.Once
	stopCh    chan struct{}
	drainCh   chan struct{}

	runCtx   context.Context
	maxIter  int64
	iterDone atomic.Int64
	cancel   context.CancelFunc
	cancelMu sync.Mutex
	aborted  atomic.Bool
	stopping atomic.Bool
	started  atomic.Bool
	draining atomic.Bool

	spawned    atomic.Int64
	active     atomic.Int64
	stopped    atomic.Int64
	vuErrs     atomic.Int64
	scriptLogs atomic.Int64
	targetVUs  atomic.Int64
	wg         sync.WaitGroup

	vusMu   sync.Mutex
	vus     map[int]*vuHandle
	permits chan arrivalPermit

	raw         *rawRing
	rawSink     func([]RawSample) error
	rawRate     float64
	rawDisabled atomic.Bool
	rawDone     chan struct{}

	// shed throttles iterations after local resource exhaustion so a failure
	// storm cannot consume the whole machine.
	shed *shedGate
}

// New validates config and prepares the engine. It does not start any VU.
func New(cfg Config) (*Engine, error) {
	if cfg.Factory == nil {
		return nil, errors.New("engine: Factory is required")
	}
	if cfg.Recorder == nil {
		return nil, errors.New("engine: Recorder is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Env == nil {
		cfg.Env = os.Getenv
	}
	profile := cfg.RunConfig.EffectiveProfile()
	client, err := newHTTPClient(cfg.RunConfig)
	if err != nil {
		return nil, err
	}
	e := &Engine{
		cfg:     cfg,
		logger:  cfg.Logger,
		client:  client,
		profile: profile,
		maxIter: int64(cfg.RunConfig.MaxIterations),
		stopCh:  make(chan struct{}),
		drainCh: make(chan struct{}),
		vus:     map[int]*vuHandle{},
		shed:    newShedGate(),
	}
	e.shed.onStorm = e.releaseIdleConns
	// Legacy shorthand keeps "target" meaning the configured VU count even
	// before the scheduler applies the profile; profiles report TargetAt(0).
	if cfg.RunConfig.Profile == nil {
		e.targetVUs.Store(int64(cfg.RunConfig.Users))
	} else {
		e.targetVUs.Store(int64(profile.TargetAt(0) + 0.5))
	}
	if cfg.Raw != nil && cfg.Raw.Sink != nil {
		e.raw = newRawRing()
		e.rawSink = cfg.Raw.Sink
		e.rawRate = cfg.Raw.SampleRate
		if e.rawRate <= 0 {
			e.rawRate = 1
		}
		e.rawDone = make(chan struct{})
	}
	if provider, ok := cfg.Factory.(interface {
		Protocols() (*proto.Runtime, error)
	}); ok {
		protocols, err := provider.Protocols()
		if err != nil {
			return nil, errors.New("engine: protocol runtime: " + err.Error())
		}
		e.protocols = protocols
	}
	return e, nil
}

// Run starts the scheduler and blocks until the duration expires, Stop/Abort is
// called, or the parent context is canceled.
func (e *Engine) Run(ctx context.Context) error {
	if !e.started.CompareAndSwap(false, true) {
		return errors.New("engine: Run called twice")
	}
	runCtx, cancel := context.WithCancel(ctx)
	e.cancelMu.Lock()
	e.runCtx = runCtx
	e.cancel = cancel
	e.cancelMu.Unlock()
	defer cancel()

	if hooks, ok := e.cfg.Factory.(LifecycleHooks); ok {
		setupCtx, setupCancel := context.WithTimeout(runCtx, setupTimeout)
		err := hooks.Setup(setupCtx, newVUHost(e, -1))
		setupCancel()
		if err != nil {
			e.cfg.Recorder.RecordError("setup", "scenario", err.Error(), "")
			return fmt.Errorf("setup hook: %w", err)
		}
		defer func() {
			teardownCtx, teardownCancel := context.WithTimeout(context.Background(), teardownTimeout)
			defer teardownCancel()
			if err := hooks.Teardown(teardownCtx, newVUHost(e, -1)); err != nil {
				e.logger.Warn("teardown hook failed", "run_id", e.cfg.RunID, "error", err)
				e.cfg.Recorder.RecordError("teardown", "scenario", err.Error(), "")
			}
		}()
	}

	if e.profile.IsArrivalRate() {
		e.startArrivalWorkers(runCtx)
	}

	var rawWG sync.WaitGroup
	if e.raw != nil {
		rawWG.Add(1)
		go func() {
			defer rawWG.Done()
			e.rawDrainLoop(e.rawDone)
		}()
	}

	var schedWG sync.WaitGroup
	schedWG.Add(1)
	go func() {
		defer schedWG.Done()
		if e.profile.IsArrivalRate() {
			e.arrivalLoop(runCtx)
			return
		}
		e.closedLoop(runCtx)
	}()

	var durationC <-chan time.Time
	if d := e.cfg.RunConfig.Duration(); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		durationC = t.C
	}

	select {
	case <-ctx.Done():
		e.aborted.Store(true)
		e.stopping.Store(true)
		e.hardCancel()
	case <-e.stopCh:
		e.stopping.Store(true)
	case <-durationC:
		e.stopping.Store(true)
	}

	// Stop scheduling, then let in-flight iterations finish within the graceful
	// stop budget. Only after schedulers return can wg.Wait be called safely.
	e.beginDrain()
	schedWG.Wait()
	if e.aborted.Load() {
		e.hardCancel()
	} else {
		e.waitVUs(e.gracefulStop())
	}
	e.hardCancel()
	e.wg.Wait()
	if e.raw != nil {
		close(e.rawDone)
		rawWG.Wait()
		e.drainRaw()
	}
	e.client.closeIdle()
	if closer, ok := e.cfg.Factory.(interface{ Close() }); ok {
		closer.Close()
	}
	e.updateUsers()
	return nil
}

func (e *Engine) gracefulStop() time.Duration {
	seconds := e.profile.GracefulStopSeconds
	if seconds <= 0 {
		seconds = 2
	}
	return time.Duration(seconds) * time.Second
}

func (e *Engine) beginDrain() {
	e.drainOnce.Do(func() {
		e.draining.Store(true)
		close(e.drainCh)
	})
}

func (e *Engine) drainingNow() bool {
	return e.draining.Load() || e.stopping.Load()
}

// Stop requests a graceful stop: no new iterations, in-flight ones finish.
func (e *Engine) Stop() {
	e.stopping.Store(true)
	e.stopOnce.Do(func() {
		close(e.stopCh)
		e.beginDrain()
	})
}

// Abort cancels all in-flight work immediately.
func (e *Engine) Abort() {
	e.aborted.Store(true)
	e.stopping.Store(true)
	e.stopOnce.Do(func() { close(e.stopCh) })
	e.beginDrain()
	e.hardCancel()
}

// countIteration reports whether the run reached its iteration cap.
func (e *Engine) countIteration() bool {
	if e.maxIter <= 0 {
		return false
	}
	return e.iterDone.Add(1) >= e.maxIter
}

func (e *Engine) hardCancel() {
	e.cancelMu.Lock()
	cancel := e.cancel
	e.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Aborted reports whether Abort or parent-context cancellation was observed.
func (e *Engine) Aborted() bool { return e.aborted.Load() }

// Users returns the current VU population counters. Target is the dynamic
// target from the load profile (or the arrival-rate worker pool size).
func (e *Engine) Users() model.UsersSnapshot {
	return model.UsersSnapshot{
		Target:  int(e.targetVUs.Load()),
		Spawned: int(e.spawned.Load()),
		Active:  int(e.active.Load()),
		Stopped: int(e.stopped.Load()),
	}
}

func (e *Engine) registerVU(h *vuHandle) {
	e.vusMu.Lock()
	e.vus[h.id] = h
	e.vusMu.Unlock()
}

func (e *Engine) unregisterVU(h *vuHandle) {
	e.vusMu.Lock()
	delete(e.vus, h.id)
	e.vusMu.Unlock()
}

func (e *Engine) activeVUs() []*vuHandle {
	e.vusMu.Lock()
	defer e.vusMu.Unlock()
	out := make([]*vuHandle, 0, len(e.vus))
	for _, h := range e.vus {
		out = append(out, h)
	}
	return out
}

func (e *Engine) startVU(ctx context.Context) *vuHandle {
	id := int(e.spawned.Load())
	e.spawned.Add(1)
	h := &vuHandle{id: id, stop: make(chan struct{}), done: make(chan struct{})}
	e.registerVU(h)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer close(h.done)
		defer e.unregisterVU(h)
		e.active.Add(1)
		e.updateUsers()
		defer func() {
			e.active.Add(-1)
			e.stopped.Add(1)
			e.updateUsers()
		}()
		host := newVUHost(e, id)
		defer host.closeProtocols()
		ex, err := e.cfg.Factory.NewVU(id, host)
		if err != nil {
			e.recordVUError(ctx, host, "vu_init", err)
			return
		}
		if err := ex.Start(ctx); err != nil {
			e.recordVUError(ctx, host, "vu_start", err)
			stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			ex.Stop(stopCtx)
			cancel()
			return
		}
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			ex.Stop(stopCtx)
			cancel()
		}()
		if e.profile.IsArrivalRate() {
			e.arrivalWorker(ctx, h, ex, host)
			return
		}
		e.closedVULoop(ctx, h, ex, host)
	}()
	return h
}

// closedVULoop runs iterations until stopped. Each iteration is a complete
// think-time cycle; ramp-down stops the loop after the current iteration.
func (e *Engine) closedVULoop(ctx context.Context, h *vuHandle, ex Executor, host *vuHost) {
	for {
		if ctx.Err() != nil || e.drainingNow() || h.stopped() {
			return
		}
		if e.shed.wait(ctx) {
			e.recordShed(1)
		}
		host.iter++
		if err := ex.Iterate(ctx); err != nil {
			if ctx.Err() != nil || e.drainingNow() {
				return
			}
			e.recordVUError(ctx, host, "iteration", err)
		}
		if e.countIteration() {
			e.Stop()
			return
		}
	}
}

// releaseIdleConns frees the HTTP idle pool when the shed gate reports a local
// resource storm. Idle keep-alive connections hold ephemeral ports that a
// waiting request cannot use, and releasing them is the only way a generator
// can give ports back while it is still failing to dial.
func (e *Engine) releaseIdleConns() {
	if e.client != nil {
		e.client.closeIdle()
	}
}

// recordShed forwards deliberately delayed iterations to the recorder.
func (e *Engine) recordShed(n int64) {
	if recorder, ok := e.cfg.Recorder.(ShedRecorder); ok {
		recorder.RecordShed(n)
	}
}

func (e *Engine) recordVUError(ctx context.Context, h *vuHost, class string, err error) {
	n := e.vuErrs.Add(1)
	if n <= 20 {
		e.logger.Warn("vu error", "run_id", e.cfg.RunID, "vu", h.vuID, "class", class, "error", err, "count", n)
	}
	if class == "vu_init" || class == "vu_start" {
		e.cfg.Recorder.RecordError(class, "scenario", err.Error(), "")
	}
}

func (e *Engine) scriptLogf(h *vuHost, msg string) {
	n := e.scriptLogs.Add(1)
	if n <= 20 || n%1000 == 0 {
		e.logger.Info("script", "run_id", e.cfg.RunID, "vu", h.vuID, "message", msg, "count", n)
	}
}

func (e *Engine) updateUsers() {
	e.cfg.Recorder.SetUsers(e.Users())
}

func (e *Engine) waitVUs(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		e.hardCancel()
	}
}
