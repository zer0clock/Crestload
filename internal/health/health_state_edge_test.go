package health

import (
	"testing"

	"crestload/internal/model"
)

func TestNormalizeThresholdsClampsEveryPair(t *testing.T) {
	normalized := normalizeThresholds(model.HealthThresholds{
		CPUWarn:          0.50,
		CPUCrit:          0.40,
		GCCPUWarn:        0.20,
		GCCPUCrit:        0.10,
		SchedP99WarnMS:   5,
		SchedP99CritMS:   1,
		GeneratorErrWarn: 0.30,
		GeneratorErrCrit: 0.20,
	})
	if normalized.CPUWarn != 0.50 || normalized.CPUCrit != 0.50 {
		t.Fatalf("cpu thresholds = %v/%v, want 0.50/0.50", normalized.CPUWarn, normalized.CPUCrit)
	}
	if normalized.GCCPUWarn != 0.20 || normalized.GCCPUCrit != 0.20 {
		t.Fatalf("gc thresholds = %v/%v, want 0.20/0.20", normalized.GCCPUWarn, normalized.GCCPUCrit)
	}
	if normalized.SchedP99WarnMS != 5 || normalized.SchedP99CritMS != 5 {
		t.Fatalf("sched thresholds = %v/%v, want 5/5", normalized.SchedP99WarnMS, normalized.SchedP99CritMS)
	}
	if normalized.GeneratorErrWarn != 0.30 || normalized.GeneratorErrCrit != 0.30 {
		t.Fatalf("generator error thresholds = %v/%v, want 0.30/0.30",
			normalized.GeneratorErrWarn, normalized.GeneratorErrCrit)
	}
}

func TestClamp01Bounds(t *testing.T) {
	cases := []struct {
		in   float64
		want float64
	}{
		{-0.5, 0},
		{0, 0},
		{0.5, 0.5},
		{1, 1},
		{2, 1},
	}
	for _, testCase := range cases {
		if got := clamp01(testCase.in); got != testCase.want {
			t.Fatalf("clamp01(%v) = %v, want %v", testCase.in, got, testCase.want)
		}
	}
}

func TestCriticalDimension(t *testing.T) {
	readings := [dimCount]dimensionReading{
		{dim: dimCPU, level: levelWarn},
		{dim: dimGC, level: levelOK},
		{dim: dimSched, level: levelWarn},
	}
	if got := criticalDimension(readings); got != -1 {
		t.Fatalf("criticalDimension(no critical) = %v, want -1", got)
	}

	readings[dimGC] = dimensionReading{dim: dimGC, level: levelCritical}
	readings[dimSched] = dimensionReading{dim: dimSched, level: levelCritical}
	if got := criticalDimension(readings); got != dimGC {
		t.Fatalf("criticalDimension = %v, want the first critical dimension %v", got, dimGC)
	}
}

func TestBreachReasonFallback(t *testing.T) {
	unknown := dimensionReading{dim: dimension(99), level: levelWarn}
	if got := breachReason(unknown); got != "warn" {
		t.Fatalf("breachReason(unknown dim, warn) = %q, want warn", got)
	}
	unknown.level = levelOK
	if got := breachReason(unknown); got != "ok" {
		t.Fatalf("breachReason(unknown dim, ok) = %q, want ok", got)
	}
}

func TestLevelWord(t *testing.T) {
	cases := []struct {
		level healthLevel
		want  string
	}{
		{levelOK, "ok"},
		{levelWarn, "warn"},
		{levelCritical, "critical"},
	}
	for _, testCase := range cases {
		if got := levelWord(testCase.level); got != testCase.want {
			t.Fatalf("levelWord(%v) = %q, want %q", testCase.level, got, testCase.want)
		}
	}
}
