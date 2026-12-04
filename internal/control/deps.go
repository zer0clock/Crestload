package control

import (
	"log/slog"
	"time"

	"crestload/internal/engine"
	"crestload/internal/model"
	"crestload/internal/store"
)

// Collector is the metrics sink/aggregator used by the manager.
type Collector interface {
	engine.Recorder
	Tick(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint
	// TickFinal closes the last, partial interval of a stopping run.
	TickFinal(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint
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
	RequiresBaseURL() bool
	// Thresholds are the scenario-level gate assertions, merged with run-level
	// thresholds when the run starts.
	Thresholds() []model.Threshold
	// RenderSummary runs the optional summary hook and returns filename->content.
	RenderSummary() (map[string]string, error)
	NewFactory(cfg model.RunConfig, runID string) (engine.Factory, error)
}

// SocketDemander is an optional Runtime extension: the compiled scenario's
// per-VU socket footprint, used by preflight to size the port budget.
type SocketDemander interface {
	SocketDemand() model.SocketDemand
}

// Deps wires the manager to the outside world.
type Deps struct {
	Store        *store.Store
	NewCollector func(CollectorOptions) Collector
	NewHealth    func(HealthOptions) HealthMonitor
	Preflight    func(cfg model.RunConfig, dataDir string) []model.PreflightWarning
	// PreflightWithDemand is the socket-aware preflight. When set it takes
	// precedence over Preflight; Preflight remains for embedders that do not
	// compile scenarios.
	PreflightWithDemand func(cfg model.RunConfig, dataDir string, demand model.SocketDemand) []model.PreflightWarning
	// EvaluateThresholds evaluates gate assertions against a snapshot. It is
	// injected so control stays independent of the threshold implementation.
	EvaluateThresholds func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult
	Environment        func() model.Environment
	Host               func() (model.SystemSnapshot, bool)
	Logger             *slog.Logger
	TickInterval       time.Duration
	// Raw enables optional raw sample output for the next started run.
	Raw *engine.RawOptions
}
