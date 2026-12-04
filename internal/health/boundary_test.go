package health

import (
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/platform"
)

func TestEscalationRequiresConsecutiveSamples(t *testing.T) {
	// Two warn samples, one recovered sample, then two warn samples: the streak
	// must reset and the state must stay ok.
	fractions := []float64{0.1, 0.9, 0.9, 0.1, 0.9, 0.9}
	monitor, _ := newFakeMonitor(t, cpuReadings(fractions, nil, 4), 4)
	base := time.Unix(1700000000, 0)
	for index := range fractions {
		snapshot := monitor.Sample(base.Add(time.Duration(index) * time.Second))
		if snapshot.State != model.HealthOK {
			t.Fatalf("state[%d] = %q, want ok (streak must reset on a healthy sample)", index, snapshot.State)
		}
	}

	// A third consecutive warn sample after the reset escalates.
	again := cpuReadings([]float64{0.1, 0.9, 0.9, 0.9}, nil, 4)
	monitor2, _ := newFakeMonitor(t, again, 4)
	var last model.GeneratorSnapshot
	for index := range again {
		last = monitor2.Sample(base.Add(time.Duration(index) * time.Second))
	}
	if last.State != model.HealthWarn {
		t.Fatalf("state = %q, want warn after three consecutive samples", last.State)
	}
}

func TestPreflightSkipsEmptyDataDir(t *testing.T) {
	withPlatformLimits(t, platform.Limits{DynamicPorts: 16384, MaxOpenFiles: 65536, Detail: map[string]string{}})
	warnings := Preflight(model.RunConfig{Users: 10}, "")
	if len(warnings) != 1 || warnings[0].Code != "platform_limits" {
		t.Fatalf("warnings = %+v, want only platform_limits info", warnings)
	}
}

func TestSampleBeforeAnyElapsedKeepsStateOK(t *testing.T) {
	reading := sampleReading{cpuTotalSeconds: 1, cpuIdleSeconds: 0.5, goroutines: 3, heapBytes: 1024}
	monitor := New(Config{CPUs: 2})
	monitor.readSample = func(now time.Time) sampleReading { return reading }
	monitor.readRSS = func() float64 { return 1 }
	base := time.Unix(1700000000, 0)
	if snapshot := monitor.Sample(base); snapshot.State != model.HealthOK {
		t.Fatalf("state = %q, want ok", snapshot.State)
	}
	// Same timestamp again: elapsed is zero, so CPU stays zero and no divide by
	// zero occurs.
	snapshot := monitor.Sample(base)
	if snapshot.CPU != 0 {
		t.Fatalf("CPU = %v, want 0 for zero elapsed", snapshot.CPU)
	}
	if snapshot.State != model.HealthOK {
		t.Fatalf("state = %q, want ok", snapshot.State)
	}
}
