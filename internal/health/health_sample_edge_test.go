package health

import (
	"math"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestSampleNegativeBusyDeltaClampsToZero(t *testing.T) {
	readings := []sampleReading{
		{cpuTotalSeconds: 10, cpuIdleSeconds: 5, goroutines: 3, heapBytes: 2 * 1024 * 1024},
		{cpuTotalSeconds: 12, cpuIdleSeconds: 8, goroutines: 3, heapBytes: 2 * 1024 * 1024},
	}
	monitor, _ := newFakeMonitor(t, readings, 4)
	base := time.Unix(1700000000, 0)
	monitor.Sample(base)

	snapshot := monitor.Sample(base.Add(time.Second))
	// busyDelta = (12-10) - (8-5) = -1, which must clamp to zero instead of
	// producing negative CPU.
	if snapshot.CPU != 0 {
		t.Fatalf("CPU = %v, want 0 after a negative busy delta", snapshot.CPU)
	}
	if snapshot.GCCPU != 0 {
		t.Fatalf("GCCPU = %v, want 0", snapshot.GCCPU)
	}
	if snapshot.State != model.HealthOK {
		t.Fatalf("State = %q, want ok", snapshot.State)
	}
}

func TestSampleDowngradesCriticalToWarn(t *testing.T) {
	fractions := []float64{0.1, 0.99, 0.99, 0.99, 0.90}
	monitor, _ := newFakeMonitor(t, cpuReadings(fractions, nil, 4), 4)
	base := time.Unix(1700000000, 0)

	want := []model.HealthState{
		model.HealthOK,       // baseline
		model.HealthOK,       // critical streak 1
		model.HealthOK,       // critical streak 2
		model.HealthCritical, // critical streak 3
		model.HealthWarn,     // downgraded one level
	}
	for index := range fractions {
		snapshot := monitor.Sample(base.Add(time.Duration(index) * time.Second))
		if snapshot.State != want[index] {
			t.Fatalf("state[%d] = %q, want %q", index, snapshot.State, want[index])
		}
	}

	events := monitor.Current().Events
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2 (critical, warn): %+v", len(events), events)
	}
	last := events[len(events)-1]
	if last.State != model.HealthWarn {
		t.Fatalf("downgrade event state = %q, want warn", last.State)
	}
	if !strings.HasPrefix(last.Reason, "health downgraded to warn: ") {
		t.Fatalf("downgrade reason = %q, want the downgrade prefix", last.Reason)
	}
	if !strings.Contains(last.Reason, "cpu") {
		t.Fatalf("downgrade reason = %q, want the breaching cpu dimension", last.Reason)
	}
	if !monitor.Limited() {
		t.Fatal("Limited() = false after reaching critical, want latched true")
	}
}

func TestSampleCriticalDimensionSwitch(t *testing.T) {
	// Three critical CPU samples latch the critical state, then CPU recovers while
	// GC becomes critical: the monitor must record the new critical dimension once.
	fractions := []float64{0.1, 0.99, 0.99, 0.99, 0.1, 0.1}
	gcFractions := []float64{0, 0, 0, 0, 0.25, 0.25}
	monitor, _ := newFakeMonitor(t, cpuReadings(fractions, gcFractions, 4), 4)
	base := time.Unix(1700000000, 0)
	for index := range fractions {
		monitor.Sample(base.Add(time.Duration(index) * time.Second))
	}

	events := monitor.Current().Events
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2 (cpu critical, gc critical): %+v", len(events), events)
	}
	if events[0].State != model.HealthCritical || !strings.Contains(events[0].Reason, "cpu") {
		t.Fatalf("first critical event = %+v, want a cpu critical event", events[0])
	}
	second := events[1]
	if second.State != model.HealthCritical {
		t.Fatalf("second event state = %q, want critical", second.State)
	}
	if !strings.Contains(second.Reason, "gc cpu") {
		t.Fatalf("second event reason = %q, want the gc dimension", second.Reason)
	}
	if value := second.Metrics["gc_cpu"]; math.Abs(value-0.25) > 1e-9 {
		t.Fatalf("second event gc_cpu = %v, want 0.25", value)
	}
	if monitor.State() != model.HealthCritical {
		t.Fatalf("State() = %q, want critical while GC remains critical", monitor.State())
	}
}
