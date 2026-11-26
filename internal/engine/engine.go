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

	"gostress/internal/exec"
	"gostress/internal/model"
	"gostress/internal/proto"
)

// Recorder is the metrics sink used by the engine. It must be safe for
// concurrent use.
type Recorder interface {
	RecordRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, errClass string)
	RecordTransaction(name string, outcome model.Outcome, elapsed time.Duration)
	RecordError(class, side, message, sample string)
	SetUsers(users model.UsersSnapshot)
}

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
}

// Engine owns the VU population and the shared HTTP client for one run.
type Engine struct {
	cfg       Config
	logger    *slog.Logger
	client    *httpClient
	protocols *proto.Runtime

	stopOnce sync.Once
	stopCh   chan struct{}

	runCtx   context.Context
	cancel   context.CancelFunc
	cancelMu sync.Mutex
	aborted  atomic.Bool
	stopping atomic.Bool
	started  atomic.Bool

	spawned    atomic.Int64
	active     atomic.Int64
	stopped    atomic.Int64
	vuErrs     atomic.Int64
	scriptLogs atomic.Int64
	wg         sync.WaitGroup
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
	e := &Engine{
		cfg:    cfg,
		logger: cfg.Logger,
		client: newHTTPClient(cfg.RunConfig),
		stopCh: make(chan struct{}),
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

// Run starts the spawner and blocks until the duration expires, Stop/Abort is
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

	var spawnWG sync.WaitGroup
	spawnWG.Add(1)
	go func() {
		defer spawnWG.Done()
		e.spawnLoop(runCtx)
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

	// The spawner must be fully stopped before WaitGroup.Wait: a concurrent
	// wg.Add from startVU would race with Wait when the counter drops to zero.
	spawnWG.Wait()
	if !e.aborted.Load() {
		e.waitVUs(2 * time.Second)
	}
	e.hardCancel()
	e.wg.Wait()
	e.client.closeIdle()
	if closer, ok := e.cfg.Factory.(interface{ Close() }); ok {
		closer.Close()
	}
	e.updateUsers()
	return nil
}

// Stop requests a graceful stop: no new VUs, in-flight iterations finish.
func (e *Engine) Stop() {
	e.stopping.Store(true)
	e.stopOnce.Do(func() { close(e.stopCh) })
}

// Abort cancels all in-flight work immediately.
func (e *Engine) Abort() {
	e.aborted.Store(true)
	e.stopping.Store(true)
	e.stopOnce.Do(func() { close(e.stopCh) })
	e.hardCancel()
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

// Users returns the current VU population counters.
func (e *Engine) Users() model.UsersSnapshot {
	return model.UsersSnapshot{
		Target:  e.cfg.RunConfig.Users,
		Spawned: int(e.spawned.Load()),
		Active:  int(e.active.Load()),
		Stopped: int(e.stopped.Load()),
	}
}

func (e *Engine) spawnLoop(ctx context.Context) {
	users := e.cfg.RunConfig.Users
	rate := e.cfg.RunConfig.SpawnRate
	if users <= 0 {
		return
	}
	if rate <= 0 {
		rate = float64(users)
	}
	interval := 100 * time.Millisecond
	perTick := rate * interval.Seconds()
	acc := 0.0
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil || e.stopping.Load() {
			return
		}
		acc += perTick
		n := int(acc)
		if n > 0 {
			acc -= float64(n)
			for i := 0; i < n; i++ {
				if int(e.spawned.Load()) >= users || e.stopping.Load() {
					break
				}
				e.startVU(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
		}
	}
}

func (e *Engine) startVU(ctx context.Context) {
	id := int(e.spawned.Load())
	e.spawned.Add(1)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.active.Add(1)
		e.updateUsers()
		defer func() {
			e.active.Add(-1)
			e.stopped.Add(1)
			e.updateUsers()
		}()
		h := newVUHost(e, id)
		defer h.closeProtocols()
		ex, err := e.cfg.Factory.NewVU(id, h)
		if err != nil {
			e.recordVUError(ctx, h, "vu_init", err)
			return
		}
		if err := ex.Start(ctx); err != nil {
			e.recordVUError(ctx, h, "vu_start", err)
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
		for {
			if ctx.Err() != nil || e.stopping.Load() {
				return
			}
			h.iter++
			if err := ex.Iterate(ctx); err != nil {
				if ctx.Err() != nil || e.stopping.Load() {
					return
				}
				e.recordVUError(ctx, h, "iteration", err)
			}
		}
	}()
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

var _ = fmt.Sprintf
