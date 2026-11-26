package health

import (
	"math"
	"runtime"
	runtimemetrics "runtime/metrics"
	"sync"
	"testing"
	"time"

	"gostress/internal/model"
)

// fakeSampler feeds pre-built readings to a Monitor.
type fakeSampler struct {
	mu       sync.Mutex
	readings []sampleReading
	index    int
}

func (f *fakeSampler) read(now time.Time) sampleReading {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.readings) == 0 {
		return sampleReading{}
	}
	if f.index >= len(f.readings) {
		return f.readings[len(f.readings)-1]
	}
	reading := f.readings[f.index]
	f.index++
	return reading
}

// cpuReadings builds cumulative CPU readings for the given busy fractions.
// gcFractions, when non-nil, must have the same length; gc is accumulated as a
// fraction of total CPU delta.
func cpuReadings(fractions, gcFractions []float64, cpus int) []sampleReading {
	readings := make([]sampleReading, 0, len(fractions))
	var total, idle, gc float64
	for index, fraction := range fractions {
		total += float64(cpus)
		idle += float64(cpus) * (1 - fraction)
		if gcFractions != nil {
			gc += gcFractions[index] * float64(cpus)
		}
		readings = append(readings, sampleReading{
			cpuTotalSeconds: total,
			cpuIdleSeconds:  idle,
			gcCPUSeconds:    gc,
			goroutines:      int64(10 + index),
			heapBytes:       uint64(8+index) * 1024 * 1024,
		})
	}
	return readings
}

func testHistogram(buckets []float64, counts []uint64) *runtimemetrics.Float64Histogram {
	return &runtimemetrics.Float64Histogram{Counts: counts, Buckets: buckets}
}

func newFakeMonitor(t *testing.T, readings []sampleReading, cpus int) (*Monitor, *fakeSampler) {
	t.Helper()
	monitor := New(Config{CPUs: cpus})
	sampler := &fakeSampler{readings: readings}
	monitor.readSample = sampler.read
	monitor.readRSS = func() float64 { return 64.5 }
	return monitor, sampler
}

func TestFirstSampleEstablishesBaseline(t *testing.T) {
	readings := cpuReadings([]float64{0.5, 0.25}, nil, 4)
	readings[0].goroutines = 7
	readings[0].heapBytes = 8 * 1024 * 1024
	monitor, _ := newFakeMonitor(t, readings, 4)

	base := time.Unix(1700000000, 0)
	first := monitor.Sample(base)
	if first.CPU != 0 {
		t.Fatalf("first sample CPU = %v, want 0 (baseline)", first.CPU)
	}
	if first.GCCPU != 0 {
		t.Fatalf("first sample GCCPU = %v, want 0 (baseline)", first.GCCPU)
	}
	if first.Goroutines != 7 {
		t.Fatalf("Goroutines = %d, want 7", first.Goroutines)
	}
	if math.Abs(first.HeapMB-8) > 1e-9 {
		t.Fatalf("HeapMB = %v, want 8", first.HeapMB)
	}
	if math.Abs(first.RSSMB-64.5) > 1e-9 {
		t.Fatalf("RSSMB = %v, want 64.5", first.RSSMB)
	}

	second := monitor.Sample(base.Add(time.Second))
	// busy delta / elapsed / cpus = (1*4 - 0.75*4) / 1 / 4 = 0.25
	if math.Abs(second.CPU-0.25) > 1e-9 {
		t.Fatalf("CPU = %v, want 0.25", second.CPU)
	}
	if math.Abs(second.GCCPU-0) > 1e-9 {
		t.Fatalf("GCCPU = %v, want 0", second.GCCPU)
	}
	if second.State != model.HealthOK {
		t.Fatalf("State = %q, want ok", second.State)
	}
}

func TestGCCPUFromDelta(t *testing.T) {
	readings := cpuReadings([]float64{0.2, 0.2}, []float64{0.0, 0.10}, 4)
	monitor, _ := newFakeMonitor(t, readings, 4)
	base := time.Unix(1700000000, 0)
	monitor.Sample(base)
	second := monitor.Sample(base.Add(time.Second))
	// gc delta = 0.10*4=0.4 of total delta 4 -> 0.10
	if math.Abs(second.GCCPU-0.10) > 1e-9 {
		t.Fatalf("GCCPU = %v, want 0.10", second.GCCPU)
	}
}

