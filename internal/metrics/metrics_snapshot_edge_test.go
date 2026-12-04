package metrics

import (
	"fmt"
	"math"
	"testing"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"crestload/internal/model"
)

func TestTickClampsNegativeElapsedAndZeroDelta(t *testing.T) {
	base := time.Unix(1700000000, 0)
	collector := New(Options{StartedAt: base})
	point := collector.Tick(base.Add(-time.Second), model.GeneratorSnapshot{})
	if point.T != 0 {
		t.Fatalf("T = %d, want 0 for a sample before the start time", point.T)
	}
	if point.QPS != 0 || point.TPS != 0 {
		t.Fatalf("rates = %v/%v, want zero", point.QPS, point.TPS)
	}

	// The second tick has hasTicked=true and a zero dt, which must be clamped
	// instead of producing NaN/Inf.
	second := collector.Tick(base.Add(-time.Second), model.GeneratorSnapshot{})
	if math.IsNaN(second.QPS) || math.IsInf(second.QPS, 0) {
		t.Fatalf("QPS = %v, want a finite rate for a zero-length interval", second.QPS)
	}
	if second.QPS != 0 {
		t.Fatalf("QPS = %v, want 0 with no recorded requests", second.QPS)
	}
}

func TestRecordErrorFillsMessageAndDedupesSamples(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordError("dial", "request", "", "same sample")
	collector.RecordError("dial", "request", "later message", "same sample")

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Errors) != 1 {
		t.Fatalf("errors = %+v, want one aggregate", snapshot.Errors)
	}
	stat := snapshot.Errors[0]
	if stat.Count != 2 {
		t.Fatalf("Count = %d, want 2", stat.Count)
	}
	if stat.Message != "later message" {
		t.Fatalf("Message = %q, want the first non-empty message", stat.Message)
	}
	if stat.Sample != "same sample" {
		t.Fatalf("Sample = %q, want the duplicate sample recorded once", stat.Sample)
	}
}

func TestCreateMetricReturnsExistingAfterLock(t *testing.T) {
	base := time.Unix(1700000000, 0)
	collector := New(Options{StartedAt: base})

	existingRequest := newRequestMetric("req")
	collector.mu.Lock()
	collector.requests["req"] = existingRequest
	collector.mu.Unlock()
	if got := collector.createRequestMetric("req"); got != existingRequest {
		t.Fatalf("createRequestMetric returned %p, want the existing metric %p", got, existingRequest)
	}

	existingTransaction := newTransactionMetric("tx")
	collector.mu.Lock()
	collector.transactions["tx"] = existingTransaction
	collector.mu.Unlock()
	if got := collector.createTransactionMetric("tx"); got != existingTransaction {
		t.Fatalf("createTransactionMetric returned %p, want the existing metric %p", got, existingTransaction)
	}
}

func TestErrorStatsSkipsMissingAggregate(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.errorsMu.Lock()
	collector.errorKeys = append(collector.errorKeys, errorKey{class: "ghost", side: "request"})
	collector.errorsMu.Unlock()

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Errors) != 0 {
		t.Fatalf("errors = %+v, want none for an error key without an aggregate", snapshot.Errors)
	}
}

func TestErrorStatsSortsByCountClassSide(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordError("boom", "request", "m", "")
	collector.RecordError("boom", "generator", "m", "")
	collector.RecordError("alpha", "request", "m", "")

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Errors) != 3 {
		t.Fatalf("errors = %+v, want 3", snapshot.Errors)
	}
	order := []struct{ class, side string }{
		{"alpha", "request"},
		{"boom", "generator"},
		{"boom", "request"},
	}
	for index, want := range order {
		if snapshot.Errors[index].Class != want.class || snapshot.Errors[index].Side != want.side {
			t.Fatalf("errors[%d] = %s/%s, want %s/%s",
				index, snapshot.Errors[index].Class, snapshot.Errors[index].Side, want.class, want.side)
		}
	}
}

func TestErrorStatsTruncatesAboveCap(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.errorsMu.Lock()
	for index := 0; index < maxErrorClasses+5; index++ {
		key := errorKey{class: fmt.Sprintf("class-%02d", index), side: "request"}
		aggregate := newErrorAggregate(key.class, key.side)
		aggregate.count.Store(1)
		collector.errorKeys = append(collector.errorKeys, key)
		collector.errors[key] = aggregate
	}
	collector.errorsMu.Unlock()

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Errors) != maxErrorClasses {
		t.Fatalf("errors = %d, want truncated to %d", len(snapshot.Errors), maxErrorClasses)
	}
}

