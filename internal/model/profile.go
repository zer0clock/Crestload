package model

import (
	"fmt"
	"math"
	"time"
)

// Executor selects the load model of a run.
type Executor string

const (
	// ExecutorConstantVUs keeps a fixed VU population (closed model).
	ExecutorConstantVUs Executor = "constant-vus"
	// ExecutorRampingVUs ramps the VU population through stages (closed model).
	ExecutorRampingVUs Executor = "ramping-vus"
	// ExecutorConstantArrivalRate schedules a fixed iteration rate (open model).
	ExecutorConstantArrivalRate Executor = "constant-arrival-rate"
	// ExecutorRampingArrivalRate ramps the scheduled iteration rate (open model).
	ExecutorRampingArrivalRate Executor = "ramping-arrival-rate"
)

// Stage is one segment of a load profile. Target is a VU count for VU
// executors and an iteration rate per second for arrival-rate executors.
type Stage struct {
	Target          float64 `json:"target"`
	DurationSeconds int     `json:"duration_seconds"`
}

// LoadProfile describes how the generator drives load over time. Stages are
// linearly interpolated; after the last stage the final target is held until
// the total duration elapses (or until stopped when the total is zero).
type LoadProfile struct {
	Executor            Executor `json:"executor"`
	Stages              []Stage  `json:"stages"`
	GracefulStopSeconds int      `json:"graceful_stop_seconds,omitempty"`
	// PreAllocatedVUs is the worker pool size for arrival-rate executors.
	PreAllocatedVUs int `json:"pre_allocated_vus,omitempty"`
}

// MaxVUs bounds the VU target accepted by validation.
const MaxVUs = 1_000_000

// MaxProfileDurationSeconds mirrors the legacy duration limit.
const MaxProfileDurationSeconds = 14400

// DefaultGracefulStopSeconds is used when a profile omits graceful_stop.
const DefaultGracefulStopSeconds = 30

// IsArrivalRate reports whether the executor schedules iterations by rate.
func (p LoadProfile) IsArrivalRate() bool {
	return p.Executor == ExecutorConstantArrivalRate || p.Executor == ExecutorRampingArrivalRate
}

// Validate checks the profile. Call Normalize first.
func (p *LoadProfile) Validate() error {
	switch p.Executor {
	case ExecutorConstantVUs, ExecutorRampingVUs, ExecutorConstantArrivalRate, ExecutorRampingArrivalRate:
	default:
		return fmt.Errorf("unsupported executor %q", p.Executor)
	}
	if len(p.Stages) == 0 {
		return fmt.Errorf("stages must not be empty")
	}
	if len(p.Stages) > 100 {
		return fmt.Errorf("too many stages (max 100)")
	}
	total := 0
	for i, stage := range p.Stages {
		if stage.Target < 0 || math.IsNaN(stage.Target) || math.IsInf(stage.Target, 0) {
			return fmt.Errorf("stages[%d].target must be a finite non-negative number", i)
		}
		if !p.IsArrivalRate() && stage.Target != math.Trunc(stage.Target) {
			return fmt.Errorf("stages[%d].target must be an integer VU count", i)
		}
		if stage.Target > MaxVUs {
			return fmt.Errorf("stages[%d].target is too large (max %d)", i, MaxVUs)
		}
		if stage.DurationSeconds < 1 || stage.DurationSeconds > MaxProfileDurationSeconds {
			return fmt.Errorf("stages[%d].duration_seconds must be between 1 and %d", i, MaxProfileDurationSeconds)
		}
		total += stage.DurationSeconds
	}
	if total > MaxProfileDurationSeconds {
		return fmt.Errorf("profile duration must be at most %d seconds", MaxProfileDurationSeconds)
	}
	if p.Executor == ExecutorConstantVUs || p.Executor == ExecutorConstantArrivalRate {
		if len(p.Stages) != 1 {
			return fmt.Errorf("executor %q requires exactly one stage", p.Executor)
		}
	}
	if p.IsArrivalRate() {
		if p.PreAllocatedVUs < 1 || p.PreAllocatedVUs > MaxVUs {
			return fmt.Errorf("pre_allocated_vus must be between 1 and %d for arrival-rate executors", MaxVUs)
		}
	} else if p.PreAllocatedVUs != 0 {
		return fmt.Errorf("pre_allocated_vus is only valid for arrival-rate executors")
	}
	if p.GracefulStopSeconds < 0 || p.GracefulStopSeconds > 3600 {
		return fmt.Errorf("graceful_stop_seconds must be between 0 and 3600")
	}
	return nil
}

// Normalize applies defaults.
func (p *LoadProfile) Normalize() {
	if p.GracefulStopSeconds == 0 {
		p.GracefulStopSeconds = DefaultGracefulStopSeconds
	}
}

// TotalDuration returns the planned duration (0 means run until stopped).
func (p LoadProfile) TotalDuration() time.Duration {
	total := 0
	for _, stage := range p.Stages {
		total += stage.DurationSeconds
	}
	return time.Duration(total) * time.Second
}

// TargetAt returns the interpolated target at elapsed. For VU executors the
// value is a VU count; for arrival-rate executors it is iterations per second.
func (p LoadProfile) TargetAt(elapsed time.Duration) float64 {
	if len(p.Stages) == 0 {
		return 0
	}
	if p.Executor == ExecutorConstantVUs || p.Executor == ExecutorConstantArrivalRate {
		return p.Stages[0].Target
	}
	remaining := elapsed.Seconds()
	if remaining <= 0 {
		return 0
	}
	prev := 0.0
	for _, stage := range p.Stages {
		duration := float64(stage.DurationSeconds)
		if remaining <= duration {
			return prev + (stage.Target-prev)*(remaining/duration)
		}
		remaining -= duration
		prev = stage.Target
	}
	return prev
}

// MaxTarget returns the largest stage target.
func (p LoadProfile) MaxTarget() float64 {
	max := 0.0
	for _, stage := range p.Stages {
		if stage.Target > max {
			max = stage.Target
		}
	}
	return max
}

// LegacyProfile builds the equivalent profile for the pre-profile run config.
// It preserves the "spawn users at spawn_rate, hold until duration" behaviour.
func LegacyProfile(users int, spawnRate float64, durationSeconds int) LoadProfile {
	profile := LoadProfile{Executor: ExecutorRampingVUs, GracefulStopSeconds: 2}
	if users <= 0 {
		profile.Stages = []Stage{{Target: 0, DurationSeconds: 1}}
		return profile
	}
	rampSeconds := int(math.Ceil(float64(users) / spawnRate))
	if durationSeconds <= 0 {
		profile.Stages = []Stage{{Target: float64(users), DurationSeconds: rampSeconds}}
		return profile
	}
	if rampSeconds >= durationSeconds {
		profile.Stages = []Stage{{Target: float64(users), DurationSeconds: durationSeconds}}
		return profile
	}
	profile.Stages = []Stage{
		{Target: float64(users), DurationSeconds: rampSeconds},
		{Target: float64(users), DurationSeconds: durationSeconds - rampSeconds},
	}
	return profile
}
