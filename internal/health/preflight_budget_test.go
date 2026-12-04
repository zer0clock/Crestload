package health

import (
	"strings"
	"testing"

	"crestload/internal/model"
	"crestload/internal/platform"
)

// TestPortBudgetModelsTimeWaitChurn reproduces the field failure: 10,000 VUs
// against a 28k port range looked safe under the old users-vs-ports check, but
// with a 10s timeout the abandoned connections need ~60k ports in TIME_WAIT.
func TestPortBudgetModelsTimeWaitChurn(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{},
	})
	cfg := model.RunConfig{Users: 10000, HTTP: model.HTTPOptions{TimeoutMS: 10000}}

	warnings := Preflight(cfg, "")
	if !hasCode(warnings, "port_budget_low") {
		t.Fatalf("missing port_budget_low for the field configuration: %+v", warnings)
	}
	message := messageOf(warnings, "port_budget_low")
	if !strings.Contains(message, "60000") {
		t.Fatalf("message should quantify the worst case, got %q", message)
	}
	if !strings.Contains(message, "TIME_WAIT") {
		t.Fatalf("message should explain TIME_WAIT, got %q", message)
	}
}

// TestPortBudgetAcceptsHealthyConcurrency keeps the warning from firing on a
// run that cannot exhaust the range.
func TestPortBudgetAcceptsHealthyConcurrency(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Detail:       map[string]string{},
	})
	cfg := model.RunConfig{Users: 1000, HTTP: model.HTTPOptions{TimeoutMS: 10000}}
	if warnings := Preflight(cfg, ""); hasCode(warnings, "port_budget_low") {
		t.Fatalf("unexpected port_budget_low for 1000 VUs: %+v", warnings)
	}
}

// TestContainerBridgeWarningOnlyForLargeRuns keeps the container advice out of
// small runs where NAT costs nothing.
func TestContainerBridgeWarningOnlyForLargeRuns(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 28232,
		MaxOpenFiles: 1048575,
		Container:    true,
		Detail:       map[string]string{},
	})

	small := Preflight(model.RunConfig{Users: 100, HTTP: model.HTTPOptions{TimeoutMS: 10000}}, "")
	if hasCode(small, "container_bridge_network") {
		t.Fatalf("unexpected container warning for a small run: %+v", small)
	}

	large := Preflight(model.RunConfig{Users: 2000, HTTP: model.HTTPOptions{TimeoutMS: 10000}}, "")
	if !hasCode(large, "container_bridge_network") {
		t.Fatalf("missing container warning for a large containerised run: %+v", large)
	}
	if message := messageOf(large, "container_bridge_network"); !strings.Contains(message, "host") {
		t.Fatalf("container message should recommend host networking, got %q", message)
	}
}

// messageOf returns the message of the first warning with the given code.
func messageOf(warnings []model.PreflightWarning, code string) string {
	for _, item := range warnings {
		if item.Code == code {
			return item.Message
		}
	}
	return ""
}
