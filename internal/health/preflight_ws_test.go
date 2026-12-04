package health

import (
	"context"
	"errors"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestPreflightWSBaseDNSFailure(t *testing.T) {
	var hosts []string
	withDNSLookup(t, func(_ context.Context, host string) ([]string, error) {
		hosts = append(hosts, host)
		return nil, errors.New("no such host")
	})
	warnings := Preflight(model.RunConfig{Users: 5, WSBaseURL: "ws://ws.example.test:9000"}, "")
	warning := findWarning(warnings, "dns_resolve_failed")
	if warning == nil || !strings.Contains(warning.Message, "ws_base_url") {
		t.Fatalf("missing ws_base_url dns warning: %+v", warnings)
	}
	if len(hosts) != 1 || hosts[0] != "ws.example.test" {
		t.Fatalf("lookups = %v", hosts)
	}
}

func TestPreflightWSBaseIPSkipsLookup(t *testing.T) {
	withDNSLookup(t, func(_ context.Context, host string) ([]string, error) {
		t.Fatalf("unexpected lookup for %q", host)
		return nil, nil
	})
	if warnings := Preflight(model.RunConfig{Users: 5, WSBaseURL: "ws://127.0.0.1:9000"}, ""); hasCode(warnings, "dns_resolve_failed") {
		t.Fatalf("unexpected dns warning: %+v", warnings)
	}
}

func TestPreflightBothBaseAndWSBaseDNS(t *testing.T) {
	withDNSLookup(t, func(_ context.Context, host string) ([]string, error) {
		return nil, errors.New("fail " + host)
	})
	warnings := Preflight(model.RunConfig{Users: 5, BaseURL: "http://http.example.test", WSBaseURL: "wss://ws.example.test"}, "")
	foundHTTP, foundWS := false, false
	for _, item := range warnings {
		if item.Code != "dns_resolve_failed" {
			continue
		}
		if strings.Contains(item.Message, "base_url") {
			foundHTTP = true
		}
		if strings.Contains(item.Message, "ws_base_url") {
			foundWS = true
		}
	}
	if !foundHTTP || !foundWS {
		t.Fatalf("dns warnings = %+v", warnings)
	}
}

func TestPreflightEmptyWSBaseSkipsLookup(t *testing.T) {
	withDNSLookup(t, func(_ context.Context, host string) ([]string, error) {
		t.Fatalf("unexpected lookup for %q", host)
		return nil, nil
	})
	if warnings := Preflight(model.RunConfig{Users: 5, BaseURL: "http://127.0.0.1:8080"}, ""); hasCode(warnings, "dns_resolve_failed") {
		t.Fatalf("unexpected dns warning: %+v", warnings)
	}
}
