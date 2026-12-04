package report

import (
	"fmt"
	"math"
	"strings"

	"crestload/internal/model"
)

// CompareOptions tunes regression detection between two reports.
type CompareOptions struct {
	// MaxRegressPct is the tolerated degradation in percent (default 10).
	MaxRegressPct float64
	// FailOnRegression makes Callers treat any regression as a failure.
	FailOnRegression bool
}

// MetricDelta is one metric compared between a baseline and a new run.
type MetricDelta struct {
	Base     float64 `json:"base"`
	Next     float64 `json:"next"`
	Delta    float64 `json:"delta"`
	DeltaPct float64 `json:"delta_pct"`
	Regress  bool    `json:"regressed"`
}

// CompareResult is the machine-readable comparison of two runs.
type CompareResult struct {
	BaseRunID    string      `json:"base_run_id"`
	NextRunID    string      `json:"next_run_id"`
	SameScript   bool        `json:"same_script"`
	Warnings     []string    `json:"warnings,omitempty"`
	QPS          MetricDelta `json:"qps"`
	TPS          MetricDelta `json:"tps"`
	P95RequestMS MetricDelta `json:"p95_request_ms"`
	P99RequestMS MetricDelta `json:"p99_request_ms"`
	FailureRate  MetricDelta `json:"failure_rate"`
	DroppedDelta MetricDelta `json:"dropped_iterations"`
	Regressions  []string    `json:"regressions,omitempty"`
	Failed       bool        `json:"failed"`
}

// Compare diffs a new report against a baseline.
func Compare(base, next model.Report, opts CompareOptions) CompareResult {
	if opts.MaxRegressPct <= 0 {
		opts.MaxRegressPct = 10
	}
	result := CompareResult{
		BaseRunID:    base.RunID,
		NextRunID:    next.RunID,
		SameScript:   base.Script.Hash != "" && base.Script.Hash == next.Script.Hash,
		QPS:          delta(base.QPS.Avg, next.QPS.Avg, false, opts.MaxRegressPct),
		TPS:          delta(base.TPS.Avg, next.TPS.Avg, false, opts.MaxRegressPct),
		P95RequestMS: delta(base.Latency.Request.P95MS, next.Latency.Request.P95MS, true, opts.MaxRegressPct),
		P99RequestMS: delta(base.Latency.Request.P99MS, next.Latency.Request.P99MS, true, opts.MaxRegressPct),
		FailureRate:  delta(base.QPS.FailureRate, next.QPS.FailureRate, true, opts.MaxRegressPct),
		DroppedDelta: delta(float64(base.DroppedIterations), float64(next.DroppedIterations), true, opts.MaxRegressPct),
	}
	if base.Script.Hash != "" && next.Script.Hash != "" && !result.SameScript {
		result.Warnings = append(result.Warnings, "script hash differs: results are not directly comparable")
	}
	if base.Config.Users != next.Config.Users && base.Config.Profile == nil && next.Config.Profile == nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("user count differs: %d -> %d", base.Config.Users, next.Config.Users))
	}
	named := []struct {
		name  string
		delta MetricDelta
	}{
		{"qps", result.QPS},
		{"tps", result.TPS},
		{"p95_request_ms", result.P95RequestMS},
		{"p99_request_ms", result.P99RequestMS},
		{"failure_rate", result.FailureRate},
		{"dropped_iterations", result.DroppedDelta},
	}
	for _, item := range named {
		if item.delta.Regress {
			result.Regressions = append(result.Regressions, item.name)
		}
	}
	result.Failed = opts.FailOnRegression && len(result.Regressions) > 0
	return result
}

func delta(base, next float64, higherIsWorse bool, pct float64) MetricDelta {
	d := MetricDelta{Base: base, Next: next, Delta: next - base}
	if base != 0 {
		d.DeltaPct = (next - base) / math.Abs(base) * 100
	}
	threshold := math.Abs(base) * pct / 100
	if base == 0 {
		threshold = 0.001
	}
	if higherIsWorse {
		d.Regress = next > base+threshold
	} else {
		d.Regress = next < base-threshold
	}
	return d
}

// Text renders a human readable comparison table.
func (r CompareResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "baseline: %s\nnew:      %s\n", r.BaseRunID, r.NextRunID)
	if !r.SameScript {
		fmt.Fprintln(&b, "warning:  script hash differs, numbers are not directly comparable")
	}
	for _, warning := range r.Warnings {
		fmt.Fprintf(&b, "warning:  %s\n", warning)
	}
	b.WriteString("\nmetric                baseline        new      delta      %\n")
	rows := []struct {
		name  string
		value MetricDelta
	}{
		{"qps", r.QPS},
		{"tps", r.TPS},
		{"p95 request (ms)", r.P95RequestMS},
		{"p99 request (ms)", r.P99RequestMS},
		{"failure rate", r.FailureRate},
		{"dropped iterations", r.DroppedDelta},
	}
	for _, row := range rows {
		mark := " "
		if row.value.Regress {
			mark = "!"
		}
		fmt.Fprintf(&b, "%s %-20s %10.3f %10.3f %10.3f %8.2f%%\n",
			mark, row.name, row.value.Base, row.value.Next, row.value.Delta, row.value.DeltaPct)
	}
	if len(r.Regressions) > 0 {
		fmt.Fprintf(&b, "\nregressions: %s\n", strings.Join(r.Regressions, ", "))
	} else {
		b.WriteString("\nno regressions detected\n")
	}
	return b.String()
}
