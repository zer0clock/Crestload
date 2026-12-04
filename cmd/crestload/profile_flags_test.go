package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestBuildProfileNoFlags(t *testing.T) {
	profile, err := buildProfile("", nil, 0, 0, false)
	if err != nil || profile != nil {
		t.Fatalf("no flags = %+v,%v", profile, err)
	}
}

func TestBuildProfileErrors(t *testing.T) {
	cases := []struct {
		name        string
		executor    string
		stages      []string
		graceful    time.Duration
		preAlloc    int
		durationSet bool
		want        string
	}{
		{"missing stage", "constant-vus", nil, 0, 0, false, "--stage is required"},
		{"duration conflict", "ramping-vus", []string{"1,1s"}, 0, 0, true, "cannot be combined"},
		{"bad stage", "ramping-vus", []string{"bogus"}, 0, 0, false, "TARGET,DURATION"},
		{"bad target", "ramping-vus", []string{"x,1s"}, 0, 0, false, "not a number"},
		{"bad duration", "ramping-vus", []string{"1,nope"}, 0, 0, false, "duration"},
		{"validate constant", "constant-vus", []string{"1,1s", "2,1s"}, 0, 0, false, "exactly one stage"},
		{"validate arrival", "constant-arrival-rate", []string{"10,1s"}, 0, 0, false, "pre_allocated_vus"},
	}
	for _, tc := range cases {
		_, err := buildProfile(tc.executor, tc.stages, tc.graceful, tc.preAlloc, tc.durationSet)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestBuildProfileHappy(t *testing.T) {
	profile, err := buildProfile("", []string{"10,1s", "20,2s"}, 0, 0, false)
	if err != nil {
		t.Fatalf("buildProfile: %v", err)
	}
	if profile.Executor != model.ExecutorRampingVUs || profile.GracefulStopSeconds != model.DefaultGracefulStopSeconds {
		t.Fatalf("profile = %+v", profile)
	}
	if len(profile.Stages) != 2 || profile.Stages[1].Target != 20 || profile.Stages[1].DurationSeconds != 2 {
		t.Fatalf("stages = %+v", profile.Stages)
	}
	single, err := buildProfile("constant-vus", []string{"3,5s"}, 7*time.Second, 0, false)
	if err != nil {
		t.Fatalf("single: %v", err)
	}
	if single.GracefulStopSeconds != 7 {
		t.Fatalf("grace = %d", single.GracefulStopSeconds)
	}
	arrival, err := buildProfile("constant-arrival-rate", []string{"50,2s"}, 0, 2, false)
	if err != nil {
		t.Fatalf("arrival: %v", err)
	}
	if arrival.PreAllocatedVUs != 2 || !arrival.IsArrivalRate() {
		t.Fatalf("arrival = %+v", arrival)
	}
}

func TestCmdRunProfileFlags(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	baseArgs := []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-log-level", "error", "-json"}
	t.Run("conflict", func(t *testing.T) {
		capture(t)
		err := cmdRun(context.Background(), append(baseArgs, "-duration", "1s", "-executor", "constant-vus", "-stage", "2,1s"))
		if err == nil || !strings.Contains(err.Error(), "cannot be combined") {
			t.Fatalf("cmdRun = %v", err)
		}
	})
	t.Run("constant vus", func(t *testing.T) {
		out, _ := capture(t)
		started := time.Now()
		err := cmdRun(context.Background(), append(baseArgs, "-executor", "constant-vus", "-stage", "2,1s"))
		if err != nil {
			t.Fatalf("cmdRun: %v", err)
		}
		if elapsed := time.Since(started); elapsed < 900*time.Millisecond || elapsed > 10*time.Second {
			t.Fatalf("elapsed = %v", elapsed)
		}
		var report model.Report
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatalf("json: %v", err)
		}
		if report.Config.Profile == nil || report.Config.Profile.Executor != model.ExecutorConstantVUs {
			t.Fatalf("profile = %+v", report.Config.Profile)
		}
		if report.Config.Users != 2 || report.Config.DurationSeconds != 1 {
			t.Fatalf("config users/duration = %d/%d", report.Config.Users, report.Config.DurationSeconds)
		}
	})
	t.Run("arrival rate", func(t *testing.T) {
		out, _ := capture(t)
		err := cmdRun(context.Background(), append(baseArgs, "-executor", "constant-arrival-rate", "-stage", "20,1s", "-pre-allocated-vus", "2"))
		if err != nil {
			t.Fatalf("cmdRun: %v", err)
		}
		var report model.Report
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatalf("json: %v", err)
		}
		if report.ScheduledIterations == 0 {
			t.Fatalf("no scheduled iterations: %+v", report.Snapshot)
		}
	})
}
