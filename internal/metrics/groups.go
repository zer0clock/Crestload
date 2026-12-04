package metrics

import (
	"sort"
	"sync"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"crestload/internal/model"
)

// maxGroups bounds the metric group cardinality (labels come from trusted
// scenario config, but bounded maps keep memory predictable).
const maxGroups = 100

// groupMetric accumulates one group's request/transaction counters.
type groupMetric struct {
	requests     int64
	success      int64
	targetErrors int64
	genErrors    int64
	transactions int64
	txSuccess    int64
	txTarget     int64
	txGen        int64

	latencyMu sync.Mutex
	latency   *hdrhistogram.Histogram
	latencyUS int64
}

// RecordRequestGroup records one request attributed to a metric group.
func (c *Collector) RecordRequestGroup(group, _ string, outcome model.Outcome, elapsed time.Duration) {
	if group == "" {
		return
	}
	c.groupsMu.Lock()
	metric := c.groupMetricLocked(group)
	metric.requests++
	switch outcome {
	case model.OutcomeSuccess:
		metric.success++
	case model.OutcomeTargetError:
		metric.targetErrors++
	default:
		metric.genErrors++
	}
	c.groupsMu.Unlock()
	metric.latencyMu.Lock()
	if metric.latency == nil {
		metric.latency = newLatencyHistogram()
	}
	us := elapsed.Microseconds()
	if us < latencyLowestValueUS {
		us = latencyLowestValueUS
	}
	if us > latencyHighestValueUS {
		us = latencyHighestValueUS
	}
	_ = metric.latency.RecordValue(us)
	metric.latencyMu.Unlock()
}

// RecordTransactionGroup records one transaction attributed to a metric group.
func (c *Collector) RecordTransactionGroup(group, _ string, outcome model.Outcome, _ time.Duration) {
	if group == "" {
		return
	}
	c.groupsMu.Lock()
	defer c.groupsMu.Unlock()
	metric := c.groupMetricLocked(group)
	metric.transactions++
	switch outcome {
	case model.OutcomeSuccess:
		metric.txSuccess++
	case model.OutcomeTargetError:
		metric.txTarget++
	default:
		metric.txGen++
	}
}

// groupMetricLocked returns the group metric, folding overflow into "other".
func (c *Collector) groupMetricLocked(group string) *groupMetric {
	if metric, ok := c.groups[group]; ok {
		return metric
	}
	if len(c.groups) >= maxGroups-1 {
		group = "other"
		if metric, ok := c.groups[group]; ok {
			return metric
		}
	}
	metric := &groupMetric{}
	c.groups[group] = metric
	return metric
}

// groupStats returns the sorted per-group view.
func (c *Collector) groupStats(elapsedSeconds float64) []model.GroupStats {
	c.groupsMu.Lock()
	names := make([]string, 0, len(c.groups))
	metrics := make(map[string]*groupMetric, len(c.groups))
	for name, metric := range c.groups {
		names = append(names, name)
		metrics[name] = metric
	}
	c.groupsMu.Unlock()
	sort.Strings(names)
	out := make([]model.GroupStats, 0, len(names))
	for _, name := range names {
		metric := metrics[name]
		stats := model.GroupStats{Name: name, Requests: metric.requests, Transactions: metric.transactions}
		if elapsedSeconds > 0 {
			total := metric.success + metric.targetErrors + metric.genErrors
			stats.QPS = float64(metric.success+metric.targetErrors) / elapsedSeconds
			stats.TPS = float64(metric.txSuccess+metric.txTarget) / elapsedSeconds
			if total > 0 {
				stats.FailureRate = float64(metric.targetErrors+metric.genErrors) / float64(total)
			}
		}
		metric.latencyMu.Lock()
		stats.P95MS = usToMS(quantileUS(metric.latency, 0.95))
		metric.latencyMu.Unlock()
		out = append(out, stats)
	}
	return out
}
