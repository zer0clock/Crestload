package model

import (
	"fmt"
	"math"
	"strings"
)

// Threshold is one pass/fail assertion evaluated against the final run
// snapshot. It is the CI gate primitive: a failed threshold makes the run's
// report fail and the CLI exit non-zero.
//
// Scope selects the metric namespace:
//   - "" (global): qps, qps_success, tps, tps_success, failure_rate,
//     dropped_iterations, latency_request_p50/p95/p99,
//     latency_transaction_p50/p95/p99
//   - request: a request metric name plus p50/p90/p95/p99/p999/avg/max/count/rate
//   - transaction: a transaction metric name plus the same stats
//   - group / custom: reserved for later milestones (evaluation reports
//     "metric not available" until then)
type Threshold struct {
	Scope string  `json:"scope,omitempty"`
	Name  string  `json:"name,omitempty"`
	Stat  string  `json:"stat"`
	Op    string  `json:"op"`
	Value float64 `json:"value"`

	AbortOnFail           bool `json:"abort_on_fail,omitempty"`
	DelayAbortEvalSeconds int  `json:"delay_abort_eval_seconds,omitempty"`
}

// ThresholdResult is one evaluated threshold, serialized into the report so a
// CI job can see exactly which assertion failed and with what value.
type ThresholdResult struct {
	Threshold
	Actual      float64 `json:"actual"`
	Passed      bool    `json:"passed"`
	Aborted     bool    `json:"aborted,omitempty"`
	Reason      string  `json:"reason,omitempty"`
	EvaluatedAt string  `json:"evaluated_at,omitempty"`
}

// ThresholdOps are the supported comparison operators.
var ThresholdOps = map[string]bool{"lt": true, "lte": true, "gt": true, "gte": true}

// GlobalThresholdStats are the stats allowed when Scope is empty.
var GlobalThresholdStats = map[string]bool{
	"qps": true, "qps_success": true, "tps": true, "tps_success": true,
	"failure_rate": true, "dropped_iterations": true,
	"latency_request_p50": true, "latency_request_p95": true, "latency_request_p99": true,
	"latency_transaction_p50": true, "latency_transaction_p95": true, "latency_transaction_p99": true,
}

// ScopedThresholdStats are the stats allowed for request/transaction/group metrics.
var ScopedThresholdStats = map[string]bool{
	"p50": true, "p90": true, "p95": true, "p99": true, "p999": true,
	"avg": true, "max": true, "count": true, "rate": true,
}

// ThresholdScopes are the supported non-global scopes.
var ThresholdScopes = map[string]bool{
	"request": true, "transaction": true, "group": true, "custom": true,
}

// MaxThresholds bounds the number of assertions per run.
const MaxThresholds = 50

// Validate checks one threshold definition.
func (t Threshold) Validate() error {
	scope := strings.ToLower(strings.TrimSpace(t.Scope))
	if scope != "" && !ThresholdScopes[scope] {
		return fmt.Errorf("unsupported scope %q", t.Scope)
	}
	stat := strings.ToLower(strings.TrimSpace(t.Stat))
	if scope == "" {
		if t.Name != "" {
			return fmt.Errorf("name is only allowed for request/transaction/group scopes")
		}
		if !GlobalThresholdStats[stat] {
			return fmt.Errorf("unsupported stat %q", t.Stat)
		}
	} else {
		if strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("name is required for scope %q", scope)
		}
		if len(t.Name) > 200 {
			return fmt.Errorf("name is too long (max 200)")
		}
		if !ScopedThresholdStats[stat] {
			return fmt.Errorf("unsupported stat %q", t.Stat)
		}
	}
	if !ThresholdOps[strings.ToLower(strings.TrimSpace(t.Op))] {
		return fmt.Errorf("unsupported op %q", t.Op)
	}
	if math.IsNaN(t.Value) || math.IsInf(t.Value, 0) {
		return fmt.Errorf("value must be finite")
	}
	if t.DelayAbortEvalSeconds < 0 || t.DelayAbortEvalSeconds > 3600 {
		return fmt.Errorf("delay_abort_eval_seconds must be between 0 and 3600")
	}
	return nil
}

// Normalize lowercases scope/stat/op in place.
func (t *Threshold) Normalize() {
	t.Scope = strings.ToLower(strings.TrimSpace(t.Scope))
	t.Stat = strings.ToLower(strings.TrimSpace(t.Stat))
	t.Op = strings.ToLower(strings.TrimSpace(t.Op))
}

// Metric returns the human readable metric identifier used in reports.
func (t Threshold) Metric() string {
	if t.Scope == "" {
		return t.Stat
	}
	return t.Scope + ":" + t.Name + "." + t.Stat
}

// Failed reports whether the threshold result represents a failure.
func (r ThresholdResult) Failed() bool { return !r.Passed }
