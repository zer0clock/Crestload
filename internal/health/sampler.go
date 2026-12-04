package health

import (
	"math"
	"runtime/metrics"
	"sort"
	"time"

	"crestload/internal/platform"
)

// processCPU is a seam so tests can feed a deterministic process CPU counter.
var processCPU = platform.CPUSeconds

// Runtime metric names required by the internal contract. They are read in one
// batch per Sample call.
const (
	metricCPUTotal     = "/cpu/classes/total:cpu-seconds"
	metricCPUIdle      = "/cpu/classes/idle:cpu-seconds"
	metricCPUGC        = "/cpu/classes/gc/total:cpu-seconds"
	metricSchedLatency = "/sched/latencies:seconds"
	metricGoroutines   = "/sched/goroutines:goroutines"
	metricHeapTotal    = "/memory/classes/total:bytes"

	// The runtime only accumulates its CPU classes at GC boundaries, so they
	// cannot drive a 1Hz CPU reading. These three are updated continuously and
	// explain generator-side saturation when CPU is high.
	metricGoroutinesCreated  = "/sched/goroutines-created:goroutines"
	metricGoroutinesRunnable = "/sched/goroutines/runnable:goroutines"
	metricMutexWait          = "/sync/mutex/wait/total:seconds"
)

// runtimeMetricNames lists the metrics read by readRuntimeMetrics. metrics.Read
// requires descending name order; sortSamples enforces it.
var runtimeMetricNames = []string{
	metricCPUTotal,
	metricCPUIdle,
	metricCPUGC,
	metricSchedLatency,
	metricGoroutines,
	metricHeapTotal,
	metricGoroutinesCreated,
	metricGoroutinesRunnable,
	metricMutexWait,
}

// sampleReading is one raw runtime/metrics sample. CPU and GC values are
// cumulative seconds since process start; sched is a cumulative histogram.
type sampleReading struct {
	// cpuSeconds is the process CPU time read from the OS. cpuOK is false on
	// platforms without a process CPU source, in which case the CPU reading
	// falls back to the GC-batched /cpu/classes counters.
	cpuSeconds       float64
	cpuOK            bool
	cpuTotalSeconds  float64
	cpuIdleSeconds   float64
	gcCPUSeconds     float64
	goroutines       int64
	heapBytes        uint64
	runnable         int64
	created          int64
	mutexWaitSeconds float64
	sched            *metrics.Float64Histogram
}

// readRuntimeMetrics reads the required runtime/metrics values once.
//
// The histogram returned by metrics.Read is only valid until the next Read, so
// it is deep copied before being stored in a reading.
func readRuntimeMetrics(now time.Time) sampleReading {
	_ = now
	samples := make([]metrics.Sample, len(runtimeMetricNames))
	for i, name := range runtimeMetricNames {
		samples[i] = metrics.Sample{Name: name}
	}
	// runtime/metrics.Read requires samples sorted in descending name order.
	sort.Slice(samples, func(i, j int) bool { return samples[i].Name > samples[j].Name })
	metrics.Read(samples)

	var reading sampleReading
	for _, sample := range samples {
		switch sample.Name {
		case metricCPUTotal:
			if sample.Value.Kind() == metrics.KindFloat64 {
				reading.cpuTotalSeconds = sample.Value.Float64()
			}
		case metricCPUIdle:
			if sample.Value.Kind() == metrics.KindFloat64 {
				reading.cpuIdleSeconds = sample.Value.Float64()
			}
		case metricCPUGC:
			if sample.Value.Kind() == metrics.KindFloat64 {
				reading.gcCPUSeconds = sample.Value.Float64()
			}
		case metricSchedLatency:
			if sample.Value.Kind() == metrics.KindFloat64Histogram {
				reading.sched = cloneFloat64Histogram(sample.Value.Float64Histogram())
			}
		case metricGoroutines:
			if sample.Value.Kind() == metrics.KindUint64 {
				reading.goroutines = int64(sample.Value.Uint64())
			}
		case metricHeapTotal:
			if sample.Value.Kind() == metrics.KindUint64 {
				reading.heapBytes = sample.Value.Uint64()
			}
		case metricGoroutinesCreated:
			if sample.Value.Kind() == metrics.KindUint64 {
				reading.created = int64(sample.Value.Uint64())
			}
		case metricGoroutinesRunnable:
			if sample.Value.Kind() == metrics.KindUint64 {
				reading.runnable = int64(sample.Value.Uint64())
			}
		case metricMutexWait:
			if sample.Value.Kind() == metrics.KindFloat64 {
				reading.mutexWaitSeconds = sample.Value.Float64()
			}
		}
	}
	reading.cpuSeconds, reading.cpuOK = processCPU()
	return reading
}

