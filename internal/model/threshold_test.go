package model

import (
	"math"
	"strings"
	"testing"
)

func TestThresholdValidateAcceptsGlobalAndScoped(t *testing.T) {
	valid := []Threshold{
		{Stat: "qps", Op: "gte", Value: 1000},
		{Stat: "failure_rate", Op: "lte", Value: 0.01},
		{Stat: "dropped_iterations", Op: "lt", Value: 1},
		{Scope: "request", Name: "GET /login", Stat: "p95", Op: "lt", Value: 200},
		{Scope: "transaction", Name: "checkout", Stat: "p999", Op: "lt", Value: 500},
		{Scope: "group", Name: "api", Stat: "rate", Op: "gt", Value: 10},
		{Scope: "custom", Name: "orders", Stat: "count", Op: "gte", Value: 1},
	}
	for i, threshold := range valid {
		if err := threshold.Validate(); err != nil {
			t.Fatalf("valid[%d] %+v: %v", i, threshold, err)
		}
	}
}

func TestThresholdValidateRejectsBadDefinitions(t *testing.T) {
	cases := []struct {
		name      string
		threshold Threshold
		want      string
	}{
		{"scope", Threshold{Scope: "flow", Stat: "qps", Op: "gte"}, "unsupported scope"},
		{"global name", Threshold{Name: "x", Stat: "qps", Op: "gte"}, "name is only allowed"},
		{"global stat", Threshold{Stat: "p95", Op: "gte"}, "unsupported stat"},
		{"scoped name", Threshold{Scope: "request", Stat: "p95", Op: "lt"}, "name is required"},
		{"scoped long name", Threshold{Scope: "request", Name: strings.Repeat("x", 201), Stat: "p95", Op: "lt"}, "too long"},
		{"scoped stat", Threshold{Scope: "request", Name: "r", Stat: "qps", Op: "lt"}, "unsupported stat"},
		{"op", Threshold{Stat: "qps", Op: "eq"}, "unsupported op"},
		{"nan", Threshold{Stat: "qps", Op: "gte", Value: math.NaN()}, "finite"},
		{"inf", Threshold{Stat: "qps", Op: "gte", Value: math.Inf(1)}, "finite"},
		{"delay negative", Threshold{Stat: "qps", Op: "gte", DelayAbortEvalSeconds: -1}, "delay_abort_eval_seconds"},
		{"delay large", Threshold{Stat: "qps", Op: "gte", DelayAbortEvalSeconds: 3601}, "delay_abort_eval_seconds"},
	}
	for _, tc := range cases {
		err := tc.threshold.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want substring %q", tc.name, err, tc.want)
		}
	}
}

func TestThresholdNormalizeMetricAndFailed(t *testing.T) {
	threshold := Threshold{Scope: " Request ", Name: "GET /login", Stat: " P95 ", Op: " LT "}
	threshold.Normalize()
	if threshold.Scope != "request" || threshold.Stat != "p95" || threshold.Op != "lt" {
		t.Fatalf("normalized = %+v", threshold)
	}
	if got := threshold.Metric(); got != "request:GET /login.p95" {
		t.Fatalf("metric = %q", got)
	}
	global := Threshold{Stat: "qps"}
	if got := global.Metric(); got != "qps" {
		t.Fatalf("global metric = %q", got)
	}
	if (ThresholdResult{Passed: true}).Failed() {
		t.Fatal("passed result reported failed")
	}
	if !(ThresholdResult{Passed: false}).Failed() {
		t.Fatal("failed result reported passed")
	}
}

func TestRunConfigValidatesThresholds(t *testing.T) {
	cfg := DefaultRunConfig()
	cfg.Normalize()
	cfg.Thresholds = []Threshold{{Stat: "qps", Op: "gte", Value: 10}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid threshold config: %v", err)
	}
	cfg.Thresholds = []Threshold{{Stat: "bogus", Op: "gte"}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "thresholds[0]") {
		t.Fatalf("invalid threshold error = %v", err)
	}
	cfg.Thresholds = make([]Threshold, MaxThresholds+1)
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "too many thresholds") {
		t.Fatalf("too many thresholds error = %v", err)
	}
}
