// Package model contains the shared types exchanged between the load engine,
// metrics collector, persistence layer, HTTP API and the embedded web UI.
package model

import (
	"strings"
	"time"
)

// RunStatus is the lifecycle state of a load test run.
type RunStatus string

const (
	RunStatusStarting    RunStatus = "starting"
	RunStatusRunning     RunStatus = "running"
	RunStatusStopping    RunStatus = "stopping"
	RunStatusCompleted   RunStatus = "completed"
	RunStatusAborted     RunStatus = "aborted"
	RunStatusFailed      RunStatus = "failed"
	RunStatusInterrupted RunStatus = "interrupted"
)

// Active reports whether the run still occupies the single active-run slot.
func (s RunStatus) Active() bool {
	return s == RunStatusStarting || s == RunStatusRunning || s == RunStatusStopping
}

// Terminal reports whether no more metrics will be produced.
func (s RunStatus) Terminal() bool {
	switch s {
	case RunStatusCompleted, RunStatusAborted, RunStatusFailed, RunStatusInterrupted:
		return true
	}
	return false
}

// Outcome classifies a request or transaction result.
type Outcome string

const (
	OutcomeSuccess        Outcome = "success"
	OutcomeTargetError    Outcome = "target_error"
	OutcomeGeneratorError Outcome = "generator_error"
)

// ScriptType identifies the scenario dialect.
type ScriptType string

const (
	ScriptTypeYAML     ScriptType = "yaml"
	ScriptTypeStarlark ScriptType = "starlark"
)

// Script is a stored scenario (source plus metadata).
type Script struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Type      ScriptType `json:"type"`
	Content   string     `json:"content"`
	Hash      string     `json:"hash"`
	Size      int        `json:"size"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// ScriptMeta is a Script without its source, used by list endpoints.
type ScriptMeta struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Type      ScriptType `json:"type"`
	Hash      string     `json:"hash"`
	Size      int        `json:"size"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Meta returns the script without content.
