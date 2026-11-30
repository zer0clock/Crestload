package model

import (
	"math"
	"strings"
	"testing"
	"time"
)

func validProfile(executor Executor) LoadProfile {
	profile := LoadProfile{Executor: executor, Stages: []Stage{{Target: 10, DurationSeconds: 5}}}
	if profile.IsArrivalRate() {
		profile.PreAllocatedVUs = 2
	}
	profile.Normalize()
	return profile
}

func TestProfileValidateAcceptsExecutors(t *testing.T) {
	executors := []Executor{ExecutorConstantVUs, ExecutorRampingVUs, ExecutorConstantArrivalRate, ExecutorRampingArrivalRate}
	for _, executor := range executors {
		profile := validProfile(executor)
		if !profile.IsArrivalRate() != (executor == ExecutorConstantVUs || executor == ExecutorRampingVUs) {
			t.Fatalf("%s IsArrivalRate mismatch", executor)
		}
		if err := profile.Validate(); err != nil {
			t.Fatalf("%s: %v", executor, err)
		}
	}
}

func TestProfileValidateRejectsBadValues(t *testing.T) {
	cases := []struct {
		name    string
		profile LoadProfile
		want    string
	}{
		{"executor", LoadProfile{Executor: "bogus", Stages: []Stage{{Target: 1, DurationSeconds: 1}}}, "unsupported executor"},
		{"no stages", LoadProfile{Executor: ExecutorRampingVUs}, "stages must not be empty"},
		{"too many stages", LoadProfile{Executor: ExecutorRampingVUs, Stages: make([]Stage, 101)}, "too many stages"},
		{"negative target", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: -1, DurationSeconds: 1}}}, "target"},
		{"nan target", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: math.NaN(), DurationSeconds: 1}}}, "target"},
		{"inf target", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: math.Inf(1), DurationSeconds: 1}}}, "target"},
		{"fractional vu", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: 1.5, DurationSeconds: 1}}}, "integer"},
		{"large target", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: MaxVUs + 1, DurationSeconds: 1}}}, "too large"},
		{"short stage", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: 1, DurationSeconds: 0}}}, "duration_seconds"},
		{"long stage", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: 1, DurationSeconds: MaxProfileDurationSeconds + 1}}}, "duration_seconds"},
		{"total too long", LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: 1, DurationSeconds: MaxProfileDurationSeconds}, {Target: 1, DurationSeconds: 1}}}, "at most"},
		{"constant multi stage", LoadProfile{Executor: ExecutorConstantVUs, Stages: []Stage{{Target: 1, DurationSeconds: 1}, {Target: 1, DurationSeconds: 1}}}, "exactly one stage"},
		{"arrival missing pool", LoadProfile{Executor: ExecutorConstantArrivalRate, Stages: []Stage{{Target: 1, DurationSeconds: 1}}}, "pre_allocated_vus"},
		{"arrival huge pool", LoadProfile{Executor: ExecutorConstantArrivalRate, Stages: []Stage{{Target: 1, DurationSeconds: 1}}, PreAllocatedVUs: MaxVUs + 1}, "pre_allocated_vus"},
		{"pool on vu executor", LoadProfile{Executor: ExecutorConstantVUs, Stages: []Stage{{Target: 1, DurationSeconds: 1}}, PreAllocatedVUs: 1}, "only valid for arrival"},
		{"negative grace", LoadProfile{Executor: ExecutorConstantVUs, Stages: []Stage{{Target: 1, DurationSeconds: 1}}, GracefulStopSeconds: -1}, "graceful_stop_seconds"},
		{"huge grace", LoadProfile{Executor: ExecutorConstantVUs, Stages: []Stage{{Target: 1, DurationSeconds: 1}}, GracefulStopSeconds: 3601}, "graceful_stop_seconds"},
	}
	for _, tc := range cases {
		err := tc.profile.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestProfileNormalizeAndTotals(t *testing.T) {
	profile := LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: 2, DurationSeconds: 3}, {Target: 4, DurationSeconds: 7}}}
	profile.Normalize()
	if profile.GracefulStopSeconds != DefaultGracefulStopSeconds {
		t.Fatalf("grace = %d", profile.GracefulStopSeconds)
	}
	if got := profile.TotalDuration(); got != 10*time.Second {
		t.Fatalf("duration = %v", got)
	}
	if got := profile.MaxTarget(); got != 4 {
		t.Fatalf("max target = %v", got)
	}
	empty := LoadProfile{}
	if empty.TotalDuration() != 0 || empty.MaxTarget() != 0 {
		t.Fatalf("empty totals = %v/%v", empty.TotalDuration(), empty.MaxTarget())
	}
	custom := LoadProfile{GracefulStopSeconds: 5}
	custom.Normalize()
	if custom.GracefulStopSeconds != 5 {
		t.Fatalf("custom grace overwritten: %d", custom.GracefulStopSeconds)
	}
}

