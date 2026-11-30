package model

import (
	"strings"
	"testing"
)

func TestRunConfigNetworkValidation(t *testing.T) {
	base := DefaultRunConfig()
	base.Normalize()
	valid := base
	valid.BaseURLs = []BaseURLTarget{{URL: "http://a", Weight: 2}, {URL: "http://b/"}}
	valid.HTTP.ProxyURL = "http://127.0.0.1:3128"
	valid.HTTP.DNSTTLMS = 1000
	valid.HTTP.HostHeader = "example.test"
	valid.Normalize()
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid network config: %v", err)
	}
	if valid.BaseURLs[1].Weight != 1 || valid.BaseURLs[1].URL != "http://b" {
		t.Fatalf("normalized base urls = %+v", valid.BaseURLs)
	}
	cases := []struct {
		name   string
		mutate func(*RunConfig)
		want   string
	}{
		{"bad base url", func(c *RunConfig) { c.BaseURLs = []BaseURLTarget{{URL: "ftp://x"}} }, "base_urls[0]"},
		{"too many base urls", func(c *RunConfig) { c.BaseURLs = make([]BaseURLTarget, 51) }, "too many base_urls"},
		{"bad weight", func(c *RunConfig) { c.BaseURLs = []BaseURLTarget{{URL: "http://x", Weight: -1}} }, "weight"},
		{"bad proxy", func(c *RunConfig) { c.HTTP.ProxyURL = "socks5://x" }, "proxy_url"},
		{"cert without key", func(c *RunConfig) { c.HTTP.CertFile = "c.pem" }, "cert_file and http.key_file"},
		{"bad dns ttl", func(c *RunConfig) { c.HTTP.DNSTTLMS = -1 }, "dns_ttl_ms"},
		{"long host header", func(c *RunConfig) { c.HTTP.HostHeader = strings.Repeat("x", 257) }, "host_header"},
	}
	for _, tc := range cases {
		cfg := base
		cfg.BaseURLs = nil
		cfg.HTTP.ProxyURL = ""
		cfg.HTTP.CertFile, cfg.HTTP.KeyFile = "", ""
		cfg.HTTP.DNSTTLMS = 0
		cfg.HTTP.HostHeader = ""
		tc.mutate(&cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestRunConfigMaxIterationsValidation(t *testing.T) {
	cfg := DefaultRunConfig()
	cfg.Normalize()
	cfg.MaxIterations = 10
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid max iterations: %v", err)
	}
	cfg.MaxIterations = -1
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "max_iterations") {
		t.Fatalf("negative max iterations err = %v", err)
	}
}

func TestTargetMetricsValidation(t *testing.T) {
	base := DefaultRunConfig()
	base.Normalize()
	valid := base
	valid.TargetMetrics = &TargetMetricsConfig{
		URL: "http://prom:9090", IntervalSeconds: 5, TimeoutMS: 1000,
		Headers: map[string]string{"Authorization": "Bearer t"},
		Queries: []TargetMetricQuery{{Name: "cpu", Query: "sum(rate(cpu[1m]))"}},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid target metrics: %v", err)
	}
	cases := []struct {
		name string
		cfg  *TargetMetricsConfig
		want string
	}{
		{"bad url", &TargetMetricsConfig{URL: "nope", Queries: []TargetMetricQuery{{Name: "a", Query: "b"}}}, "target_metrics.url"},
		{"bad interval", &TargetMetricsConfig{URL: "http://p", IntervalSeconds: -1, Queries: []TargetMetricQuery{{Name: "a", Query: "b"}}}, "interval_seconds"},
		{"bad timeout", &TargetMetricsConfig{URL: "http://p", TimeoutMS: -1, Queries: []TargetMetricQuery{{Name: "a", Query: "b"}}}, "timeout_ms"},
		{"no queries", &TargetMetricsConfig{URL: "http://p"}, "between 1 and 50"},
		{"too many queries", &TargetMetricsConfig{URL: "http://p", Queries: make([]TargetMetricQuery, 51)}, "between 1 and 50"},
		{"empty name", &TargetMetricsConfig{URL: "http://p", Queries: []TargetMetricQuery{{Name: " ", Query: "b"}}}, "name must be"},
		{"long name", &TargetMetricsConfig{URL: "http://p", Queries: []TargetMetricQuery{{Name: strings.Repeat("x", 65), Query: "b"}}}, "name must be"},
		{"duplicate name", &TargetMetricsConfig{URL: "http://p", Queries: []TargetMetricQuery{{Name: "a", Query: "b"}, {Name: "a", Query: "c"}}}, "duplicated"},
		{"empty query", &TargetMetricsConfig{URL: "http://p", Queries: []TargetMetricQuery{{Name: "a", Query: " "}}}, "query must be"},
		{"long query", &TargetMetricsConfig{URL: "http://p", Queries: []TargetMetricQuery{{Name: "a", Query: strings.Repeat("q", 2049)}}}, "query must be"},
		{"headers", &TargetMetricsConfig{URL: "http://p", Queries: []TargetMetricQuery{{Name: "a", Query: "b"}}, Headers: map[string]string{"a": "1", "b": "1", "c": "1", "d": "1", "e": "1", "f": "1", "g": "1", "h": "1", "i": "1", "j": "1", "k": "1", "l": "1", "m": "1", "n": "1", "o": "1", "p": "1", "q": "1", "r": "1", "s": "1", "t": "1", "u": "1"}}, "too many"},
	}
	for _, tc := range cases {
		cfg := base
		cfg.TargetMetrics = tc.cfg
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s err = %v, want %q", tc.name, err, tc.want)
		}
	}
	cfg := base
	cfg.TargetMetrics = &TargetMetricsConfig{URL: "http://p", Queries: make([]TargetMetricQuery, 51)}
	_ = cfg
}
