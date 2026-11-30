// Package control owns the single active load-test run, its lifecycle and the
// live snapshot stream. It is deliberately independent of the concrete metrics,
// health, scenario and script packages so they can evolve separately.
package control

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"gostress/internal/engine"
	"gostress/internal/model"
	gostressreport "gostress/internal/report"
	"gostress/internal/store"
)

// Common manager errors.
var (
	ErrRunActive   = errors.New("control: a run is already active")
	ErrRunNotFound = errors.New("control: run not found")
	ErrInvalid     = errors.New("control: invalid run request")
)

// Manager allows exactly one active run per process.
type Manager struct {
	deps Deps
	mu   sync.Mutex
	run  *runState
	subs map[string]map[chan model.Event]struct{}
	log  *slog.Logger
}

// New creates a manager.
func New(deps Deps) (*Manager, error) {
	if deps.NewCollector == nil || deps.NewHealth == nil {
		return nil, errors.New("control: collector and health factories are required")
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.TickInterval <= 0 {
		deps.TickInterval = time.Second
	}
	return &Manager{deps: deps, subs: map[string]map[chan model.Event]struct{}{}, log: deps.Logger}, nil
}

type runState struct {
	id         string
	name       string
	cfg        model.RunConfig
	script     model.Script
	info       model.ScriptInfo
	baseURL    string
	startedAt  time.Time
	finishedAt *time.Time
	status     model.RunStatus
	collector  Collector
	health     HealthMonitor
	eng        *engine.Engine
	rt         Runtime
	preflight  []model.PreflightWarning
	target     *targetSampler
	content    string

	thresholds       []model.Threshold
	thresholdResults []model.ThresholdResult
	thresholdAborted bool

	statusVal atomic.Value // model.RunStatus
	snapshot  atomic.Value // model.Snapshot
	cancel    context.CancelFunc
	done      chan struct{}
	err       error
}

// Start validates and starts one run, returning its first snapshot.
func (m *Manager) Start(ctx context.Context, cfg model.RunConfig, script model.Script, rt Runtime) (model.Snapshot, error) {
	m.mu.Lock()
	if m.run != nil {
		m.mu.Unlock()
		return model.Snapshot{}, ErrRunActive
	}
	m.run = &runState{} // reserve the slot
	m.mu.Unlock()

	started := time.Now().UTC()
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		m.clearReservation()
		return model.Snapshot{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if rt == nil {
		m.clearReservation()
		return model.Snapshot{}, fmt.Errorf("%w: nil runtime", ErrInvalid)
	}
	baseURL := rt.BaseURL()
	if baseURL == "" && cfg.BaseURL != "" {
		baseURL = cfg.BaseURL
	}
	if err := requireBaseURL(rt, baseURL); err != nil {
		m.clearReservation()
		return model.Snapshot{}, err
	}
	thresholds := mergeThresholds(rt.Thresholds(), cfg.Thresholds)
	runID := store.NewRunID()
	name := cfg.Name
	if name == "" {
		name = script.Name
	}
	if name == "" {
		name = "run"
	}
	info := rt.Info()
	if info.ID == "" {
		info = model.ScriptInfo{ID: script.ID, Name: script.Name, Type: script.Type, Hash: script.Hash}
	}
	var preflight []model.PreflightWarning
	if m.deps.PreflightWithDemand != nil || m.deps.Preflight != nil {
		dataDir := ""
		if m.deps.Store != nil {
			dataDir = m.deps.Store.Root()
		}
		preflight = m.runPreflight(cfg, dataDir, rt)
	}
	collector := m.deps.NewCollector(CollectorOptions{
		RunID: runID, RunName: name, StartedAt: started, Config: cfg.Redacted(), Script: info,
	})
	healthMon := m.deps.NewHealth(HealthOptions{Thresholds: healthThresholds(cfg)})
	gen := healthMon.Sample(started)
	m.attachHost(&gen)

	factory, err := rt.NewFactory(cfg, runID)
	if err != nil {
		m.clearReservation()
		return model.Snapshot{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	eng, err := engine.New(engine.Config{
		RunID: runID, RunName: name, RunConfig: cfg, ScriptInfo: info,
		Factory: factory, Recorder: collector, Logger: m.log, Env: os.Getenv, BaseURL: baseURL,
	})
	if err != nil {
		m.clearReservation()
		return model.Snapshot{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	st := &runState{
		id: runID, name: name, cfg: cfg, script: script, info: info, baseURL: baseURL,
		startedAt: started, collector: collector, content: rt.Content(),
		health: healthMon, eng: eng, rt: rt, preflight: preflight, done: make(chan struct{}),
		thresholds: thresholds,
	}
	st.setStatus(model.RunStatusRunning)
	snap := collector.Snapshot(started, false)
	snap.RunID = runID
	snap.Name = name
	snap.Status = model.RunStatusRunning
	snap.StartedAt = started
	snap.Config = cfg.Redacted()
	snap.Script = info
	snap.Users = eng.Users()
	snap.Preflight = preflight
	snap.Generator = gen
	snap.Quality = model.Quality{HealthState: gen.State, Notes: qualityNotes(preflight)}
	if snap.Quality.HealthState == "" {
		snap.Quality.HealthState = model.HealthOK
	}
	st.snapshot.Store(snap)

	if m.deps.Store != nil {
		if err := m.deps.Store.CreateRun(store.RunRecord{
			SchemaVersion: 1, RunID: runID, Name: name, Status: model.RunStatusRunning,
			StartedAt: started, Config: cfg.Redacted(), Script: info,
		}, rt.Content()); err != nil {
			m.clearReservation()
			return model.Snapshot{}, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}

	runCtx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	m.mu.Lock()
	m.run = st
	m.mu.Unlock()

	go m.runLoop(runCtx, st)
	m.publish(st, model.Event{Type: "state", RunID: runID, Status: model.RunStatusRunning, Message: "run started"})
	return snap, nil
}

func (m *Manager) clearReservation() {
	m.mu.Lock()
	m.run = nil
	m.mu.Unlock()
}

func (m *Manager) runLoop(ctx context.Context, st *runState) {
	defer close(st.done)
	errCh := make(chan error, 1)
	go func() { errCh <- st.eng.Run(ctx) }()
	if st.cfg.TargetMetrics != nil {
		st.target = startTargetSampler(ctx, *st.cfg.TargetMetrics)
	}

	ticker := time.NewTicker(m.deps.TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			st.eng.Abort()
			select {
			case <-errCh:
			case <-time.After(abortGrace):
			}
			m.finish(st, nil, model.RunStatusAborted)
			return
		case err := <-errCh:
			m.finish(st, err, runResultStatus(st.eng.Aborted(), err))
			return
		case now := <-ticker.C:
			gen := st.health.Sample(now)
			m.attachHost(&gen)
			point := st.collector.Tick(now, gen)
			snap := m.buildSnapshot(st, now, false)
			snap.Generator = gen
			if st.target != nil {
				snap.Target = st.target.report(false)
			}
			m.abortOnThresholds(st, &snap, now)
			m.updateSnapshot(st, snap)
			if m.deps.Store != nil {
				_ = m.deps.Store.AppendSnapshot(snap)
			}
			m.publish(st, model.Event{Type: "point", RunID: st.id, Point: &point})
			m.publish(st, model.Event{Type: "snapshot", RunID: st.id, Snapshot: &snap})
		}
	}
}

// runPreflight prefers the socket-aware preflight and forwards the compiled
// scenario's per-VU socket footprint.
func (m *Manager) runPreflight(cfg model.RunConfig, dataDir string, rt Runtime) []model.PreflightWarning {
	if m.deps.PreflightWithDemand != nil {
		demand := model.SocketDemand{}
		if demander, ok := rt.(SocketDemander); ok {
			demand = demander.SocketDemand()
		}
		return m.deps.PreflightWithDemand(cfg, dataDir, demand)
	}
	return m.deps.Preflight(cfg, dataDir)
}

func (m *Manager) finish(st *runState, runErr error, status model.RunStatus) {

	now := time.Now().UTC()
	// Keep the last during-load health sample for the report; sampling after the
	// engine stopped would show an idle CPU/GC value that misrepresents the run.
	gen := st.health.Current()
	_ = st.health.Sample(now)
	latest := st.health.Current()
	gen.State = latest.State
	gen.Events = latest.Events
	m.attachHost(&gen)
	st.collector.Tick(now, gen)
	snap := m.buildSnapshot(st, now, true)
	snap.Generator = gen
	if st.target != nil {
		snap.Target = st.target.stopAndReport()
	}
	snap.Status = status
	finished := now
	snap.FinishedAt = &finished
	snap.ElapsedSeconds = now.Sub(st.startedAt).Seconds()
	if st.eng.Aborted() && status == model.RunStatusCompleted {
		snap.Status = model.RunStatusAborted
	}
	if runErr != nil {
		snap.Quality.Notes = append(snap.Quality.Notes, "engine error: "+runErr.Error())
	}
	if snap.Status == model.RunStatusAborted {
		snap.Quality.Notes = append(snap.Quality.Notes, "run was aborted; metrics cover only the completed portion")
	}
	snap.Quality.GeneratorLimited = snap.Quality.GeneratorLimited || st.health.Limited()
	addScheduleNotes(&snap)
	m.finalizeThresholds(st, &snap, now)
	snap.Validity = computeValidity(snap)
	snap.Steady = computeSteady(st.collector.Series(), st.cfg.WarmupSeconds)
	snap.Capacity = gostressreport.ComputeCapacity(model.Report{Snapshot: snap})
	st.setStatus(snap.Status)
	st.finishedAt = &finished
	st.err = runErr
	m.updateSnapshot(st, snap)

	if m.deps.Store != nil {
		report := model.Report{
			SchemaVersion: model.ReportSchemaVersion,
			Environment:   m.environment(st.startedAt),
			ScriptContent: st.content,
			Snapshot:      snap,
		}
		report.Config = st.cfg.Redacted()
		m.collectArtifacts(st, &report)
		if err := m.deps.Store.FinishRun(report); err != nil {
			m.log.Error("persist report failed", "run_id", st.id, "error", err)
		}
	}
	m.publish(st, model.Event{Type: "done", RunID: st.id, Status: snap.Status, Message: "run finished"})
	m.mu.Lock()
	if m.run == st {
		m.run = nil
	}
	m.mu.Unlock()
}

// Active returns the current active snapshot or nil.
func (m *Manager) Active() *model.Snapshot {
	m.mu.Lock()
	st := m.run
	m.mu.Unlock()
	if st == nil {
		return nil
	}
	v := st.snapshot.Load()
	if v == nil {
		return nil
	}
	snap := v.(model.Snapshot)
	return &snap
}

// Get returns a live or persisted snapshot.
func (m *Manager) Get(runID string) (model.Snapshot, error) {
	m.mu.Lock()
	st := m.run
	m.mu.Unlock()
	if st != nil && st.id == runID {
		if v := st.snapshot.Load(); v != nil {
			return v.(model.Snapshot), nil
		}
	}
	if m.deps.Store == nil {
		return model.Snapshot{}, ErrRunNotFound
	}
	return m.deps.Store.LatestSnapshot(runID)
}

// Snapshot returns a snapshot for a live or persisted run, optionally limited
// to the newest seriesLimit points.
func (m *Manager) Snapshot(runID string, seriesLimit int) (model.Snapshot, error) {
	m.mu.Lock()
	st := m.run
	m.mu.Unlock()
	if st != nil && st.id == runID {
		v := st.snapshot.Load()
		if v == nil {
			return model.Snapshot{}, ErrRunNotFound
		}
		snap := v.(model.Snapshot)
		snap.Series = st.collector.Series()
		snap.ElapsedSeconds = time.Since(st.startedAt).Seconds()
		snap.Users = st.eng.Users()
		if seriesLimit > 0 && len(snap.Series) > seriesLimit {
			snap.Series = snap.Series[len(snap.Series)-seriesLimit:]
		}
		return snap, nil
	}
	if m.deps.Store == nil {
		return model.Snapshot{}, ErrRunNotFound
	}
	snap, err := m.deps.Store.LatestSnapshot(runID)
	if err != nil {
		return model.Snapshot{}, err
	}
	if seriesLimit > 0 && len(snap.Series) > seriesLimit {
		snap.Series = snap.Series[len(snap.Series)-seriesLimit:]
	}
	return snap, nil
}

// Stop requests a graceful stop for the active run.
func (m *Manager) Stop(runID string) error {
	m.mu.Lock()
	st := m.run
	m.mu.Unlock()
	if st == nil || st.id != runID {
		return ErrRunNotFound
	}
	st.setStatus(model.RunStatusStopping)
	st.eng.Stop()
	m.publish(st, model.Event{Type: "state", RunID: st.id, Status: model.RunStatusStopping, Message: "graceful stop requested"})
	return nil
}

// Abort cancels the active run immediately.
func (m *Manager) Abort(runID string) error {
	m.mu.Lock()
	st := m.run
	m.mu.Unlock()
	if st == nil || st.id != runID {
		return ErrRunNotFound
	}
	st.setStatus(model.RunStatusStopping)
	st.eng.Abort()
	if st.cancel != nil {
		st.cancel()
	}
	m.publish(st, model.Event{Type: "state", RunID: st.id, Status: model.RunStatusStopping, Message: "abort requested"})
	return nil
}

// List returns run history.
func (m *Manager) List(limit, offset int) ([]model.RunSummary, int, error) {
	if m.deps.Store == nil {
		return nil, 0, nil
	}
	return m.deps.Store.ListRuns(limit, offset)
}

// Delete removes a finished run.
func (m *Manager) Delete(runID string) error {
	m.mu.Lock()
	active := m.run
	m.mu.Unlock()
	if active != nil && active.id == runID {
		return ErrRunActive
	}
	if m.deps.Store == nil {
		return ErrRunNotFound
	}
	return m.deps.Store.DeleteRun(runID)
}

// Report returns the final report for a run.
func (m *Manager) Report(runID string) (model.Report, error) {
	m.mu.Lock()
	active := m.run
	m.mu.Unlock()
	if active != nil && active.id == runID {
		snap, _ := m.Get(runID)
		return model.Report{
			SchemaVersion: model.ReportSchemaVersion,
			Environment:   m.environment(active.startedAt),
			ScriptContent: active.content,
			Snapshot:      snap,
		}, nil
	}
	if m.deps.Store == nil {
		return model.Report{}, ErrRunNotFound
	}
	return m.deps.Store.GetReport(runID)
}

// Subscribe returns a live event channel for an active run.
func (m *Manager) Subscribe(runID string) (<-chan model.Event, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run == nil || m.run.id != runID {
		return nil, nil, ErrRunNotFound
	}
	ch := make(chan model.Event, 8)
	if m.subs[runID] == nil {
		m.subs[runID] = map[chan model.Event]struct{}{}
	}
	m.subs[runID][ch] = struct{}{}
	unsub := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.subs[runID] != nil {
			delete(m.subs[runID], ch)
			if len(m.subs[runID]) == 0 {
				delete(m.subs, runID)
			}
		}
	}
	return ch, unsub, nil
}

func (m *Manager) publish(st *runState, event model.Event) {
	m.mu.Lock()
	chans := make([]chan model.Event, 0, len(m.subs[st.id]))
	for ch := range m.subs[st.id] {
		chans = append(chans, ch)
	}
	m.mu.Unlock()
	for _, ch := range chans {
		select {
		case ch <- event:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- event:
			default:
			}
		}
	}
}

// Shutdown aborts and waits for the active run.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	st := m.run
	m.mu.Unlock()
	if st == nil {
		return nil
	}
	_ = m.Abort(st.id)
	select {
	case <-st.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (st *runState) setStatus(s model.RunStatus) { st.statusVal.Store(s) }

func (st *runState) getStatus() model.RunStatus {
	if v := st.statusVal.Load(); v != nil {
		return v.(model.RunStatus)
	}
	return ""
}

func healthThresholds(cfg model.RunConfig) model.HealthThresholds {
	if cfg.Health != nil {
		return *cfg.Health
	}
	return model.HealthThresholds{}
}