func (s Script) Meta() ScriptMeta {
	return ScriptMeta{ID: s.ID, Name: s.Name, Type: s.Type, Hash: s.Hash, Size: s.Size, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}

// ScriptInfo is the immutable script identity captured at run start.
type ScriptInfo struct {
	ID   string     `json:"id"`
	Name string     `json:"name"`
	Type ScriptType `json:"type"`
	Hash string     `json:"hash"`
}

// WaitMS is a uniform think-time range in milliseconds.
type WaitMS struct {
	MinMS int `json:"min_ms"`
	MaxMS int `json:"max_ms"`
}

// HTTPOptions configures the HTTP driver for a run.
type HTTPOptions struct {
	TimeoutMS             int  `json:"timeout_ms"`
	ConnectTimeoutMS      int  `json:"connect_timeout_ms"`
	MaxConnsPerHost       int  `json:"max_conns_per_host"`
	FollowRedirects       bool `json:"follow_redirects"`
	HTTP2                 bool `json:"http2"`
	TLSInsecureSkipVerify bool `json:"tls_insecure_skip_verify"`
	// DisableTiming turns off the httptrace phase timing (dns/connect/tls/ttfb).
	DisableTiming bool `json:"disable_timing,omitempty"`
	// DisableCompression turns off transparent gzip negotiation/decompression.
	DisableCompression bool `json:"disable_compression,omitempty"`
	// ProxyURL routes requests through an HTTP(S) proxy.
	ProxyURL string `json:"proxy_url,omitempty"`
	// CAFile/CertFile/KeyFile configure custom roots and mutual TLS.
	CAFile   string `json:"ca_file,omitempty"`
	CertFile string `json:"cert_file,omitempty"`
	KeyFile  string `json:"key_file,omitempty"`
	// DNSTTLMS caches DNS answers for this long (0 disables the cache).
	DNSTTLMS int `json:"dns_ttl_ms,omitempty"`
	// HostHeader overrides the HTTP Host header (virtual-host load testing).
	HostHeader string            `json:"host_header,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// BaseURLTarget is one weighted target base URL.
type BaseURLTarget struct {
	URL    string `json:"url"`
	Weight int    `json:"weight,omitempty"`
}

// HealthThresholds overrides generator health limits. Zero values mean "use default".
type HealthThresholds struct {
	CPUWarn          float64 `json:"cpu_warn,omitempty"`
	CPUCrit          float64 `json:"cpu_crit,omitempty"`
	GCCPUWarn        float64 `json:"gc_cpu_warn,omitempty"`
	GCCPUCrit        float64 `json:"gc_cpu_crit,omitempty"`
	SchedP99WarnMS   float64 `json:"sched_p99_warn_ms,omitempty"`
	SchedP99CritMS   float64 `json:"sched_p99_crit_ms,omitempty"`
	GeneratorErrWarn float64 `json:"generator_err_warn,omitempty"`
	GeneratorErrCrit float64 `json:"generator_err_crit,omitempty"`
}

// RunConfig is the user supplied configuration for one load test.
type RunConfig struct {
	ScriptID string `json:"script_id,omitempty"`
	Name     string `json:"name,omitempty"`
	BaseURL  string `json:"base_url,omitempty"`
	// WSBaseURL overrides the scheme/host/port of every WebSocket endpoint.
	WSBaseURL       string            `json:"ws_base_url,omitempty"`
	Users           int               `json:"users"`
	SpawnRate       float64           `json:"spawn_rate"`
	DurationSeconds int               `json:"duration_seconds"`
	ThinkTime       *WaitMS           `json:"think_time_ms,omitempty"`
	HTTP            HTTPOptions       `json:"http"`
	Variables       map[string]string `json:"variables,omitempty"`
	Seed            int64             `json:"seed,omitempty"`
	Health          *HealthThresholds `json:"health,omitempty"`
	// Thresholds is the run-level gate list. Scenario-level thresholds are
	// merged in front of these by the control manager.
	Thresholds []Threshold `json:"thresholds,omitempty"`
	// Profile selects the load model. Nil means the legacy users/spawn_rate/
	// duration shorthand, which Normalize maps to an equivalent profile.
	Profile *LoadProfile `json:"profile,omitempty"`
	// WarmupSeconds excludes the beginning of a run from the steady-state view.
	WarmupSeconds int `json:"warmup_seconds,omitempty"`
	// BaseURLs distributes VUs across multiple weighted targets.
	BaseURLs []BaseURLTarget `json:"base_urls,omitempty"`
	// MaxIterations stops the run after this many completed iterations (0 = no cap).
	MaxIterations int `json:"max_iterations,omitempty"`
	// TargetMetrics samples a Prometheus-compatible endpoint during the run.
	TargetMetrics *TargetMetricsConfig `json:"target_metrics,omitempty"`
}

// SocketDemand is the per-VU socket footprint derived from a compiled scenario.
// It lets preflight size the ephemeral port budget before a run starts: one socket
// per VU is not the whole story when every VU also keeps reusable WebSockets open.
type SocketDemand struct {
	// PerVU is the number of sockets one VU holds at steady state.
	PerVU int
	// ReusedWebSockets is how many reuse:true WebSocket endpoints one VU keeps.
	ReusedWebSockets int
	// WebSocketEndpoints is how many distinct WebSocket endpoints the scenario has.
	WebSocketEndpoints int
}

// TargetMetricQuery is one PromQL query collected during the run.
type TargetMetricQuery struct {
	Name  string `json:"name"`
	Query string `json:"query"`
}

// TargetMetricsConfig configures target-side Prometheus sampling.
type TargetMetricsConfig struct {
	URL             string              `json:"url"`
	IntervalSeconds int                 `json:"interval_seconds,omitempty"`
	TimeoutMS       int                 `json:"timeout_ms,omitempty"`
	Headers         map[string]string   `json:"headers,omitempty"`
	Queries         []TargetMetricQuery `json:"queries"`
}

// TargetSample is one scrape of all configured target metrics.
type TargetSample struct {
	Timestamp time.Time          `json:"timestamp"`
	Values    map[string]float64 `json:"values"`
}

// TargetSeriesStat summarizes one target metric across the run.
type TargetSeriesStat struct {
	Name    string  `json:"name"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Mean    float64 `json:"mean"`
	Last    float64 `json:"last"`
	Samples int     `json:"samples"`
}

// TargetMetricsReport is the persisted target-side view of a run.
type TargetMetricsReport struct {
	URL             string             `json:"url"`
	IntervalSeconds int                `json:"interval_seconds"`
	Samples         []TargetSample     `json:"samples,omitempty"`
	Summary         []TargetSeriesStat `json:"summary,omitempty"`
	Errors          int                `json:"errors,omitempty"`
	LastError       string             `json:"last_error,omitempty"`
}

// UsersSnapshot is the VU population state.
type UsersSnapshot struct {
	Target  int `json:"target"`
	Spawned int `json:"spawned"`
	Active  int `json:"active"`
	Stopped int `json:"stopped"`
}

// Quantiles is a latency distribution summary in milliseconds.
type Quantiles struct {
	P50MS  float64 `json:"p50_ms"`
	P90MS  float64 `json:"p90_ms"`
	P95MS  float64 `json:"p95_ms"`
	P99MS  float64 `json:"p99_ms"`
	P999MS float64 `json:"p999_ms,omitempty"`
	MaxMS  float64 `json:"max_ms"`
	AvgMS  float64 `json:"avg_ms"`
	Count  int64   `json:"count"`
}

// Rate is a throughput summary used for both QPS and TPS.
type Rate struct {
	Current         float64 `json:"current"`
	Avg             float64 `json:"avg"`
	SuccessCurrent  float64 `json:"success_current"`
	SuccessAvg      float64 `json:"success_avg"`
	Total           int64   `json:"total"`
	Success         int64   `json:"success"`
	TargetErrors    int64   `json:"target_errors"`
	GeneratorErrors int64   `json:"generator_errors"`
	FailureRate     float64 `json:"failure_rate"`
}

// RequestStats is per request-name statistics.
type RequestStats struct {
	Name            string  `json:"name"`
	Total           int64   `json:"total"`
	Success         int64   `json:"success"`
	TargetErrors    int64   `json:"target_errors"`
	GeneratorErrors int64   `json:"generator_errors"`
	QPS             float64 `json:"qps"`
	QPSSuccess      float64 `json:"qps_success"`
	BytesIn         int64   `json:"bytes_in"`
	BytesOut        int64   `json:"bytes_out"`
	Quantiles
}

// TransactionStats is per transaction-name statistics.
type TransactionStats struct {
	Name            string  `json:"name"`
	Total           int64   `json:"total"`
	Success         int64   `json:"success"`
	TargetErrors    int64   `json:"target_errors"`
	GeneratorErrors int64   `json:"generator_errors"`
	TPS             float64 `json:"tps"`
	TPSSuccess      float64 `json:"tps_success"`
	Quantiles
}

// IterationLag summarizes the schedule-to-start delay of arrival-rate
// iterations. A growing lag is the coordinated-omission signal: the generator
// could not start iterations on time.
type IterationLag struct {
	P99MS float64 `json:"p99_ms"`
	MaxMS float64 `json:"max_ms"`
	Count int64   `json:"count"`
}

// LatencySnapshot groups request and transaction latency.
type LatencySnapshot struct {
	Request     Quantiles        `json:"request"`
	Transaction Quantiles        `json:"transaction"`
	Breakdown   *TimingBreakdown `json:"breakdown,omitempty"`
}

// HealthState is the generator health classification.
type HealthState string

const (
	HealthOK       HealthState = "ok"
	HealthWarn     HealthState = "warn"
	HealthCritical HealthState = "critical"
)

// HealthEvent records a generator health state transition or warning.
type HealthEvent struct {
	At      time.Time          `json:"at"`
	State   HealthState        `json:"state"`
	Reason  string             `json:"reason"`
	Metrics map[string]float64 `json:"metrics,omitempty"`
}

// GeneratorSnapshot is the load-generator health state shown in the UI.
type GeneratorSnapshot struct {
	State      HealthState     `json:"state"`
	CPU        float64         `json:"cpu"`
	GCCPU      float64         `json:"gc_cpu"`
	SchedP99MS float64         `json:"sched_p99_ms"`
	Goroutines int64           `json:"goroutines"`
	HeapMB     float64         `json:"heap_mb"`
	RSSMB      float64         `json:"rss_mb"`
	System     *SystemSnapshot `json:"system,omitempty"`
	Events     []HealthEvent   `json:"events,omitempty"`

	// Diagnostics added in v1.2. CPU is a fraction of the whole machine; the
	// fields below explain what that CPU was spent on.
	//
	// CPUCores is the absolute process CPU rate in cores (not clamped), so a
	// 16-core saturated generator reports 16 rather than 0.99.
	CPUCores float64 `json:"cpu_cores,omitempty"`
	// GoroutinesCreated is the goroutine creation rate per second: a proxy for
	// connection churn, since every new connection costs two goroutines.
	GoroutinesCreated float64 `json:"goroutines_created,omitempty"`
	// Runnable is the current runnable goroutine count (scheduler backlog).
	Runnable int64 `json:"runnable,omitempty"`
	// MutexWaitMS is how many milliseconds per wall second goroutines spent
	// blocked on mutexes. Above 1000 means more than one core was lost to lock
	// contention.
	MutexWaitMS float64 `json:"mutex_wait_ms,omitempty"`
}

// SeriesPoint is one second of aggregated time-series data.
type SeriesPoint struct {
	T                int          `json:"t"`
	QPS              float64      `json:"qps"`
	QPSuccess        float64      `json:"qps_success"`
	TPS              float64      `json:"tps"`
	TPSSuccess       float64      `json:"tps_success"`
	TargetErrors     int64        `json:"target_errors"`
	GeneratorErrors  int64        `json:"generator_errors"`
	P95RequestMS     float64      `json:"p95_request_ms"`
	P95TransactionMS float64      `json:"p95_transaction_ms"`
	Users            int          `json:"users"`
	CPU              float64      `json:"cpu"`
	GCCPU            float64      `json:"gc_cpu"`
	SchedP99MS       float64      `json:"sched_p99_ms"`
	System           *SystemPoint `json:"system,omitempty"`

	// Generator diagnostics (v1.2, additive).
	CPUCores          float64 `json:"cpu_cores,omitempty"`
	GoroutinesCreated float64 `json:"goroutines_created,omitempty"`
	MutexWaitMS       float64 `json:"mutex_wait_ms,omitempty"`
	LocalSocketErrors int64   `json:"local_socket_errors,omitempty"`
	ShedIterations    int64   `json:"shed_iterations,omitempty"`

	// Partial marks the final bucket of a run: it covers less than one full
	// second, so current-rate windows must not give it a full second's weight.
	Partial bool `json:"partial,omitempty"`
}

// ErrorStat aggregates one class of error.
type ErrorStat struct {
	Class     string    `json:"class"`
	Side      string    `json:"side"`
	Message   string    `json:"message"`
	Count     int64     `json:"count"`
	Sample    string    `json:"sample,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// PreflightWarning is a startup advisory that does not block the run.
type PreflightWarning struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Quality describes how trustworthy the run result is.
type Quality struct {
	GeneratorLimited bool        `json:"generator_limited"`
	HealthState      HealthState `json:"health_state"`
	Notes            []string    `json:"notes"`
	// GeneratorReasons lists machine readable causes behind generator_limited.
	// It answers "the generator was the bottleneck, but why?" without making
	// the reader parse Chinese notes.
	GeneratorReasons []string `json:"generator_reasons,omitempty"`
}

// Snapshot is the live/final view of a run.
type Snapshot struct {
	RunID          string        `json:"run_id"`
	Name           string        `json:"name,omitempty"`
	Status         RunStatus     `json:"status"`
	StartedAt      time.Time     `json:"started_at"`
	FinishedAt     *time.Time    `json:"finished_at,omitempty"`
	ElapsedSeconds float64       `json:"elapsed_seconds"`
	Config         RunConfig     `json:"config"`
	Script         ScriptInfo    `json:"script"`
	Users          UsersSnapshot `json:"users"`
	// ScheduledIterations and DroppedIterations describe the arrival-rate
	// schedule: every planned iteration is scheduled; a dropped one could not
	// start because the pre-allocated VU pool was exhausted.
	ScheduledIterations int64              `json:"scheduled_iterations,omitempty"`
	DroppedIterations   int64              `json:"dropped_iterations,omitempty"`
	IterationLag        *IterationLag      `json:"iteration_lag,omitempty"`
	QPS                 Rate               `json:"qps"`
	TPS                 Rate               `json:"tps"`
	Latency             LatencySnapshot    `json:"latency"`
	Requests            []RequestStats     `json:"requests"`
	Transactions        []TransactionStats `json:"transactions"`
	Errors              []ErrorStat        `json:"errors"`
	StatusCodes         []StatusCodeStat   `json:"status_codes,omitempty"`
	Groups              []GroupStats       `json:"groups,omitempty"`
	CustomMetrics       []CustomMetricStat `json:"custom_metrics,omitempty"`
	Generator           GeneratorSnapshot  `json:"generator"`
	Quality             Quality            `json:"quality"`
	// Target is the optional target-side Prometheus view attached during the run.
	Target    *TargetMetricsReport `json:"target_metrics,omitempty"`
	Preflight []PreflightWarning   `json:"preflight,omitempty"`
	Series    []SeriesPoint        `json:"series,omitempty"`
	// Thresholds holds the evaluated gate assertions. Empty means no gate was
	// configured; a run without thresholds is never considered failed.
	Thresholds []ThresholdResult `json:"thresholds,omitempty"`
	// ThresholdAborted is true when a failing abort_on_fail threshold stopped
	// the run before its planned duration.
	ThresholdAborted bool `json:"threshold_aborted,omitempty"`
	// Validity is computed when the run finishes; nil means "not evaluated"
	// (for example a live snapshot).
	Validity *Validity `json:"validity,omitempty"`
	// Steady is the post-warm-up aggregate; nil when warmup_seconds is zero or
	// the run produced no series points in the window.
	Steady *SteadySummary `json:"steady,omitempty"`
	// Capacity is the largest sustained throughput that met the configured SLO.
	Capacity *CapacityEstimate `json:"capacity,omitempty"`
}

// RunSummary is a compact run record for history lists.
type RunSummary struct {
	RunID            string      `json:"run_id"`
	Name             string      `json:"name,omitempty"`
	Status           RunStatus   `json:"status"`
	StartedAt        time.Time   `json:"started_at"`
	FinishedAt       *time.Time  `json:"finished_at,omitempty"`
	DurationSeconds  float64     `json:"duration_seconds"`
	Users            int         `json:"users"`
	QPS              float64     `json:"qps"`
	TPS              float64     `json:"tps"`
	FailureRate      float64     `json:"failure_rate"`
	GeneratorLimited bool        `json:"generator_limited"`
	HealthState      HealthState `json:"health_state"`
	ScriptName       string      `json:"script_name"`
	ScriptType       ScriptType  `json:"script_type"`
}

// RunListFilter narrows a run history listing. The zero value selects every
// run. Status matches the run status exactly (case-insensitive); Query is a
// case-insensitive substring matched against the run id, name and script name.
type RunListFilter struct {
	Status string
	Query  string
}

// Empty reports whether the filter selects every run.
func (f RunListFilter) Empty() bool {
	return f.Status == "" && strings.TrimSpace(f.Query) == ""
}

// Environment captures the generator host for reproducibility.
type Environment struct {
	Hostname         string            `json:"hostname"`
	OS               string            `json:"os"`
	Arch             string            `json:"arch"`
	CPUs             int               `json:"cpus"`
	GoVersion        string            `json:"go_version"`
	CrestloadVersion string            `json:"crestload_version"`
	StartedAt        time.Time         `json:"started_at"`
	Limits           map[string]string `json:"limits,omitempty"`
	CPUModel         string            `json:"cpu_model,omitempty"`
	MemoryTotalMB    float64           `json:"memory_total_mb,omitempty"`
	KernelVersion    string            `json:"kernel_version,omitempty"`
	UptimeSeconds    uint64            `json:"uptime_seconds,omitempty"`
}

// ReportSchemaVersion is the current persisted report schema. Readers must
// accept older versions: every field added since v1 is optional.
const ReportSchemaVersion = 2

// Report is the persisted, self-contained result document.
type Report struct {
	SchemaVersion int         `json:"schema_version"`
	Environment   Environment `json:"environment"`
	ScriptContent string      `json:"script_content,omitempty"`
	// Artifacts lists add_summary output files stored beside the report.
	Artifacts []string `json:"artifacts,omitempty"`
	Snapshot
}

// ValidationError is one structured scenario validation problem.
type ValidationError struct {
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Message string `json:"message"`
}

// ValidationSummary gives a quick structural overview of a scenario.
type ValidationSummary struct {
	Flows        int `json:"flows"`
	Tasks        int `json:"tasks"`
	Requests     int `json:"requests"`
	Transactions int `json:"transactions"`
	Connections  int `json:"connections,omitempty"`
	Endpoints    int `json:"endpoints,omitempty"`
	Thresholds   int `json:"thresholds,omitempty"`
	Datasets     int `json:"datasets,omitempty"`
}

// ValidationResult is returned by POST /api/v1/scripts/validate.
type ValidationResult struct {
	Valid    bool              `json:"valid"`
	Type     ScriptType        `json:"type"`
	Errors   []ValidationError `json:"errors"`
	Warnings []string          `json:"warnings"`
	Summary  ValidationSummary `json:"summary"`
}
