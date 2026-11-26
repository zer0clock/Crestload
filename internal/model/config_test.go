package model

import (
	"strings"
	"testing"
	"time"
)

func TestRunStatusHelpers(t *testing.T) {
	for _, s := range []RunStatus{RunStatusStarting, RunStatusRunning, RunStatusStopping} {
		if !s.Active() || s.Terminal() {
			t.Fatalf("%s active/terminal mismatch", s)
		}
	}
	for _, s := range []RunStatus{RunStatusCompleted, RunStatusAborted, RunStatusFailed, RunStatusInterrupted} {
		if s.Active() || !s.Terminal() {
			t.Fatalf("%s active/terminal mismatch", s)
		}
	}
}

func TestRunConfigNormalizeAndValidate(t *testing.T) {
	cfg := RunConfig{}
	cfg.Normalize()
	if cfg.Users != 100 || cfg.SpawnRate != 10 || cfg.HTTP.TimeoutMS != 10000 || cfg.HTTP.ConnectTimeoutMS != 5000 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.HTTP.MaxConnsPerHost != 100 {
		t.Fatalf("max conns = %d", cfg.HTTP.MaxConnsPerHost)
	}
	if cfg.Seed == 0 || cfg.Variables == nil {
		t.Fatalf("seed/vars not initialized: %+v", cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	big := RunConfig{Users: 20000}
	big.Normalize()
	if big.HTTP.MaxConnsPerHost != 14000 {
		t.Fatalf("max conns cap = %d", big.HTTP.MaxConnsPerHost)
	}

	bad := []RunConfig{
		{Users: -1},
		{SpawnRate: -1},
		{DurationSeconds: -1},
		{HTTP: HTTPOptions{TimeoutMS: 50}},
		{HTTP: HTTPOptions{ConnectTimeoutMS: 50}},
		{HTTP: HTTPOptions{MaxConnsPerHost: 500000}},
		{BaseURL: "ftp://example.com"},
		{BaseURL: "http://"},
		{Name: strings.Repeat("x", 121)},
		{ThinkTime: &WaitMS{MinMS: 10, MaxMS: 5}},
	}
	for i, candidate := range bad {
		candidate.Users = pickInt(candidate.Users, 1)
		candidate.SpawnRate = pickFloat(candidate.SpawnRate, 1)
		candidate.HTTP.TimeoutMS = pickInt(candidate.HTTP.TimeoutMS, 1000)
		candidate.HTTP.ConnectTimeoutMS = pickInt(candidate.HTTP.ConnectTimeoutMS, 1000)
		candidate.HTTP.MaxConnsPerHost = pickInt(candidate.HTTP.MaxConnsPerHost, 1)
		if err := candidate.Validate(); err == nil {
			t.Fatalf("case %d should be invalid: %+v", i, candidate)
		}
	}
}

func pickInt(v, fallback int) int {
	if v == 0 {
		return fallback
	}
	return v
}

func pickFloat(v, fallback float64) float64 {
	if v == 0 {
		return fallback
	}
	return v
}

func TestRunConfigRedactedAndHelpers(t *testing.T) {
	cfg := RunConfig{
		HTTP: HTTPOptions{Headers: map[string]string{
			"Authorization": "secret", "cookie": "sid=1", "X-Trace": "abc", "X-Api-Key": "key",
		}},
		DurationSeconds: 3,
	}
	cfg.HTTP.TimeoutMS = 1500
	cfg.HTTP.ConnectTimeoutMS = 700
	red := cfg.Redacted()
	for _, key := range []string{"Authorization", "cookie", "X-Api-Key"} {
		if red.HTTP.Headers[key] != "***" {
			t.Fatalf("%s not redacted: %q", key, red.HTTP.Headers[key])
		}
	}
	if red.HTTP.Headers["X-Trace"] != "abc" {
		t.Fatalf("nonsensitive header changed")
	}
	if cfg.HTTP.Headers["Authorization"] != "secret" {
		t.Fatalf("original config mutated")
	}
	if cfg.Timeout() != 1500*time.Millisecond || cfg.ConnectTimeout() != 700*time.Millisecond || cfg.Duration() != 3*time.Second {
		t.Fatalf("helper durations wrong")
	}
}
