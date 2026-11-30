package model

// Validity answers "can this run's numbers be used for a capacity conclusion?".
// It replaces the single generator_limited boolean with an explicit reason list;
// generator_limited stays for old clients and reports.
type Validity struct {
	OK      bool     `json:"ok"`
	Reasons []string `json:"reasons,omitempty"`
}

// GroupStats aggregates one metric group (endpoint/transaction group).
type GroupStats struct {
	Name         string  `json:"name"`
	Requests     int64   `json:"requests"`
	QPS          float64 `json:"qps"`
	P95MS        float64 `json:"p95_ms"`
	FailureRate  float64 `json:"failure_rate"`
	Transactions int64   `json:"transactions"`
	TPS          float64 `json:"tps"`
}

// CustomMetricStat is one user-defined metric summary.
type CustomMetricStat struct {
	Name  string  `json:"name"`
	Kind  string  `json:"kind"`
	Count int64   `json:"count"`
	Sum   float64 `json:"sum,omitempty"`
	Last  float64 `json:"last,omitempty"`
	Min   float64 `json:"min,omitempty"`
	Max   float64 `json:"max,omitempty"`
	P50   float64 `json:"p50,omitempty"`
	P95   float64 `json:"p95,omitempty"`
}

// StatusCodeStat is one HTTP status code bucket.
type StatusCodeStat struct {
	Code  int   `json:"code"`
	Count int64 `json:"count"`
}

// TimingPhase summarizes one connection phase in milliseconds.
type TimingPhase struct {
	P95MS float64 `json:"p95_ms"`
	AvgMS float64 `json:"avg_ms"`
	Count int64   `json:"count"`
}

// TimingBreakdown splits client-observed request time into phases. Transfer is
// derived from the total latency minus time-to-first-byte.
type TimingBreakdown struct {
	DNS      TimingPhase `json:"dns"`
	Connect  TimingPhase `json:"connect"`
	TLS      TimingPhase `json:"tls"`
	TTFB     TimingPhase `json:"ttfb"`
	Transfer TimingPhase `json:"transfer"`
}

// CapacitySLO is the service-level objective used to derive a capacity point.
type CapacitySLO struct {
	P95MS          float64 `json:"p95_ms"`
	MaxFailureRate float64 `json:"max_failure_rate"`
	WindowSeconds  int     `json:"window_seconds"`
}

// CapacityEstimate is the largest sustained throughput that still met the SLO.
type CapacityEstimate struct {
	SLO              CapacitySLO `json:"slo"`
	QPS              float64     `json:"qps"`
	Users            int         `json:"users"`
	SustainedSeconds int         `json:"sustained_seconds"`
	AtOffsetSeconds  int         `json:"at_offset_seconds"`
	Reason           string      `json:"reason,omitempty"`
}

// SteadySummary aggregates the part of the run after warm-up. It is computed
// from the 1s series (percentiles are bucket averages), so it is a trend view,
// not a replacement for the full-run HDR summary.
type SteadySummary struct {
	FromSeconds     int     `json:"from_seconds"`
	Points          int     `json:"points"`
	QPS             float64 `json:"qps"`
	TPS             float64 `json:"tps"`
	P95RequestMS    float64 `json:"p95_request_ms"`
	TargetErrors    int64   `json:"target_errors"`
	GeneratorErrors int64   `json:"generator_errors"`
}
