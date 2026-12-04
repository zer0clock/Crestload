// Package threshold parses and evaluates run gate assertions (thresholds).
//
// Evaluation runs off the request hot path: the control manager calls it once
// per second (only for abort_on_fail entries) and once when the run finishes.
// It therefore may allocate and format freely.
package threshold

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"crestload/internal/model"
)

// ParseCLI parses a global threshold shorthand such as "qps>=1000" or
// "failure_rate<=0.01". Scoped thresholds (request/transaction) are only
// available through scenario YAML or the JSON run config.
func ParseCLI(spec string) (model.Threshold, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return model.Threshold{}, fmt.Errorf("empty threshold")
	}
	operators := []struct{ token, op string }{
		{"<=", "lte"},
		{">=", "gte"},
		{"<", "lt"},
		{">", "gt"},
	}
	for _, candidate := range operators {
		index := strings.Index(s, candidate.token)
		if index <= 0 {
			continue
		}
		stat := strings.TrimSpace(s[:index])
		raw := strings.TrimSpace(s[index+len(candidate.token):])
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return model.Threshold{}, fmt.Errorf("threshold %q: value %q is not a number", spec, raw)
		}
		t := model.Threshold{Stat: stat, Op: candidate.op, Value: value}
		t.Normalize()
		if err := t.Validate(); err != nil {
			return model.Threshold{}, fmt.Errorf("threshold %q: %v", spec, err)
		}
		return t, nil
	}
	return model.Threshold{}, fmt.Errorf("threshold %q must look like metric>=value", spec)
}

// Evaluate evaluates every threshold against snap. Results keep the input order
// and are safe to serialize into the report.
func Evaluate(snap model.Snapshot, list []model.Threshold, now time.Time) []model.ThresholdResult {
	if len(list) == 0 {
		return nil
	}
	stamp := now.UTC().Format(time.RFC3339)
	out := make([]model.ThresholdResult, 0, len(list))
	for _, t := range list {
		result := model.ThresholdResult{Threshold: t, EvaluatedAt: stamp}
		actual, ok := Lookup(snap, t)
		result.Actual = actual
		if !ok {
			result.Passed = false
			result.Reason = "no data for metric " + t.Metric()
			out = append(out, result)
			continue
		}
		result.Passed = compare(actual, t.Op, t.Value)
		if !result.Passed {
			result.Reason = fmt.Sprintf("%s %.4f %s %.4f", t.Metric(), actual, opText(t.Op), t.Value)
		}
		out = append(out, result)
	}
	return out
}

// AbortCandidates returns the failing abort_on_fail thresholds whose abort
// delay has elapsed. The control manager stops the engine when the list is
// non-empty.
func AbortCandidates(snap model.Snapshot, list []model.Threshold, now time.Time, elapsed time.Duration) []model.ThresholdResult {
	if len(list) == 0 {
		return nil
	}
	var out []model.ThresholdResult
	for _, result := range Evaluate(snap, list, now) {
		if result.Passed || !result.Threshold.AbortOnFail {
			continue
		}
		delay := time.Duration(result.Threshold.DelayAbortEvalSeconds) * time.Second
		if elapsed < delay {
			continue
		}
		out = append(out, result)
	}
	return out
}

// Lookup resolves the metric value a threshold refers to.
func Lookup(snap model.Snapshot, t model.Threshold) (float64, bool) {
	stat := strings.ToLower(strings.TrimSpace(t.Stat))
	if t.Scope == "" {
		return globalValue(snap, stat)
	}
	var rate float64
	var quantiles model.Quantiles
	switch t.Scope {
	case "request":
		item, ok := findRequest(snap, t.Name)
		if !ok {
			return 0, false
		}
		rate, quantiles = item.QPS, item.Quantiles
	case "transaction":
		item, ok := findTransaction(snap, t.Name)
		if !ok {
			return 0, false
		}
		rate, quantiles = item.TPS, item.Quantiles
	default:
		return 0, false
	}
	return scopedValue(rate, quantiles, stat)
}

func findRequest(snap model.Snapshot, name string) (*model.RequestStats, bool) {
	for i := range snap.Requests {
		if snap.Requests[i].Name == name {
			return &snap.Requests[i], true
		}
	}
	return nil, false
}

func findTransaction(snap model.Snapshot, name string) (*model.TransactionStats, bool) {
	for i := range snap.Transactions {
		if snap.Transactions[i].Name == name {
			return &snap.Transactions[i], true
		}
	}
	return nil, false
}

func scopedValue(rate float64, q model.Quantiles, stat string) (float64, bool) {
	switch stat {
	case "p50":
		return q.P50MS, true
	case "p90":
		return q.P90MS, true
	case "p95":
		return q.P95MS, true
	case "p99":
		return q.P99MS, true
	case "p999":
		return q.P999MS, true
	case "avg":
		return q.AvgMS, true
	case "max":
		return q.MaxMS, true
	case "count":
		return float64(q.Count), true
	case "rate":
		return rate, true
	}
	return 0, false
}

func globalValue(snap model.Snapshot, stat string) (float64, bool) {
	switch stat {
	case "qps":
		return snap.QPS.Avg, true
	case "qps_success":
		return snap.QPS.SuccessAvg, true
	case "tps":
		return snap.TPS.Avg, true
	case "tps_success":
		return snap.TPS.SuccessAvg, true
	case "failure_rate":
		return snap.QPS.FailureRate, true
	case "dropped_iterations":
		return float64(snap.DroppedIterations), true
	case "latency_request_p50":
		return snap.Latency.Request.P50MS, true
	case "latency_request_p95":
		return snap.Latency.Request.P95MS, true
	case "latency_request_p99":
		return snap.Latency.Request.P99MS, true
	case "latency_transaction_p50":
		return snap.Latency.Transaction.P50MS, true
	case "latency_transaction_p95":
		return snap.Latency.Transaction.P95MS, true
	case "latency_transaction_p99":
		return snap.Latency.Transaction.P99MS, true
	}
	return 0, false
}

func compare(actual float64, op string, want float64) bool {
	switch op {
	case "lt":
		return actual < want
	case "lte":
		return actual <= want
	case "gt":
		return actual > want
	case "gte":
		return actual >= want
	}
	return false
}

func opText(op string) string {
	switch op {
	case "lt":
		return "<"
	case "lte":
		return "<="
	case "gt":
		return ">"
	case "gte":
		return ">="
	}
	return op
}
