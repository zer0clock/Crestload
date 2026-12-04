package scenario

import (
	"fmt"
	"strings"
	"testing"

	"crestload/internal/model"
)

func scenarioWithThresholds(thresholds string) string {
	return `version: 1
defaults:
  base_url: "http://127.0.0.1:1"
flows:
  - name: browse
    steps:
      - request: {path: /x}
thresholds:
` + thresholds
}

func TestParseThresholds(t *testing.T) {
	source := scenarioWithThresholds(`  - {stat: qps, gte: 100}
  - {scope: request, name: "GET /x", stat: p95, lt: 200}
  - {scope: transaction, name: "checkout", stat: p99, lte: 300, abort_on_fail: true, delay_abort_eval: 10s}
  - {stat: failure_rate, op: lte, value: 0.01}
`)
	scn, err := Parse([]byte(source))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(scn.Thresholds) != 4 {
		t.Fatalf("thresholds = %d", len(scn.Thresholds))
	}
	if scn.Summary.Thresholds != 4 {
		t.Fatalf("summary thresholds = %d", scn.Summary.Thresholds)
	}
	first := scn.Thresholds[0]
	if first.Scope != "" || first.Stat != "qps" || first.Op != "gte" || first.Value != 100 {
		t.Fatalf("first = %+v", first)
	}
	third := scn.Thresholds[2]
	if third.Scope != "transaction" || !third.AbortOnFail || third.DelayAbortEvalSeconds != 10 {
		t.Fatalf("third = %+v", third)
	}
	fourth := scn.Thresholds[3]
	if fourth.Op != "lte" || fourth.Value != 0.01 {
		t.Fatalf("fourth = %+v", fourth)
	}
}

func TestParseThresholdErrors(t *testing.T) {
	cases := []struct{ name, thresholds, want string }{
		{"no comparator", "  - {stat: qps}", "exactly one"},
		{"two comparators", "  - {stat: qps, lt: 1, gt: 2}", "exactly one"},
		{"op without value", "  - {stat: qps, value: 1}", "op is required"},
		{"bad delay", "  - {stat: qps, lt: 1, delay_abort_eval: abc}", "delay_abort_eval"},
		{"fractional delay", "  - {stat: qps, lt: 1, delay_abort_eval: 1.5s}", "whole seconds"},
		{"long delay", "  - {stat: qps, lt: 1, delay_abort_eval: 2h}", "whole seconds"},
		{"scoped without name", "  - {scope: request, stat: p95, lt: 1}", "name is required"},
		{"bad scope", "  - {scope: flow, stat: p95, lt: 1}", "unsupported scope"},
		{"global with name", "  - {name: x, stat: qps, lt: 1}", "name is only allowed"},
		{"bad stat", "  - {scope: request, name: r, stat: qps, lt: 1}", "unsupported stat"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(scenarioWithThresholds(tc.thresholds)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCompileThresholdsLimitsAndNilEntries(t *testing.T) {
	b := &builder{}
	if got := b.compileThresholds(nil); got != nil {
		t.Fatalf("nil definitions = %+v", got)
	}
	b = &builder{}
	defs := []*yamlThreshold{nil}
	b.compileThresholds(defs)
	if len(b.errs) != 1 || !strings.Contains(b.errs[0].Message, "empty entry") {
		t.Fatalf("nil entry errors = %+v", b.errs)
	}
	b = &builder{}
	tooMany := make([]*yamlThreshold, model.MaxThresholds+1)
	for i := range tooMany {
		tooMany[i] = &yamlThreshold{Stat: "qps", Gte: floatPtr(1)}
	}
	b.compileThresholds(tooMany)
	if len(b.errs) != 1 || !strings.Contains(b.errs[0].Message, "too many thresholds") {
		t.Fatalf("too many errors = %+v", b.errs)
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestParseYAMLThresholdVariants(t *testing.T) {
	valid := []struct {
		def  *yamlThreshold
		want string
	}{
		{&yamlThreshold{Stat: "qps", Lt: floatPtr(1)}, "lt"},
		{&yamlThreshold{Stat: "qps", Lte: floatPtr(1)}, "lte"},
		{&yamlThreshold{Stat: "qps", Gt: floatPtr(1)}, "gt"},
		{&yamlThreshold{Stat: "qps", Gte: floatPtr(1)}, "gte"},
		{&yamlThreshold{Scope: " Request ", Name: " GET /x ", Stat: " P95 ", Op: " LT ", Value: floatPtr(2)}, "lt"},
	}
	for i, tc := range valid {
		threshold, err := parseYAMLThreshold(tc.def)
		if err != nil {
			t.Fatalf("valid[%d]: %v", i, err)
		}
		if threshold.Op != tc.want {
			t.Fatalf("valid[%d] op = %q want %q", i, threshold.Op, tc.want)
		}
	}
	if _, err := parseYAMLThreshold(&yamlThreshold{Stat: "qps", Op: "gte"}); err == nil {
		t.Fatal("missing value accepted")
	}
}

func TestValidationSummaryCountsThresholds(t *testing.T) {
	source := scenarioWithThresholds("  - {stat: qps, gte: 1}")
	result := Validate([]byte(source))
	if !result.Valid || result.Summary.Thresholds != 1 {
		t.Fatalf("validation = %+v", result)
	}
	invalid := Validate([]byte(scenarioWithThresholds("  - {stat: qps}")))
	if invalid.Valid || len(invalid.Errors) == 0 {
		t.Fatalf("invalid validation = %+v", invalid)
	}
	if !strings.Contains(fmt.Sprint(invalid.Errors), "thresholds[0]") {
		t.Fatalf("error path missing thresholds[0]: %+v", invalid.Errors)
	}
}