func TestCloneRunConfigCopiesMutableFields(t *testing.T) {
	base := time.Unix(1700000000, 0)
	thinkTime := model.WaitMS{MinMS: 10, MaxMS: 20}
	health := model.HealthThresholds{CPUWarn: 0.5}
	config := model.RunConfig{
		Users:     3,
		ThinkTime: &thinkTime,
		HTTP:      model.HTTPOptions{Headers: map[string]string{"X-Test": "original"}},
		Variables: map[string]string{"v": "original"},
		Health:    &health,
	}
	collector := New(Options{StartedAt: base, Config: config})

	// Mutate the caller-owned values after construction.
	thinkTime.MinMS = 99
	health.CPUWarn = 0.99
	config.HTTP.Headers["X-Test"] = "mutated"
	config.Variables["v"] = "mutated"

	cloned := collector.Snapshot(base.Add(time.Second), false).Config
	if cloned.ThinkTime == nil || cloned.ThinkTime.MinMS != 10 || cloned.ThinkTime.MaxMS != 20 {
		t.Fatalf("ThinkTime = %+v, want the original 10..20", cloned.ThinkTime)
	}
	if cloned.HTTP.Headers["X-Test"] != "original" {
		t.Fatalf("headers = %v, want an independent copy", cloned.HTTP.Headers)
	}
	if cloned.Variables["v"] != "original" {
		t.Fatalf("variables = %v, want an independent copy", cloned.Variables)
	}
	if cloned.Health == nil || cloned.Health.CPUWarn != 0.5 {
		t.Fatalf("health = %+v, want the original 0.5 warn threshold", cloned.Health)
	}
	if cloned.Users != 3 {
		t.Fatalf("Users = %d, want 3", cloned.Users)
	}

	// A snapshot must not leak its own copies into the collector either.
	cloned.HTTP.Headers["X-Test"] = "hacked"
	again := collector.Snapshot(base.Add(2*time.Second), false).Config
	if again.HTTP.Headers["X-Test"] != "original" {
		t.Fatalf("second snapshot header = %q, want original", again.HTTP.Headers["X-Test"])
	}
}

func TestCloneGeneratorSnapshotDeepCopies(t *testing.T) {
	base := time.Unix(1700000000, 0)
	system := model.SystemSnapshot{
		Warnings: []string{"host warning"},
		CPU:      model.SystemCPU{PerCore: []float64{0.5, 0.6}},
		Disks:    []model.DiskUsage{{Mount: "C:"}},
		DiskIO:   model.DiskIOStats{Devices: []model.DiskDeviceIO{{Device: "sda"}}},
		NetIO:    model.NetIOStats{Interfaces: []model.NetInterfaceIO{{Name: "eth0"}}},
	}
	events := []model.HealthEvent{
		{State: model.HealthWarn, Reason: "cpu", Metrics: map[string]float64{"cpu": 0.9}},
	}
	generator := model.GeneratorSnapshot{State: model.HealthWarn, System: &system, Events: events}
	collector := New(Options{StartedAt: base})
	collector.Tick(base.Add(time.Second), generator)

	// Mutate the caller-owned values after the tick.
	events[0].Reason = "mutated"
	events[0].Metrics["cpu"] = 999
	system.Warnings[0] = "mutated"
	system.CPU.PerCore[0] = 9
	system.Disks[0].Mount = "mutated"
	system.DiskIO.Devices[0].Device = "mutated"
	system.NetIO.Interfaces[0].Name = "mutated"

	stored := collector.Snapshot(base.Add(time.Second), false).Generator
	if stored.System == nil {
		t.Fatal("stored generator snapshot lost its system metrics")
	}
	if len(stored.Events) != 1 || stored.Events[0].Reason != "cpu" || stored.Events[0].Metrics["cpu"] != 0.9 {
		t.Fatalf("stored events = %+v, want an independent copy", stored.Events)
	}
	if stored.System.Warnings[0] != "host warning" || stored.System.CPU.PerCore[0] != 0.5 {
		t.Fatalf("stored system = %+v, want an independent copy", stored.System)
	}
	if stored.System.Disks[0].Mount != "C:" ||
		stored.System.DiskIO.Devices[0].Device != "sda" ||
		stored.System.NetIO.Interfaces[0].Name != "eth0" {
		t.Fatalf("stored system slices = %+v, want independent copies", stored.System)
	}
}

func TestQuantilesFromHistogramEmpty(t *testing.T) {
	if got := quantilesFromHistogram(nil, 0, 0); got != (model.Quantiles{}) {
		t.Fatalf("nil histogram quantiles = %+v, want zero value", got)
	}
	empty := hdrhistogram.New(latencyLowestValueUS, latencyHighestValueUS, latencySignificantDigits)
	if got := quantilesFromHistogram(empty, 0, 0); got != (model.Quantiles{}) {
		t.Fatalf("empty histogram quantiles = %+v, want zero value", got)
	}
}
