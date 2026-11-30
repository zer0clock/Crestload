package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRunConfigNormalizeWSBaseURL(t *testing.T) {
	cfg := RunConfig{WSBaseURL: "  ws://example.test:9000/  "}
	cfg.Normalize()
	if cfg.WSBaseURL != "ws://example.test:9000" {
		t.Fatalf("WSBaseURL = %q", cfg.WSBaseURL)
	}
	cfg = RunConfig{}
	cfg.Normalize()
	if cfg.WSBaseURL != "" {
		t.Fatalf("empty WSBaseURL = %q", cfg.WSBaseURL)
	}
}

func TestValidateWSBaseURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "", ""},
		{"ws", "ws://example.test:9000", ""},
		{"wss", "wss://example.test/", ""},
		{"http", "http://example.test", "must use ws or wss"},
		{"no scheme", "example.test:9000", "must use ws or wss"},
		{"no host", "ws://", "must include a host"},
		{"path", "ws://example.test/ws", "origin"},
		{"query", "ws://example.test?x=1", "origin"},
		{"fragment", "ws://example.test#f", "origin"},
		{"parse", "ws://[::1", "ws_base_url:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateWSBaseURL(tc.raw)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validateWSBaseURL(%q) = %v", tc.raw, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateWSBaseURL(%q) = %v, want %q", tc.raw, err, tc.want)
			}
		})
	}
}

func TestRunConfigValidateWSBaseURL(t *testing.T) {
	cfg := DefaultRunConfig()
	cfg.Normalize()
	cfg.WSBaseURL = "ws://127.0.0.1:9000"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid ws base rejected: %v", err)
	}
	cfg.WSBaseURL = "http://127.0.0.1:9000"
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "ws_base_url") {
		t.Fatalf("invalid ws base = %v", err)
	}
}

func TestRunConfigWSBaseURLJSON(t *testing.T) {
	data, err := json.Marshal(RunConfig{WSBaseURL: "ws://example.test:9000"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\"ws_base_url\":\"ws://example.test:9000\"") {
		t.Fatalf("json = %s", data)
	}
	data, err = json.Marshal(RunConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "ws_base_url") {
		t.Fatalf("empty ws_base_url should be omitted: %s", data)
	}
}

func TestRunConfigRedactedKeepsWSBaseURL(t *testing.T) {
	cfg := RunConfig{WSBaseURL: "ws://example.test:9000", HTTP: HTTPOptions{Headers: map[string]string{"Authorization": "secret"}}}
	out := cfg.Redacted()
	if out.WSBaseURL != cfg.WSBaseURL {
		t.Fatalf("redacted WSBaseURL = %q", out.WSBaseURL)
	}
}