func TestCPUEscalationWarnCriticalRecovery(t *testing.T) {
	fractions := []float64{0.1, 0.9, 0.9, 0.9, 0.96, 0.96, 0.96, 0.1}
	monitor, _ := newFakeMonitor(t, cpuReadings(fractions, nil, 4), 4)
	base := time.Unix(1700000000, 0)

	want := []model.HealthState{
		model.HealthOK,       // baseline
		model.HealthOK,       // warn streak 1
		model.HealthOK,       // warn streak 2
		model.HealthWarn,     // warn streak 3
		model.HealthWarn,     // crit streak 1
		model.HealthWarn,     // crit streak 2
		model.HealthCritical, // crit streak 3
		model.HealthOK,       // immediate recovery
	}
	got := make([]model.HealthState, 0, len(fractions))
	for index := range fractions {
		snapshot := monitor.Sample(base.Add(time.Duration(index) * time.Second))
		got = append(got, snapshot.State)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("state[%d] = %q, want %q (all: %v)", index, got[index], want[index], got)
		}
	}
	if !monitor.Limited() {
		t.Fatal("Limited() = false after critical, want true (latched)")
	}
	if monitor.State() != model.HealthOK {
		t.Fatalf("State() = %q, want ok after recovery", monitor.State())
	}
	events := monitor.Current().Events
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3 (warn, critical, ok): %+v", len(events), events)
	}
	if events[0].State != model.HealthWarn || events[1].State != model.HealthCritical || events[2].State != model.HealthOK {
		t.Fatalf("event states = %q,%q,%q", events[0].State, events[1].State, events[2].State)
	}
}

func TestGCThresholdEscalation(t *testing.T) {
	fractions := []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1}
	gcFractions := []float64{0, 0.15, 0.15, 0.15, 0.25, 0.25, 0.25}
	monitor, _ := newFakeMonitor(t, cpuReadings(fractions, gcFractions, 4), 4)
	base := time.Unix(1700000000, 0)

	want := []model.HealthState{
		model.HealthOK,
		model.HealthOK,
		model.HealthOK,
		model.HealthWarn,
		model.HealthWarn,
		model.HealthWarn,
		model.HealthCritical,
	}
	for index := range want {
		snapshot := monitor.Sample(base.Add(time.Duration(index) * time.Second))
		if snapshot.State != want[index] {
			t.Fatalf("state[%d] = %q, want %q", index, snapshot.State, want[index])
		}
	}
}

func TestSchedP99ThresholdEscalation(t *testing.T) {
	buckets := []float64{0, 0.001, 0.002, 0.005, 0.01}
	cumulative := func(warnCount, critCount uint64) *runtimemetrics.Float64Histogram {
		return testHistogram(buckets, []uint64{0, 0, warnCount, critCount})
	}
	readings := []sampleReading{
		{sched: cumulative(0, 0)},
		{sched: cumulative(100, 0)},
		{sched: cumulative(200, 0)},
		{sched: cumulative(300, 0)},
		{sched: cumulative(300, 100)},
		{sched: cumulative(300, 200)},
		{sched: cumulative(300, 300)},
	}
	monitor, _ := newFakeMonitor(t, readings, 4)
	base := time.Unix(1700000000, 0)

	want := []model.HealthState{
		model.HealthOK,
		model.HealthOK,
		model.HealthOK,
		model.HealthWarn,
		model.HealthWarn,
		model.HealthWarn,
		model.HealthCritical,
	}
	for index := range want {
		snapshot := monitor.Sample(base.Add(time.Duration(index) * time.Second))
		if snapshot.State != want[index] {
			t.Fatalf("state[%d] = %q, want %q (sched p99 %v)", index, snapshot.State, want[index], snapshot.SchedP99MS)
		}
	}
}

func TestEventsBoundedAt100(t *testing.T) {
	fractions := make([]float64, 0, 1+60*4)
	fractions = append(fractions, 0.1)
	for cycle := 0; cycle < 60; cycle++ {
		fractions = append(fractions, 0.99, 0.99, 0.99, 0.1)
	}
	monitor, _ := newFakeMonitor(t, cpuReadings(fractions, nil, 4), 4)
	base := time.Unix(1700000000, 0)
	for index := range fractions {
		monitor.Sample(base.Add(time.Duration(index) * time.Second))
	}
	events := monitor.Current().Events
	if len(events) != maxHealthEvents {
		t.Fatalf("events = %d, want %d", len(events), maxHealthEvents)
	}
}

func TestDefaultThresholds(t *testing.T) {
	monitor := New(Config{})
	thresholds := monitor.Thresholds()
	if thresholds.CPUWarn != 0.85 || thresholds.CPUCrit != 0.95 {
		t.Fatalf("cpu thresholds = %v/%v", thresholds.CPUWarn, thresholds.CPUCrit)
	}
	if thresholds.GCCPUWarn != 0.10 || thresholds.GCCPUCrit != 0.20 {
		t.Fatalf("gc thresholds = %v/%v", thresholds.GCCPUWarn, thresholds.GCCPUCrit)
	}
	if thresholds.SchedP99WarnMS != 2 || thresholds.SchedP99CritMS != 10 {
		t.Fatalf("sched thresholds = %v/%v", thresholds.SchedP99WarnMS, thresholds.SchedP99CritMS)
	}
	if runtime.NumCPU() > 0 && monitor.cpus != runtime.NumCPU() {
		t.Fatalf("cpus = %d, want %d", monitor.cpus, runtime.NumCPU())
	}
}

