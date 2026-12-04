package health

import (
	"math"
	"testing"
	"time"

	"crestload/internal/model"
)

// TestProcessCPUCounterDoesNotAlternate reproduces the artifact seen in the
// field: the runtime CPU classes only advance at GC boundaries, so a 1Hz
// reading derived from them alternates between 0 and 1. The OS process counter
// advances every tick, so the reading is stable and can escalate.
func TestProcessCPUCounterDoesNotAlternate(t *testing.T) {
	base := time.Unix(1700000000, 0)
	const cpus = 16
	const busyCores = 2

	readings := make([]sampleReading, 0, 12)
	for index := 0; index < 12; index++ {
		reading := sampleReading{
			cpuOK:      true,
			cpuSeconds: float64(index) * busyCores,
			goroutines: 10,
		}
		// The runtime classes move once every six samples, mirroring a GC
		// completing every few seconds.
		if index%6 == 0 {
			reading.cpuTotalSeconds = float64(index) * cpus
			reading.cpuIdleSeconds = float64(index) * (cpus - busyCores)
		}
		readings = append(readings, reading)
	}

	monitor, _ := newFakeMonitor(t, readings, cpus)
	monitor.Sample(base)
	for index := 1; index < len(readings); index++ {
		snapshot := monitor.Sample(base.Add(time.Duration(index) * time.Second))
		if math.Abs(snapshot.CPUCores-busyCores) > 1e-9 {
			t.Fatalf("sample %d CPUCores = %v, want %d", index, snapshot.CPUCores, busyCores)
		}
		want := float64(busyCores) / cpus
		if math.Abs(snapshot.CPU-want) > 1e-9 {
			t.Fatalf("sample %d CPU = %v, want %v", index, snapshot.CPU, want)
		}
	}
}

// TestProcessCPUDrivesEscalation proves the CPU dimension can now reach
// critical: with the batched counters it could never breach three samples in a
// row, so generator_limited was never attributable to CPU.
func TestProcessCPUDrivesEscalation(t *testing.T) {
	base := time.Unix(1700000000, 0)
	const cpus = 4
	readings := make([]sampleReading, 0, 5)
	for index := 0; index < 5; index++ {
		readings = append(readings, sampleReading{
			cpuOK:      true,
			cpuSeconds: float64(index) * 3.9, // 97.5% of the machine
		})
	}

	monitor, _ := newFakeMonitor(t, readings, cpus)
	monitor.Sample(base)
	var snapshot model.GeneratorSnapshot
	for index := 1; index < len(readings); index++ {
		snapshot = monitor.Sample(base.Add(time.Duration(index) * time.Second))
	}
	if snapshot.State != model.HealthCritical {
		t.Fatalf("State = %q, want critical", snapshot.State)
	}
	if !monitor.Limited() {
		t.Fatalf("Limited() = false, want true after a critical CPU reading")
	}
}

// TestGCCPUShareHoldsBetweenGCBatches keeps the GC share meaningful: the
// counters only move when a cycle completes, so the interval ratio must hold
// instead of reporting a fake zero.
func TestGCCPUShareHoldsBetweenGCBatches(t *testing.T) {
	base := time.Unix(1700000000, 0)
	readings := []sampleReading{
		{cpuOK: true, cpuSeconds: 0, cpuTotalSeconds: 0, gcCPUSeconds: 0},
		{cpuOK: true, cpuSeconds: 4, cpuTotalSeconds: 4, gcCPUSeconds: 0.4},
		{cpuOK: true, cpuSeconds: 8, cpuTotalSeconds: 4, gcCPUSeconds: 0.4},
	}
	monitor, _ := newFakeMonitor(t, readings, 4)
	monitor.Sample(base)
	second := monitor.Sample(base.Add(time.Second))
	if math.Abs(second.GCCPU-0.1) > 1e-9 {
		t.Fatalf("GCCPU = %v, want 0.1", second.GCCPU)
	}
	third := monitor.Sample(base.Add(2 * time.Second))
	if math.Abs(third.GCCPU-0.1) > 1e-9 {
		t.Fatalf("GCCPU without a new batch = %v, want the last value 0.1", third.GCCPU)
	}
}

// TestGeneratorDiagnosticsRate covers the churn/contention counters.
func TestGeneratorDiagnosticsRate(t *testing.T) {
	base := time.Unix(1700000000, 0)
	readings := []sampleReading{
		{cpuOK: true, cpuSeconds: 0, created: 100, mutexWaitSeconds: 1.0, runnable: 3},
		{cpuOK: true, cpuSeconds: 1, created: 2100, mutexWaitSeconds: 1.25, runnable: 42},
	}
	monitor, _ := newFakeMonitor(t, readings, 4)
	monitor.Sample(base)
	snapshot := monitor.Sample(base.Add(time.Second))

	if math.Abs(snapshot.GoroutinesCreated-2000) > 1e-9 {
		t.Fatalf("GoroutinesCreated = %v, want 2000/s", snapshot.GoroutinesCreated)
	}
	if math.Abs(snapshot.MutexWaitMS-250) > 1e-9 {
		t.Fatalf("MutexWaitMS = %v, want 250", snapshot.MutexWaitMS)
	}
	if snapshot.Runnable != 42 {
		t.Fatalf("Runnable = %d, want 42", snapshot.Runnable)
	}
}

// TestGeneratorDiagnosticsResetOnCounterRewind guards against negative rates
// when a counter resets.
func TestGeneratorDiagnosticsResetOnCounterRewind(t *testing.T) {
	base := time.Unix(1700000000, 0)
	readings := []sampleReading{
		{cpuOK: true, cpuSeconds: 5, created: 500, mutexWaitSeconds: 9},
		{cpuOK: true, cpuSeconds: 1, created: 10, mutexWaitSeconds: 1},
	}
	monitor, _ := newFakeMonitor(t, readings, 4)
	monitor.Sample(base)
	snapshot := monitor.Sample(base.Add(time.Second))
	if snapshot.CPUCores != 0 || snapshot.GoroutinesCreated != 0 || snapshot.MutexWaitMS != 0 {
		t.Fatalf("counters rewound: cpu_cores=%v created=%v mutex=%v, want zeros",
			snapshot.CPUCores, snapshot.GoroutinesCreated, snapshot.MutexWaitMS)
	}
}
