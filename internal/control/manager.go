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
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"gostress/internal/engine"
	"gostress/internal/model"
	"gostress/internal/store"
	"gostress/internal/version"
)

// Common manager errors.
var (
	ErrRunActive   = errors.New("control: a run is already active")
	ErrRunNotFound = errors.New("control: run not found")
	ErrInvalid     = errors.New("control: invalid run request")
)

// Collector is the metrics sink/aggregator used by the manager.
type Collector interface {
	engine.Recorder
	Tick(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint
	Snapshot(now time.Time, includeSeries bool) model.Snapshot
	FinalSnapshot(now time.Time) model.Snapshot
	Series() []model.SeriesPoint
}

// CollectorOptions configures a per-run metrics collector.
type CollectorOptions struct {
	RunID     string
	RunName   string
	StartedAt time.Time
	Config    model.RunConfig
	Script    model.ScriptInfo
}

// HealthMonitor samples and classifies generator health.
type HealthMonitor interface {
	Sample(now time.Time) model.GeneratorSnapshot
	Current() model.GeneratorSnapshot
	Limited() bool
	State() model.HealthState
}

// HealthOptions configures a health monitor.
type HealthOptions struct {
	Thresholds model.HealthThresholds
}

// Runtime is a compiled scenario or script ready to spawn VU executors.
type Runtime interface {
	Info() model.ScriptInfo
	Summary() model.ValidationSummary
	Content() string
	BaseURL() string
	NewFactory(cfg model.RunConfig, runID string) (engine.Factory, error)
}

// Deps wires the manager to the outside world.
type Deps struct {
	Store        *store.Store
	NewCollector func(CollectorOptions) Collector
	NewHealth    func(HealthOptions) HealthMonitor
	Preflight    func(cfg model.RunConfig, dataDir string) []model.PreflightWarning
	Environment  func() model.Environment
	Host         func() (model.SystemSnapshot, bool)
	Logger       *slog.Logger
	TickInterval time.Duration
}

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
	preflight  []model.PreflightWarning
	content    string
	statusVal  atomic.Value // model.RunStatus
	snapshot   atomic.Value // model.Snapshot
	cancel     context.CancelFunc
	done       chan struct{}
	err        error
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
	if baseURL == "" {
		m.clearReservation()
		return model.Snapshot{}, fmt.Errorf("%w: base_url is required", ErrInvalid)
	}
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
	if m.deps.Preflight != nil {
		dataDir := ""
		if m.deps.Store != nil {
			dataDir = m.deps.Store.Root()
		}
		preflight = m.deps.Preflight(cfg, dataDir)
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
		health: healthMon, eng: eng, preflight: preflight, done: make(chan struct{}),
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

	ticker := time.NewTicker(m.deps.TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			st.eng.Abort()
			select {
			case <-errCh:
			case <-time.After(5 * time.Second):
			}
			m.finish(st, nil, model.RunStatusAborted)
			return
		case err := <-errCh:
			status := model.RunStatusCompleted
			if st.eng.Aborted() {
				status = model.RunStatusAborted
			}
			if err != nil {
				status = model.RunStatusFailed
			}
			m.finish(st, err, status)
			return
		case now := <-ticker.C:
			gen := st.health.Sample(now)
			m.attachHost(&gen)
			point := st.collector.Tick(now, gen)
			snap := m.buildSnapshot(st, now, false)
			snap.Generator = gen
			m.updateSnapshot(st, snap)
			if m.deps.Store != nil {
				_ = m.deps.Store.AppendSnapshot(snap)
			}
			m.publish(st, model.Event{Type: "point", RunID: st.id, Point: &point})
			m.publish(st, model.Event{Type: "snapshot", RunID: st.id, Snapshot: &snap})
		}
	}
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
	if snap.Quality.HealthState == "" {
		snap.Quality.HealthState = model.HealthOK
	}
	snap.Quality.GeneratorLimited = snap.Quality.GeneratorLimited || st.health.Limited()
	st.setStatus(snap.Status)
	st.finishedAt = &finished
	st.err = runErr
	m.updateSnapshot(st, snap)

	if m.deps.Store != nil {
		report := model.Report{
			SchemaVersion: 1,
			Environment:   m.environment(st.startedAt),
			ScriptContent: st.content,
			Snapshot:      snap,
		}
		report.Config = st.cfg.Redacted()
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

func (m *Manager) attachHost(gen *model.GeneratorSnapshot) {
	if m.deps.Host == nil {
		return
	}
	if sys, ok := m.deps.Host(); ok {
		gen.System = &sys
	}
}

func (m *Manager) buildSnapshot(st *runState, now time.Time, includeSeries bool) model.Snapshot {
	snap := st.collector.Snapshot(now, includeSeries)
	snap.RunID = st.id
	snap.Name = st.name
	snap.Status = st.getStatus()
	snap.StartedAt = st.startedAt
	snap.FinishedAt = st.finishedAt
	snap.ElapsedSeconds = now.Sub(st.startedAt).Seconds()
	snap.Config = st.cfg.Redacted()
	snap.Script = st.info
	snap.Users = st.eng.Users()
	snap.Preflight = st.preflight
	if snap.Quality.HealthState == "" {
		snap.Quality.HealthState = st.health.State()
	}
	if snap.Quality.HealthState == "" {
		snap.Quality.HealthState = model.HealthOK
	}
	snap.Quality.GeneratorLimited = snap.Quality.GeneratorLimited || st.health.Limited()
	if len(snap.Quality.Notes) == 0 {
		snap.Quality.Notes = qualityNotes(st.preflight)
	}
	return snap
}

func (m *Manager) updateSnapshot(st *runState, snap model.Snapshot) {
	st.snapshot.Store(snap)
}

func (m *Manager) environment(started time.Time) model.Environment {
	if m.deps.Environment != nil {
		env := m.deps.Environment()
		env.StartedAt = started
		return env
	}
	host, _ := os.Hostname()
	return model.Environment{
		Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH,
		CPUs: runtime.NumCPU(), GoVersion: runtime.Version(),
		GostressVersion: version.Version, StartedAt: started,
	}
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
			SchemaVersion: 1,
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
			// Drop the oldest event for slow consumers.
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

func qualityNotes(warnings []model.PreflightWarning) []string {
	notes := make([]string, 0, len(warnings))
	for _, w := range warnings {
		if w.Level == "warn" || w.Level == "critical" {
			notes = append(notes, w.Message)
		}
	}
	return notes
}