func TestCustomThresholdsAndClamping(t *testing.T) {
	monitor := New(Config{
		CPUs: 2,
		Thresholds: model.HealthThresholds{
			CPUWarn:        0.50,
			CPUCrit:        0.40, // invalid: clamped up to warn
			SchedP99WarnMS: 1,
			SchedP99CritMS: 5,
		},
	})
	thresholds := monitor.Thresholds()
	if thresholds.CPUWarn != 0.50 {
		t.Fatalf("CPUWarn = %v, want 0.50", thresholds.CPUWarn)
	}
	if thresholds.CPUCrit != 0.50 {
		t.Fatalf("CPUCrit = %v, want clamped to 0.50", thresholds.CPUCrit)
	}
	if thresholds.SchedP99WarnMS != 1 || thresholds.SchedP99CritMS != 5 {
		t.Fatalf("sched thresholds = %v/%v", thresholds.SchedP99WarnMS, thresholds.SchedP99CritMS)
	}
}

func TestCurrentBeforeSampleIsOK(t *testing.T) {
	monitor := New(Config{CPUs: 2})
	current := monitor.Current()
	if current.State != model.HealthOK {
		t.Fatalf("State = %q, want ok", current.State)
	}
	if monitor.Limited() {
		t.Fatal("Limited = true before any sample")
	}
	if monitor.State() != model.HealthOK {
		t.Fatalf("State() = %q, want ok", monitor.State())
	}
}

func TestSnapshotCopiesAreIndependent(t *testing.T) {
	readings := cpuReadings([]float64{0.1, 0.9, 0.9, 0.9}, nil, 4)
	monitor, _ := newFakeMonitor(t, readings, 4)
	base := time.Unix(1700000000, 0)
	for index := range readings {
		monitor.Sample(base.Add(time.Duration(index) * time.Second))
	}
	snapshot := monitor.Current()
	if len(snapshot.Events) == 0 {
		t.Fatal("expected events")
	}
	snapshot.Events[0].Reason = "mutated"
	snapshot.Events[0].Metrics["cpu"] = 999
	again := monitor.Current()
	if again.Events[0].Reason == "mutated" && again.Events[0].Metrics["cpu"] == 999 {
		t.Fatal("Current() leaked its internal events")
	}
}

func TestMonitorConcurrentAccess(t *testing.T) {
	reading := sampleReading{cpuTotalSeconds: 1, cpuIdleSeconds: 0.5, goroutines: 5, heapBytes: 1024}
	monitor := New(Config{CPUs: 2})
	monitor.readSample = func(now time.Time) sampleReading { return reading }
	monitor.readRSS = func() float64 { return 1 }

	var wait sync.WaitGroup
	base := time.Unix(1700000000, 0)
	for goroutine := 0; goroutine < 4; goroutine++ {
		wait.Add(1)
		go func(offset int) {
			defer wait.Done()
			for step := 0; step < 50; step++ {
				monitor.Sample(base.Add(time.Duration(offset*50+step) * time.Second))
				_ = monitor.Current()
				_ = monitor.State()
				_ = monitor.Limited()
				_ = monitor.Thresholds()
			}
		}(goroutine)
	}
	wait.Wait()
}

func TestReadRuntimeMetricsLive(t *testing.T) {
	reading := readRuntimeMetrics(time.Now())
	if reading.cpuTotalSeconds <= 0 {
		t.Fatalf("cpuTotalSeconds = %v, want > 0", reading.cpuTotalSeconds)
	}
	if reading.cpuIdleSeconds < 0 {
		t.Fatalf("cpuIdleSeconds = %v, want >= 0", reading.cpuIdleSeconds)
	}
	if reading.gcCPUSeconds < 0 {
		t.Fatalf("gcCPUSeconds = %v, want >= 0", reading.gcCPUSeconds)
	}
	if reading.goroutines <= 0 {
		t.Fatalf("goroutines = %d, want > 0", reading.goroutines)
	}
	if reading.heapBytes == 0 {
		t.Fatal("heapBytes = 0, want > 0")
	}
	if reading.sched == nil {
		t.Fatal("sched histogram is nil")
	}
	if len(reading.sched.Buckets) != len(reading.sched.Counts)+1 {
		t.Fatalf("histogram shape: %d counts, %d buckets", len(reading.sched.Counts), len(reading.sched.Buckets))
	}
	second := readRuntimeMetrics(time.Now())
	if second.sched == reading.sched {
		t.Fatal("readRuntimeMetrics must deep-copy the histogram (metrics.Read reuses memory)")
	}
}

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
