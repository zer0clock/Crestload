package metrics

import (
	"math"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestRecordCustomMetrics(t *testing.T) {
	collector := New(Options{RunID: "custom", RunName: "custom", StartedAt: time.Now().Add(-time.Second)})
	collector.RecordCustom("", CustomCounter, 1)
	collector.RecordCustom("bad", "histogram", 1)
	collector.RecordCustom("nan", CustomGauge, math.NaN())
	collector.RecordCustom("inf", CustomCounter, math.Inf(1))
	for i := 1; i <= 3; i++ {
		collector.RecordCustom("orders", CustomCounter, float64(i))
	}
	collector.RecordCustom("depth", CustomGauge, 10)
	collector.RecordCustom("depth", CustomGauge, 4)
	for i := 0; i < 20; i++ {
		collector.RecordCustom("latency", CustomTrend, float64(i+1))
	}
	collector.RecordCustom("latency", CustomTrend, 0)
	collector.RecordCustom("latency", CustomTrend, 1e9)
	snap := collector.Snapshot(time.Now(), false)
	if len(snap.CustomMetrics) != 3 {
		t.Fatalf("custom metrics = %+v", snap.CustomMetrics)
	}
	byName := map[string]model.CustomMetricStat{}
	for _, stat := range snap.CustomMetrics {
		byName[stat.Name] = stat
	}
	orders := byName["orders"]
	if orders.Kind != CustomCounter || orders.Count != 3 || orders.Sum != 6 {
		t.Fatalf("orders = %+v", orders)
	}
	depth := byName["depth"]
	if depth.Last != 4 || depth.Min != 4 || depth.Max != 10 {
		t.Fatalf("depth = %+v", depth)
	}
	latency := byName["latency"]
	if latency.Kind != CustomTrend || latency.P50 <= 0 || latency.P95 <= 0 {
		t.Fatalf("latency = %+v", latency)
	}
	if snap.CustomMetrics[0].Name != "depth" {
		t.Fatalf("sorted metrics = %+v", snap.CustomMetrics)
	}
}

func TestCustomMetricCardinalityOverflow(t *testing.T) {
	collector := New(Options{RunID: "custom-overflow", RunName: "custom-overflow"})
	for i := 0; i < maxCustomMetrics+5; i++ {
		collector.RecordCustom(customMetricName(i), CustomGauge, 1)
	}
	snap := collector.Snapshot(time.Now(), false)
	if len(snap.CustomMetrics) != maxCustomMetrics {
		t.Fatalf("metrics = %d, want %d", len(snap.CustomMetrics), maxCustomMetrics)
	}
	found := false
	for _, stat := range snap.CustomMetrics {
		if stat.Name == "other" {
			found = true
		}
	}
	if !found {
		t.Fatal("overflow bucket missing")
	}
}

func customMetricName(i int) string {
	return "m" + string(rune('A'+i%26)) + string(rune('a'+i/26%26)) + string(rune('0'+i%10))
}