func TestProfileTargetAt(t *testing.T) {
	if got := (LoadProfile{}).TargetAt(time.Second); got != 0 {
		t.Fatalf("empty = %v", got)
	}
	constant := LoadProfile{Executor: ExecutorConstantVUs, Stages: []Stage{{Target: 9, DurationSeconds: 10}}}
	if got := constant.TargetAt(0); got != 9 {
		t.Fatalf("constant = %v", got)
	}
	arrival := LoadProfile{Executor: ExecutorConstantArrivalRate, Stages: []Stage{{Target: 100, DurationSeconds: 10}}}
	if got := arrival.TargetAt(time.Second); got != 100 {
		t.Fatalf("constant arrival = %v", got)
	}
	ramp := LoadProfile{Executor: ExecutorRampingVUs, Stages: []Stage{{Target: 10, DurationSeconds: 10}, {Target: 2, DurationSeconds: 10}}}
	if got := ramp.TargetAt(-time.Second); got != 0 {
		t.Fatalf("negative elapsed = %v", got)
	}
	if got := ramp.TargetAt(0); got != 0 {
		t.Fatalf("zero elapsed = %v", got)
	}
	if got := ramp.TargetAt(5 * time.Second); got != 5 {
		t.Fatalf("mid first stage = %v", got)
	}
	if got := ramp.TargetAt(10 * time.Second); got != 10 {
		t.Fatalf("first stage end = %v", got)
	}
	if got := ramp.TargetAt(15 * time.Second); got != 6 {
		t.Fatalf("second stage = %v", got)
	}
	if got := ramp.TargetAt(25 * time.Second); got != 2 {
		t.Fatalf("after stages = %v", got)
	}
}

func TestLegacyProfile(t *testing.T) {
	zero := LegacyProfile(0, 10, 5)
	if len(zero.Stages) != 1 || zero.Stages[0].Target != 0 || zero.GracefulStopSeconds != 2 {
		t.Fatalf("zero users = %+v", zero)
	}
	open := LegacyProfile(10, 5, 0)
	if len(open.Stages) != 1 || open.TotalDuration() != 2*time.Second {
		t.Fatalf("open duration = %+v", open)
	}
	short := LegacyProfile(100, 10, 3)
	if len(short.Stages) != 1 || short.Stages[0].DurationSeconds != 3 {
		t.Fatalf("short run = %+v", short)
	}
	normal := LegacyProfile(100, 10, 60)
	if len(normal.Stages) != 2 || normal.Stages[0].DurationSeconds != 10 || normal.Stages[1].DurationSeconds != 50 {
		t.Fatalf("normal = %+v", normal)
	}
	rateless := LegacyProfile(1, 0.3, 10)
	if rateless.Stages[0].DurationSeconds != 4 {
		t.Fatalf("ceil ramp = %+v", rateless)
	}
}

func TestRunConfigProfileHelpers(t *testing.T) {
	legacy := DefaultRunConfig()
	legacy.Normalize()
	if legacy.MaxConcurrentVUs() != legacy.Users {
		t.Fatalf("legacy max vus = %d", legacy.MaxConcurrentVUs())
	}
	if got := legacy.Duration(); got != time.Duration(legacy.DurationSeconds)*time.Second {
		t.Fatalf("legacy duration = %v", got)
	}
	if got := legacy.EffectiveProfile(); got.Executor != ExecutorRampingVUs {
		t.Fatalf("legacy profile = %+v", got)
	}

	profiled := DefaultRunConfig()
	profiled.Profile = &LoadProfile{Executor: ExecutorConstantVUs, Stages: []Stage{{Target: 3, DurationSeconds: 4}}}
	profiled.Normalize()
	if profiled.Users != 100 {
		t.Fatalf("profile normalize touched users: %d", profiled.Users)
	}
	if got := profiled.MaxConcurrentVUs(); got != 3 {
		t.Fatalf("profile max vus = %d", got)
	}
	if effective := profiled.EffectiveProfile(); effective.Executor != ExecutorConstantVUs {
		t.Fatalf("effective profile = %+v", effective)
	}
	if got := profiled.Duration(); got != 4*time.Second {
		t.Fatalf("profile duration = %v", got)
	}
	if err := profiled.Validate(); err != nil {
		t.Fatalf("profile config validate: %v", err)
	}
	bad := DefaultRunConfig()
	bad.Profile = &LoadProfile{Executor: ExecutorRampingVUs}
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "profile:") {
		t.Fatalf("bad profile error = %v", err)
	}
	arrival := DefaultRunConfig()
	arrival.Profile = &LoadProfile{Executor: ExecutorConstantArrivalRate, Stages: []Stage{{Target: 1, DurationSeconds: 1}}, PreAllocatedVUs: 4}
	if got := arrival.MaxConcurrentVUs(); got != 4 {
		t.Fatalf("arrival max vus = %d", got)
	}
	none := RunConfig{}
	if got := none.MaxConcurrentVUs(); got != 1 {
		t.Fatalf("zero max vus = %d", got)
	}
}

func TestRunConfigWarmupValidation(t *testing.T) {
	cfg := DefaultRunConfig()
	cfg.Normalize()
	cfg.DurationSeconds = 10
	cfg.WarmupSeconds = 1
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid warmup: %v", err)
	}
	cfg.WarmupSeconds = -1
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "warmup_seconds") {
		t.Fatalf("negative warmup error = %v", err)
	}
	cfg.WarmupSeconds = 14401
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "warmup_seconds") {
		t.Fatalf("huge warmup error = %v", err)
	}
	cfg.WarmupSeconds = 10
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "shorter than the run duration") {
		t.Fatalf("warmup >= duration error = %v", err)
	}
	open := DefaultRunConfig()
	open.Normalize()
	open.DurationSeconds = 0
	open.WarmupSeconds = 5
	if err := open.Validate(); err != nil {
		t.Fatalf("open run warmup: %v", err)
	}
}
