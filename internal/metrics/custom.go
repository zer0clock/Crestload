package metrics

import (
	"math"
	"sort"
	"sync"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"crestload/internal/model"
)

// maxCustomMetrics bounds script-defined metric cardinality.
const maxCustomMetrics = 100

// Custom metric kinds.
const (
	CustomCounter = "counter"
	CustomGauge   = "gauge"
	CustomTrend   = "trend"
)

type customMetric struct {
	kind  string
	count int64
	sum   float64
	last  float64
	min   float64
	max   float64

	trendMu sync.Mutex
	trend   *hdrhistogram.Histogram
}

// RecordCustom records one user-defined metric sample. Unknown kinds and
// non-finite values are ignored.
func (c *Collector) RecordCustom(name, kind string, value float64) {
	if name == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	switch kind {
	case CustomCounter, CustomGauge, CustomTrend:
	default:
		return
	}
	c.customMu.Lock()
	metric, ok := c.custom[name]
	if !ok {
		if len(c.custom) >= maxCustomMetrics-1 {
			name = "other"
		}
		metric = c.custom[name]
		if metric == nil {
			metric = &customMetric{kind: kind, min: value, max: value}
			c.custom[name] = metric
		}
	}
	metric.count++
	metric.last = value
	metric.sum += value
	if value < metric.min {
		metric.min = value
	}
	if value > metric.max {
		metric.max = value
	}
	c.customMu.Unlock()
	if metric.kind == CustomTrend {
		metric.trendMu.Lock()
		if metric.trend == nil {
			metric.trend = newLatencyHistogram()
		}
		scaled := int64(math.Round(value * 1000))
		if scaled < 1 {
			scaled = 1
		}
		if scaled > latencyHighestValueUS {
			scaled = latencyHighestValueUS
		}
		_ = metric.trend.RecordValue(scaled)
		metric.trendMu.Unlock()
	}
}

// customStats returns the sorted custom metric view.
func (c *Collector) customStats() []model.CustomMetricStat {
	c.customMu.Lock()
	names := make([]string, 0, len(c.custom))
	metrics := make(map[string]*customMetric, len(c.custom))
	for name, metric := range c.custom {
		names = append(names, name)
		metrics[name] = metric
	}
	c.customMu.Unlock()
	sort.Strings(names)
	out := make([]model.CustomMetricStat, 0, len(names))
	for _, name := range names {
		metric := metrics[name]
		stat := model.CustomMetricStat{
			Name: name, Kind: metric.kind, Count: metric.count,
			Sum: metric.sum, Last: metric.last, Min: metric.min, Max: metric.max,
		}
		if metric.kind == CustomTrend {
			metric.trendMu.Lock()
			stat.P50 = usToMS(quantileUS(metric.trend, 0.50)) / 1000
			stat.P95 = usToMS(quantileUS(metric.trend, 0.95)) / 1000
			metric.trendMu.Unlock()
		}
		out = append(out, stat)
	}
	return out
}
