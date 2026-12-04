package metrics

import (
	"testing"
	"time"

	"crestload/internal/model"
)

// TestTickFinalMarksPartial pins that the closing tick is flagged so current
// rates can ignore it, while totals and the series tail still include it.
func TestTickFinalMarksPartial(t *testing.T) {
	collector, base := newTestCollector(t)
	for index := 0; index < 10; index++ {
		collector.RecordRequest("a", model.OutcomeSuccess, time.Millisecond, 0, 0, "")
	}
	collector.Tick(base.Add(time.Second), model.GeneratorSnapshot{})
	point := collector.TickFinal(base.Add(1500*time.Millisecond), model.GeneratorSnapshot{})
	if !point.Partial {
		t.Fatal("final tick must be marked partial")
	}
	snapshot := collector.FinalSnapshot(base.Add(1500 * time.Millisecond))
	if len(snapshot.Series) != 2 || !snapshot.Series[1].Partial {
		t.Fatalf("series = %+v", snapshot.Series)
	}
	if snapshot.QPS.Total != 10 {
		t.Fatalf("totals must include the tail: %d", snapshot.QPS.Total)
	}
	if !nearlyEqual(snapshot.QPS.Current, 10, 1e-9) {
		t.Fatalf("Current = %v, want 10 (partial bucket must not count)", snapshot.QPS.Current)
	}
}

// TestCompleteWindowSkipsPartial keeps the window bounded to the last n
// complete buckets even when a partial bucket sits between them.
func TestCompleteWindowSkipsPartial(t *testing.T) {
	series := make([]model.SeriesPoint, 0, 13)
	for index := 0; index < 11; index++ {
		series = append(series, model.SeriesPoint{T: index, QPS: float64(index)})
	}
	series = append(series, model.SeriesPoint{T: 11, QPS: 100, Partial: true})
	window := completeWindow(series, 10)
	if len(window) != 10 {
		t.Fatalf("window length = %d, want 10", len(window))
	}
	if window[0].T != 1 || window[9].T != 10 {
		t.Fatalf("window = %d..%d, want 1..10", window[0].T, window[9].T)
	}
}

// TestBuildRateIgnoresPartialBucket shows the user-visible effect: a partial
// closing bucket no longer halves the reported current rate.
func TestBuildRateIgnoresPartialBucket(t *testing.T) {
	series := []model.SeriesPoint{
		{T: 1, QPS: 10, QPSuccess: 10},
		{T: 2, QPS: 10, QPSuccess: 10},
		{T: 2, QPS: 0, QPSuccess: 0, Partial: true},
	}
	rate := buildRate(30, 30, 0, 0, 2.5, series, func(p model.SeriesPoint) (float64, float64) {
		return p.QPS, p.QPSuccess
	})
	if !nearlyEqual(rate.Current, 10, 1e-9) {
		t.Fatalf("Current = %v, want 10", rate.Current)
	}
	if rate.Total != 30 || !nearlyEqual(rate.Avg, 12, 1e-9) {
		t.Fatalf("rate = %+v", rate)
	}
}
