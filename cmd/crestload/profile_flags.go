package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"crestload/internal/model"
)

// buildProfile turns the load-model flags into a profile. It returns nil when
// no profile flag was supplied, preserving the legacy users/spawn_rate/duration
// shorthand.
func buildProfile(executor string, stages []string, graceful time.Duration, preAllocated int, durationSet bool) (*model.LoadProfile, error) {
	if executor == "" && len(stages) == 0 && graceful == 0 && preAllocated == 0 {
		return nil, nil
	}
	if len(stages) == 0 {
		return nil, errors.New("--stage is required when --executor/--graceful-stop/--pre-allocated-vus is set")
	}
	if durationSet {
		return nil, errors.New("--duration cannot be combined with load-model flags; the total comes from --stage")
	}
	if executor == "" {
		executor = string(model.ExecutorRampingVUs)
	}
	if graceful == 0 {
		graceful = time.Duration(model.DefaultGracefulStopSeconds) * time.Second
	}
	profile := &model.LoadProfile{
		Executor:            model.Executor(strings.ToLower(strings.TrimSpace(executor))),
		GracefulStopSeconds: int(graceful / time.Second),
		PreAllocatedVUs:     preAllocated,
	}
	for i, raw := range stages {
		target, duration, err := parseStageSpec(raw)
		if err != nil {
			return nil, fmt.Errorf("--stage #%d: %w", i+1, err)
		}
		profile.Stages = append(profile.Stages, model.Stage{Target: target, DurationSeconds: int(duration / time.Second)})
	}
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	return profile, nil
}

// parseStageSpec parses "TARGET,DURATION" (for example "200,30s").
func parseStageSpec(raw string) (float64, time.Duration, error) {
	targetPart, durationPart, ok := strings.Cut(strings.TrimSpace(raw), ",")
	if !ok {
		return 0, 0, fmt.Errorf("stage %q must look like TARGET,DURATION", raw)
	}
	target, err := strconv.ParseFloat(strings.TrimSpace(targetPart), 64)
	if err != nil {
		return 0, 0, fmt.Errorf("stage %q: target is not a number", raw)
	}
	duration, err := time.ParseDuration(strings.TrimSpace(durationPart))
	if err != nil {
		return 0, 0, fmt.Errorf("stage %q: duration: %v", raw, err)
	}
	return target, duration, nil
}
