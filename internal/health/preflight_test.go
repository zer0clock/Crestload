package health

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/platform"
)

func withDNSLookup(t *testing.T, fake lookupHostFunc) {
	t.Helper()
	original := dnsLookupHost
	dnsLookupHost = fake
	t.Cleanup(func() { dnsLookupHost = original })
}

func withPlatformLimits(t *testing.T, limits platform.Limits) {
	t.Helper()
	original := detectPlatform
	detectPlatform = func() platform.Limits { return limits }
	t.Cleanup(func() { detectPlatform = original })
}

func findWarning(warnings []model.PreflightWarning, code string) *model.PreflightWarning {
	for index := range warnings {
		if warnings[index].Code == code {
			return &warnings[index]
		}
	}
	return nil
}

func hasCode(warnings []model.PreflightWarning, code string) bool {
	return findWarning(warnings, code) != nil
}

func TestPreflightWritableDataDir(t *testing.T) {
	dir := t.TempDir()
	warnings := Preflight(model.RunConfig{}, dir)
	if hasCode(warnings, "data_dir_unwritable") {
		t.Fatalf("unexpected data_dir_unwritable warning: %+v", warnings)
	}
	info := findWarning(warnings, "platform_limits")
	if info == nil {
		t.Fatalf("missing platform_limits info: %+v", warnings)
	}
	if info.Level != "info" {
		t.Fatalf("platform_limits level = %q, want info", info.Level)
	}
}

func TestPreflightUnwritableDataDir(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	warnings := Preflight(model.RunConfig{}, filepath.Join(blocker, "sub"))
	warning := findWarning(warnings, "data_dir_unwritable")
	if warning == nil {
		t.Fatalf("missing data_dir_unwritable warning: %+v", warnings)
	}
	if warning.Level != "warn" {
		t.Fatalf("level = %q, want warn", warning.Level)
	}
}

func TestPreflightDNSFailure(t *testing.T) {
	called := false
	withDNSLookup(t, func(ctx context.Context, host string) ([]string, error) {
		called = true
		return nil, errors.New("no such host")
	})
	cfg := model.RunConfig{Users: 10, BaseURL: "http://example.test"}
	warnings := Preflight(cfg, "")
	if !called {
		t.Fatal("DNS lookup was not attempted")
	}
	warning := findWarning(warnings, "dns_resolve_failed")
	if warning == nil {
		t.Fatalf("missing dns_resolve_failed warning: %+v", warnings)
	}
	if warning.Level != "warn" {
		t.Fatalf("level = %q, want warn", warning.Level)
	}
}

func TestPreflightDNSSuccess(t *testing.T) {
	withDNSLookup(t, func(ctx context.Context, host string) ([]string, error) {
		return []string{"127.0.0.1"}, nil
	})
	cfg := model.RunConfig{Users: 10, BaseURL: "http://example.test"}
	warnings := Preflight(cfg, "")
	if hasCode(warnings, "dns_resolve_failed") {
		t.Fatalf("unexpected dns warning: %+v", warnings)
	}
}

func TestPreflightDNSIPLiteralSkipsLookup(t *testing.T) {
	withDNSLookup(t, func(ctx context.Context, host string) ([]string, error) {
		t.Fatalf("DNS lookup should be skipped for IP literal %q", host)
		return nil, nil
	})
	cfg := model.RunConfig{Users: 10, BaseURL: "http://127.0.0.1:8080"}
	warnings := Preflight(cfg, "")
	if hasCode(warnings, "dns_resolve_failed") {
		t.Fatalf("unexpected dns warning: %+v", warnings)
	}
}

func TestPreflightDNSLookupHasBudget(t *testing.T) {
	var deadline time.Time
	withDNSLookup(t, func(ctx context.Context, host string) ([]string, error) {
		var ok bool
		deadline, ok = ctx.Deadline()
		if !ok {
			t.Fatal("DNS lookup context has no deadline")
		}
		return nil, errors.New("fail")
	})
	cfg := model.RunConfig{Users: 10, BaseURL: "http://example.test"}
	Preflight(cfg, "")
	if remaining := time.Until(deadline); remaining > dnsLookupTimeout {
		t.Fatalf("lookup budget %v exceeds %v", remaining, dnsLookupTimeout)
	}
}

func TestPreflightConnectionBudgetWarnings(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 10,
		MaxOpenFiles: 32,
		Detail:       map[string]string{"dynamic_ports_source": "test"},
	})
	cfg := model.RunConfig{Users: 100}
	warnings := Preflight(cfg, "")
	if !hasCode(warnings, "fd_budget_low") {
		t.Fatalf("missing fd_budget_low: %+v", warnings)
	}
	if !hasCode(warnings, "port_budget_low") {
		t.Fatalf("missing port_budget_low: %+v", warnings)
	}
}

func TestPreflightConnectionBudgetOK(t *testing.T) {
	withPlatformLimits(t, platform.Limits{
		DynamicPorts: 16384,
		MaxOpenFiles: 65536,
		Detail:       map[string]string{},
	})
	cfg := model.RunConfig{Users: 100}
	warnings := Preflight(cfg, "")
	if hasCode(warnings, "fd_budget_low") || hasCode(warnings, "port_budget_low") {
		t.Fatalf("unexpected budget warnings: %+v", warnings)
	}
}

func TestPreflightNeverBlocks(t *testing.T) {
	withPlatformLimits(t, platform.Limits{DynamicPorts: 0, MaxOpenFiles: 0})
	start := time.Now()
	warnings := Preflight(model.RunConfig{}, "")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Preflight took %v, expected to return quickly", elapsed)
	}
	if len(warnings) == 0 {
		t.Fatal("expected at least the platform_limits info entry")
	}
}

func TestPreflightEmptyBaseURLSkipsDNS(t *testing.T) {
	withDNSLookup(t, func(ctx context.Context, host string) ([]string, error) {
		t.Fatalf("unexpected DNS lookup for %q", host)
		return nil, nil
	})
	if warnings := Preflight(model.RunConfig{Users: 5}, ""); hasCode(warnings, "dns_resolve_failed") {
		t.Fatalf("unexpected dns warning: %+v", warnings)
	}
}
