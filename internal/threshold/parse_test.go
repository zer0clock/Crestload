package threshold

import (
	"strings"
	"testing"
)

func TestParseCLI(t *testing.T) {
	cases := []struct {
		spec string
		stat string
		op   string
		val  float64
	}{
		{"qps>=1000", "qps", "gte", 1000},
		{"qps >= 1000.5", "qps", "gte", 1000.5},
		{"failure_rate<=0.01", "failure_rate", "lte", 0.01},
		{"latency_request_p95<300", "latency_request_p95", "lt", 300},
		{"dropped_iterations>0", "dropped_iterations", "gt", 0},
		{"tps>=0", "tps", "gte", 0},
	}
	for _, tc := range cases {
		got, err := ParseCLI(tc.spec)
		if err != nil {
			t.Fatalf("ParseCLI(%q): %v", tc.spec, err)
		}
		if got.Stat != tc.stat || got.Op != tc.op || got.Value != tc.val {
			t.Fatalf("ParseCLI(%q) = %+v", tc.spec, got)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("parsed threshold invalid: %v", err)
		}
	}
}

func TestParseCLIRejectsBadInput(t *testing.T) {
	cases := []struct{ spec, want string }{
		{"", "empty"},
		{"   ", "empty"},
		{"qps", "must look like"},
		{"qps=1000", "must look like"},
		{"qps>=abc", "not a number"},
		{"p95>=1", "unsupported stat"},
		{"request:GET /x.p95<1", "unsupported stat"},
	}
	for _, tc := range cases {
		_, err := ParseCLI(tc.spec)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("ParseCLI(%q) err = %v, want %q", tc.spec, err, tc.want)
		}
	}
}
