package health

import (
	"strings"
	"testing"

	"crestload/internal/model"
	"crestload/internal/platform"
)

// TestPortBudgetCountsReusedWebSockets pins the field arithmetic: 5,000 VUs
// holding two reused WebSocket connections plus one HTTP connection need 15,000
// persistent ports, and a 10s target timeout adds 30,000 churn ports.
func TestPortBudgetCountsReusedWebSockets(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{"tcp_tw_reuse": "2"},
	})
	cfg := model.RunConfig{Users: 5000, HTTP: model.HTTPOptions{TimeoutMS: 10000}}
	demand := model.SocketDemand{PerVU: 3, ReusedWebSockets: 2, WebSocketEndpoints: 2}

	warnings := PreflightWithDemand(cfg, "", demand)
	if !hasCode(warnings, "port_budget_low") {
		t.Fatalf("missing port_budget_low: %+v", warnings)
	}
	message := messageOf(warnings, "port_budget_low")
	for _, want := range []string{"15000", "30000", "45000", "sysctl", "tcp_tw_reuse=2", "TIME_WAIT"} {
		if !strings.Contains(message, want) {
			t.Fatalf("message missing %q: %s", want, message)
		}
	}
}

// TestPortBudgetDiscountsTimeWaitReuse covers the tuned host: with
// tcp_tw_reuse=1 the same run fits because TIME_WAIT ports are reusable.
func TestPortBudgetDiscountsTimeWaitReuse(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{"tcp_tw_reuse": "1"},
	})
	cfg := model.RunConfig{Users: 5000, HTTP: model.HTTPOptions{TimeoutMS: 10000}}
	demand := model.SocketDemand{PerVU: 3, ReusedWebSockets: 2, WebSocketEndpoints: 2}

	if warnings := PreflightWithDemand(cfg, "", demand); hasCode(warnings, "port_budget_low") {
		t.Fatalf("unexpected port_budget_low with tcp_tw_reuse=1: %+v", warnings)
	}
	// Loopback-only reuse (value 2) must not buy the discount.
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{"tcp_tw_reuse": "2"},
	})
	if warnings := PreflightWithDemand(cfg, "", demand); !hasCode(warnings, "port_budget_low") {
		t.Fatalf("tcp_tw_reuse=2 must not discount the churn term: %+v", warnings)
	}
}

// TestPortBudgetFallsBackToOneSocketPerVU keeps unknown scripts conservative.
func TestPortBudgetFallsBackToOneSocketPerVU(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{},
	})
	cfg := model.RunConfig{Users: 1000, HTTP: model.HTTPOptions{TimeoutMS: 10000}}
	if warnings := Preflight(cfg, ""); hasCode(warnings, "port_budget_low") {
		t.Fatalf("1000 VUs at one socket each must fit: %+v", warnings)
	}
	// A non-positive PerVU is treated as unknown, not as zero sockets.
	demand := model.SocketDemand{PerVU: 0, ReusedWebSockets: 0}
	if warnings := PreflightWithDemand(cfg, "", demand); hasCode(warnings, "port_budget_low") {
		t.Fatalf("unknown demand must fall back to one socket per VU: %+v", warnings)
	}
}

// TestTimeWaitReuseReadsOnlyValueOne pins the tcp_tw_reuse semantics the port
// budget depends on.
func TestTimeWaitReuseReadsOnlyValueOne(t *testing.T) {
	cases := []struct {
		detail map[string]string
		want   bool
	}{
		{map[string]string{"tcp_tw_reuse": "1"}, true},
		{map[string]string{"tcp_tw_reuse": " 1 "}, true},
		{map[string]string{"tcp_tw_reuse": "2"}, false},
		{map[string]string{"tcp_tw_reuse": "0"}, false},
		{map[string]string{}, false},
		{nil, false},
	}
	for _, testCase := range cases {
		limits := platform.Limits{Detail: testCase.detail}
		if got := timeWaitReuse(limits); got != testCase.want {
			t.Fatalf("timeWaitReuse(%v) = %v, want %v", testCase.detail, got, testCase.want)
		}
	}
	if got := twReuseLabel(platform.Limits{Detail: map[string]string{}}); got != "unknown" {
		t.Fatalf("twReuseLabel(empty) = %q, want unknown", got)
	}
	if got := twReuseLabel(platform.Limits{Detail: map[string]string{"tcp_tw_reuse": "1"}}); got != "1" {
		t.Fatalf("twReuseLabel(1) = %q, want 1", got)
	}
}

// TestPortBudgetMessageRendersSubSecondTimeout keeps the churn explanation
// readable when the run uses a 500ms timeout (the field storm setting).
func TestPortBudgetMessageRendersSubSecondTimeout(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{},
	})
	cfg := model.RunConfig{Users: 3000, HTTP: model.HTTPOptions{TimeoutMS: 500}}
	message := messageOf(PreflightWithDemand(cfg, "", model.SocketDemand{PerVU: 1}), "port_budget_low")
	if !strings.Contains(message, "500ms") {
		t.Fatalf("message = %q, want the 500ms timeout", message)
	}
}