// cloneFloat64Histogram deep copies a runtime/metrics histogram.
func cloneFloat64Histogram(histogram *metrics.Float64Histogram) *metrics.Float64Histogram {
	if histogram == nil {
		return nil
	}
	counts := make([]uint64, len(histogram.Counts))
	copy(counts, histogram.Counts)
	boundaries := make([]float64, len(histogram.Buckets))
	copy(boundaries, histogram.Buckets)
	return &metrics.Float64Histogram{Counts: counts, Buckets: boundaries}
}

// histogramValueAt returns the upper bound of the bucket containing the given
// quantile and whether the histogram had any samples.
func histogramValueAt(histogram *metrics.Float64Histogram, fraction float64) (float64, bool) {
	if histogram == nil || len(histogram.Counts) == 0 {
		return 0, false
	}
	var total uint64
	for _, count := range histogram.Counts {
		total += count
	}
	if total == 0 {
		return 0, false
	}
	threshold := uint64(math.Ceil(fraction * float64(total)))
	if threshold < 1 {
		threshold = 1
	}
	if threshold > total {
		threshold = total
	}
	// threshold is clamped to [1,total], so the cumulative loop always reaches
	// it; the last-bucket value is the fallback for the single-exit shape.
	upper := histogramUpperBound(histogram, len(histogram.Counts)-1)
	var cumulative uint64
	for index, count := range histogram.Counts {
		cumulative += count
		if cumulative >= threshold {
			upper = histogramUpperBound(histogram, index)
			break
		}
	}
	return upper, true
}

// histogramDeltaValueAt computes a quantile over the count delta between two
// cumulative histograms. It reports false when the histograms are incompatible
// or the interval contains no samples.
func histogramDeltaValueAt(current, previous *metrics.Float64Histogram, fraction float64) (float64, bool) {
	if current == nil || previous == nil {
		return 0, false
	}
	if len(current.Counts) != len(previous.Counts) || len(current.Buckets) != len(previous.Buckets) {
		return 0, false
	}
	var total uint64
	for index := range current.Counts {
		if current.Counts[index] > previous.Counts[index] {
			total += current.Counts[index] - previous.Counts[index]
		}
	}
	if total == 0 {
		return 0, false
	}
	threshold := uint64(math.Ceil(fraction * float64(total)))
	if threshold < 1 {
		threshold = 1
	}
	if threshold > total {
		threshold = total
	}
	// threshold is clamped to [1,total], so the cumulative loop always reaches
	// it; the last-bucket value is the fallback for the single-exit shape.
	upper := histogramUpperBound(current, len(current.Counts)-1)
	var cumulative uint64
	for index := range current.Counts {
		count := current.Counts[index]
		prevCount := previous.Counts[index]
		if count > prevCount {
			cumulative += count - prevCount
		}
		if cumulative >= threshold {
			upper = histogramUpperBound(current, index)
			break
		}
	}
	return upper, true
}

// histogramUpperBound returns the exclusive upper bound for bucket index. The
// +Inf terminal boundary falls back to the bucket lower bound.
func histogramUpperBound(histogram *metrics.Float64Histogram, index int) float64 {
	if index+1 < len(histogram.Buckets) {
		upper := histogram.Buckets[index+1]
		if !math.IsInf(upper, 1) {
			return upper
		}
	}
	if index < len(histogram.Buckets) {
		lower := histogram.Buckets[index]
		if !math.IsInf(lower, -1) {
			return lower
		}
	}
	return 0
}

// schedulerP99MS derives the scheduler P99 in milliseconds. It prefers the
// interval delta and falls back to the cumulative histogram on the first
// sample. A negative return means no fresh data is available.
func schedulerP99MS(current, previous *metrics.Float64Histogram) float64 {
	if current == nil {
		return -1
	}
	if previous != nil {
		if seconds, ok := histogramDeltaValueAt(current, previous, 0.99); ok {
			return seconds * 1000
		}
		return -1
	}
	if seconds, ok := histogramValueAt(current, 0.99); ok {
		return seconds * 1000
	}
	return 0
}
