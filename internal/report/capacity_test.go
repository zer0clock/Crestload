package report

import (
	"testing"

	"crestload/internal/model"
)

func seriesPoint(t int, qps, p95 float64, target, gen int64) model.SeriesPoint {
	return model.SeriesPoint{T: t, QPS: qps, P95RequestMS: p95, TargetErrors: target, GeneratorErrors: gen, Users: 10 + t}
}

func capacityThresholds() []model.ThresholdResult {
	return []model.ThresholdResult{
		{Threshold: model.Threshold{Stat: "latency_request_p95", Op: "lt", Value: 100}},
		{Threshold: model.Threshold{Stat: "failure_rate", Op: "lte", Value: 0.01}},
	}
}

func TestComputeCapacityNoSLO(t *testing.T) {
	report := model.Report{Snapshot: model.Snapshot{Series: []model.SeriesPoint{seriesPoint(0, 10, 5, 0, 0)}}}
	if got := ComputeCapacity(report); got != nil {
		t.Fatalf("capacity without SLO = %+v", got)
	}
}

func TestComputeCapacityPeakWindow(t *testing.T) {
	points := make([]model.SeriesPoint, 0, 30)
	for i := 0; i < 12; i++ {
		points = append(points, seriesPoint(i, 100, 50, 0, 0))
	}
	for i := 12; i < 22; i++ {
		points = append(points, seriesPoint(i, 200, 50, 0, 0))
	}
	for i := 22; i < 26; i++ {
		points = append(points, seriesPoint(i, 200, 500, 0, 0))
	}
	report := model.Report{Snapshot: model.Snapshot{
		Series:     points,
		Thresholds: capacityThresholds(),
	}}
	capacity := ComputeCapacity(report)
	if capacity == nil || capacity.Reason != "" {
		t.Fatalf("capacity = %+v", capacity)
	}
	if capacity.QPS < 199 || capacity.QPS > 201 {
		t.Fatalf("capacity qps = %v", capacity.QPS)
	}
	if capacity.SustainedSeconds != defaultCapacityWindow || capacity.AtOffsetSeconds != 12 {
		t.Fatalf("window = %+v", capacity)
	}
	if capacity.Users != 10+21 {
		t.Fatalf("users = %d", capacity.Users)
	}
	if capacity.SLO.P95MS != 100 || capacity.SLO.MaxFailureRate != 0.01 {
		t.Fatalf("slo = %+v", capacity.SLO)
	}
}

func TestComputeCapacityNoQualifyingWindow(t *testing.T) {
	report := model.Report{Snapshot: model.Snapshot{
		Series: []model.SeriesPoint{
			seriesPoint(0, 100, 500, 0, 0),
			seriesPoint(1, 0, 50, 0, 0),
			seriesPoint(2, 100, 50, 100, 0),
		},
		Thresholds: []model.ThresholdResult{
			{Threshold: model.Threshold{Stat: "latency_request_p95", Op: "lt", Value: 100}},
			{Threshold: model.Threshold{Stat: "failure_rate", Op: "lt", Value: 0.01}},
		},
	}}
	capacity := ComputeCapacity(report)
	if capacity == nil || capacity.Reason != "no window met the SLO" {
		t.Fatalf("capacity = %+v", capacity)
	}
}

func TestComputeCapacitySkipsWarmup(t *testing.T) {
	points := []model.SeriesPoint{seriesPoint(0, 999, 500, 0, 0)}
	for i := 1; i <= 10; i++ {
		points = append(points, seriesPoint(i, 50, 10, 0, 0))
	}
	report := model.Report{Snapshot: model.Snapshot{
		Series:     points,
		Thresholds: capacityThresholds(),
		Steady:     &model.SteadySummary{FromSeconds: 1},
	}}
	capacity := ComputeCapacity(report)
	if capacity == nil || capacity.AtOffsetSeconds != 1 || capacity.QPS != 50 {
		t.Fatalf("capacity = %+v", capacity)
	}
}

func TestCapacitySLOHelpers(t *testing.T) {
	if _, ok := capacitySLO([]model.ThresholdResult{
		{Threshold: model.Threshold{Scope: "request", Name: "x", Stat: "latency_request_p95", Op: "lt", Value: 1}},
		{Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 10}},
	}); ok {
		t.Fatal("scoped/gte thresholds produced an SLO")
	}
	slo, ok := capacitySLO([]model.ThresholdResult{
		{Threshold: model.Threshold{Stat: "latency_request_p95", Op: "lte", Value: 42}},
		{Threshold: model.Threshold{Stat: "failure_rate", Op: "lt", Value: 0.02}},
	})
	if !ok || slo.P95MS != 42 || slo.MaxFailureRate != 0.02 {
		t.Fatalf("slo = %+v ok=%v", slo, ok)
	}
	if v, ok := thresholdLimit(model.Threshold{Op: "gt", Value: 1}); ok || v != 0 {
		t.Fatalf("gt limit = %v %v", v, ok)
	}
	if v, ok := thresholdLimit(model.Threshold{Op: "eq", Value: 1}); ok || v != 0 {
		t.Fatalf("unknown op limit = %v %v", v, ok)
	}
	if got := capacityFromSeries(nil, nil, model.CapacitySLO{WindowSeconds: 10}); got != nil {
		t.Fatalf("empty series = %+v", got)
	}
	if got := capacityFromSeries([]model.SeriesPoint{seriesPoint(0, 1, 1, 0, 0)}, nil, model.CapacitySLO{}); got != nil {
		t.Fatalf("zero window = %+v", got)
	}
	limitSLO := model.CapacitySLO{P95MS: 100, MaxFailureRate: 0.01}
	if windowMeetsSLO([]model.SeriesPoint{{QPS: 0}}, limitSLO) {
		t.Fatal("zero qps window met the SLO")
	}
	if windowMeetsSLO([]model.SeriesPoint{{QPS: 10, P95RequestMS: 200}}, limitSLO) {
		t.Fatal("slow window met the SLO")
	}
	if windowMeetsSLO([]model.SeriesPoint{{QPS: 10, TargetErrors: 5}}, limitSLO) {
		t.Fatal("error window met the SLO")
	}
	if !windowMeetsSLO([]model.SeriesPoint{{QPS: 10, P95RequestMS: 50}}, limitSLO) {
		t.Fatal("healthy window rejected")
	}
}
