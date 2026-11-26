package health

import (
	"math"
	"testing"

	runtimemetrics "runtime/metrics"
)

func TestHistogramValueAt(t *testing.T) {
	histogram := testHistogram([]float64{0, 0.001, 0.002, 0.01, 0.02}, []uint64{50, 40, 9, 1})
	value, ok := histogramValueAt(histogram, 0.99)
	if !ok {
		t.Fatal("histogramValueAt reported no samples")
	}
	if math.Abs(value-0.01) > 1e-12 {
		t.Fatalf("p99 = %v, want 0.01", value)
	}
	value, ok = histogramValueAt(histogram, 0.50)
	if !ok || math.Abs(value-0.001) > 1e-12 {
		t.Fatalf("p50 = %v, want 0.001", value)
	}
	if _, ok := histogramValueAt(testHistogram([]float64{0, 1}, []uint64{0}), 0.99); ok {
		t.Fatal("empty histogram should report no value")
	}
}

func TestHistogramDeltaValueAt(t *testing.T) {
	buckets := []float64{0, 0.001, 0.002, 0.01}
	previous := testHistogram(buckets, []uint64{10, 0, 0})
	current := testHistogram(buckets, []uint64{20, 95, 5})
	value, ok := histogramDeltaValueAt(current, previous, 0.99)
	if !ok {
		t.Fatal("delta quantile reported no samples")
	}
	// interval delta: 10 in bucket0, 95 in bucket1, 5 in bucket2; p99 -> bucket2 upper 0.01
	if math.Abs(value-0.01) > 1e-12 {
		t.Fatalf("delta p99 = %v, want 0.01", value)
	}
	if _, ok := histogramDeltaValueAt(current, previous, 1.0); !ok {
		t.Fatal("p100 delta should exist")
	}
	if _, ok := histogramDeltaValueAt(current, testHistogram(buckets, current.Counts), 0.99); ok {
		t.Fatal("zero delta should report no value")
	}
	if _, ok := histogramDeltaValueAt(current, testHistogram([]float64{0, 0.1}, []uint64{1}), 0.99); ok {
		t.Fatal("incompatible histograms should report no value")
	}
}

func TestHistogramValueAtNilHistogram(t *testing.T) {
	if _, ok := histogramValueAt(nil, 0.99); ok {
		t.Fatal("nil histogram should report no value")
	}
	if _, ok := histogramValueAt(&runtimemetrics.Float64Histogram{}, 0.99); ok {
		t.Fatal("histogram without buckets should report no value")
	}
}

func TestHistogramValueAtClampsFraction(t *testing.T) {
	histogram := testHistogram([]float64{0, 1, 2}, []uint64{3, 1})
	// fraction 0 rounds up to the first sample, i.e. bucket0 (upper bound 1).
	if value, ok := histogramValueAt(histogram, 0); !ok || value != 1 {
		t.Fatalf("fraction 0 = %v/%v, want bucket 1", value, ok)
	}
	// fractions above 1 still resolve to the last bucket (upper bound 2).
	if value, ok := histogramValueAt(histogram, 2); !ok || value != 2 {
		t.Fatalf("fraction 2 = %v/%v, want bucket 2", value, ok)
	}
}

func TestHistogramDeltaValueAtNilInputs(t *testing.T) {
	histogram := testHistogram([]float64{0, 1, 2}, []uint64{3, 1})
	if _, ok := histogramDeltaValueAt(nil, histogram, 0.99); ok {
		t.Fatal("nil current histogram should report no value")
	}
	if _, ok := histogramDeltaValueAt(histogram, nil, 0.99); ok {
		t.Fatal("nil previous histogram should report no value")
	}
}

func TestHistogramDeltaValueAtClampsFraction(t *testing.T) {
	buckets := []float64{0, 1, 2}
	previous := testHistogram(buckets, []uint64{0, 0})
	current := testHistogram(buckets, []uint64{3, 1})
	if value, ok := histogramDeltaValueAt(current, previous, 0); !ok || value != 1 {
		t.Fatalf("delta fraction 0 = %v/%v, want bucket 1", value, ok)
	}
	if value, ok := histogramDeltaValueAt(current, previous, 2); !ok || value != 2 {
		t.Fatalf("delta fraction 2 = %v/%v, want bucket 2", value, ok)
	}
}

func TestHistogramUpperBoundEdges(t *testing.T) {
	// A terminal +Inf upper bound falls back to the bucket lower bound.
	terminal := testHistogram([]float64{0, 1, math.Inf(1)}, []uint64{1, 2})
	if value := histogramUpperBound(terminal, 1); value != 1 {
		t.Fatalf("terminal bucket upper bound = %v, want 1", value)
	}
	// Without a terminal +Inf upper boundary the lower bound is used.
	unbounded := testHistogram([]float64{0, 1}, []uint64{1})
	if value := histogramUpperBound(unbounded, 1); value != 1 {
		t.Fatalf("last bucket without upper bound = %v, want lower bound 1", value)
	}
	// Both bounds infinite and out-of-range indexes degrade to zero.
	infinite := testHistogram([]float64{math.Inf(-1), math.Inf(1)}, []uint64{1})
	if value := histogramUpperBound(infinite, 0); value != 0 {
		t.Fatalf("infinite bucket bounds = %v, want 0", value)
	}
	if value := histogramUpperBound(terminal, 3); value != 0 {
		t.Fatalf("out-of-range index = %v, want 0", value)
	}
}

func TestSchedulerP99Fallbacks(t *testing.T) {
	buckets := []float64{0, 0.001, 0.01}
	current := testHistogram(buckets, []uint64{10, 5})
	previous := testHistogram(buckets, []uint64{10, 5})
	if value := schedulerP99MS(current, previous); value != -1 {
		t.Fatalf("schedulerP99MS(zero delta) = %v, want -1", value)
	}
	if value := schedulerP99MS(testHistogram(buckets, []uint64{0, 0}), nil); value != 0 {
		t.Fatalf("schedulerP99MS(empty histogram) = %v, want 0", value)
	}
	if value := schedulerP99MS(nil, previous); value != -1 {
		t.Fatalf("schedulerP99MS(nil current) = %v, want -1", value)
	}
	// No previous histogram: the cumulative histogram resolves the p99 directly.
	cumulative := testHistogram(buckets, []uint64{0, 90, 10})
	if value := schedulerP99MS(cumulative, nil); math.Abs(value-10) > 1e-12 {
		t.Fatalf("schedulerP99MS(cumulative) = %v, want 10ms", value)
	}
}

func TestCloneFloat64HistogramNil(t *testing.T) {
	if clone := cloneFloat64Histogram(nil); clone != nil {
		t.Fatalf("cloneFloat64Histogram(nil) = %+v, want nil", clone)
	}
	original := &runtimemetrics.Float64Histogram{Counts: []uint64{1, 2}, Buckets: []float64{0, 1, 2}}
	clone := cloneFloat64Histogram(original)
	if clone == original {
		t.Fatal("cloneFloat64Histogram returned the same pointer")
	}
	clone.Counts[0] = 99
	clone.Buckets[0] = 99
	if original.Counts[0] != 1 || original.Buckets[0] != 0 {
		t.Fatalf("clone mutated the original: %+v", original)
	}
}
