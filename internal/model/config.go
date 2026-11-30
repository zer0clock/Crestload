package model

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// DefaultHTTPOptions returns the baseline HTTP driver configuration.
func DefaultHTTPOptions() HTTPOptions {
	return HTTPOptions{
		TimeoutMS:        10000,
		ConnectTimeoutMS: 5000,
		FollowRedirects:  true,
	}
}

// DefaultRunConfig returns a runnable configuration with conservative defaults.
func DefaultRunConfig() RunConfig {
	return RunConfig{
		Users:           100,
		SpawnRate:       10,
		DurationSeconds: 60,
		HTTP:            DefaultHTTPOptions(),
	}
}

// Normalize fills zero values with defaults and derails unsafe connection
// settings. It must be called before Validate and before starting a run.
func (c *RunConfig) Normalize() {
	if c.Profile == nil {
		if c.Users == 0 {
			c.Users = 100
		}
		if c.SpawnRate == 0 {
			c.SpawnRate = 10
		}
	} else {
		c.Profile.Normalize()
	}
	if c.HTTP.TimeoutMS == 0 {
		c.HTTP.TimeoutMS = 10000
	}
	if c.HTTP.ConnectTimeoutMS == 0 {
		c.HTTP.ConnectTimeoutMS = 5000
	}
	if c.HTTP.MaxConnsPerHost == 0 {
		c.HTTP.MaxConnsPerHost = c.MaxConcurrentVUs()
		if c.HTTP.MaxConnsPerHost > 14000 {
			c.HTTP.MaxConnsPerHost = 14000
		}
	}
	if c.Variables == nil {
		c.Variables = map[string]string{}
	}
	c.WSBaseURL = strings.TrimRight(strings.TrimSpace(c.WSBaseURL), "/")
	if len(c.BaseURLs) > 0 {
		if c.BaseURL == "" {
			c.BaseURL = c.BaseURLs[0].URL
		}
		for i := range c.BaseURLs {
			c.BaseURLs[i].URL = strings.TrimRight(strings.TrimSpace(c.BaseURLs[i].URL), "/")
			if c.BaseURLs[i].Weight <= 0 {
				c.BaseURLs[i].Weight = 1
			}
		}
	}
	if c.Seed == 0 {
		c.Seed = time.Now().UnixNano()
	}
}

// MaxConcurrentVUs returns the VU budget used for connection-pool defaults.
func (c RunConfig) MaxConcurrentVUs() int {
	var n int
	if c.Profile == nil {
		n = c.Users
	} else if c.Profile.IsArrivalRate() {
		n = c.Profile.PreAllocatedVUs
	} else {
		n = int(c.Profile.MaxTarget())
	}
	if n < 1 {
		n = 1
	}
	return n
}

// Validate checks config invariants. Call Normalize first.
func (c RunConfig) Validate() error {
	if c.Profile != nil {
		if err := c.Profile.Validate(); err != nil {
			return fmt.Errorf("profile: %w", err)
		}
	} else {
		if c.Users < 1 || c.Users > 1_000_000 {
			return fmt.Errorf("users must be between 1 and 1000000")
		}
		if c.SpawnRate <= 0 || c.SpawnRate > 1_000_000 {
			return fmt.Errorf("spawn_rate must be between 0 and 1000000")
		}
		if c.DurationSeconds < 0 || c.DurationSeconds > 14400 {
			return fmt.Errorf("duration_seconds must be between 0 and 14400")
		}
	}
	if c.HTTP.TimeoutMS < 100 || c.HTTP.TimeoutMS > 300000 {
		return fmt.Errorf("http.timeout_ms must be between 100 and 300000")
	}
	if c.HTTP.ConnectTimeoutMS < 100 || c.HTTP.ConnectTimeoutMS > 300000 {
		return fmt.Errorf("http.connect_timeout_ms must be between 100 and 300000")
	}
	if c.HTTP.MaxConnsPerHost < 1 || c.HTTP.MaxConnsPerHost > 200000 {
		return fmt.Errorf("http.max_conns_per_host must be between 1 and 200000")
	}
	if c.ThinkTime != nil {
		if c.ThinkTime.MinMS < 0 || c.ThinkTime.MaxMS < c.ThinkTime.MinMS || c.ThinkTime.MaxMS > 600000 {
			return fmt.Errorf("think_time_ms must satisfy 0 <= min <= max <= 600000")
		}
	}
	if c.Name != "" && len(c.Name) > 120 {
		return fmt.Errorf("name is too long (max 120)")
	}
	if err := validateTargetMetrics(c.TargetMetrics); err != nil {
		return err
	}
	if err := validateBaseURL(c.BaseURL); err != nil {
		return err
	}
	if err := validateWSBaseURL(c.WSBaseURL); err != nil {
		return err
	}
	if len(c.BaseURLs) > 50 {
		return fmt.Errorf("too many base_urls (max 50)")
	}
	for i, target := range c.BaseURLs {
		if err := validateBaseURL(target.URL); err != nil {
			return fmt.Errorf("base_urls[%d]: %w", i, err)
		}
		if target.Weight < 0 || target.Weight > 1000000 {
			return fmt.Errorf("base_urls[%d].weight must be between 0 and 1000000", i)
		}
	}
	if c.HTTP.ProxyURL != "" {
		u, err := url.Parse(c.HTTP.ProxyURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("http.proxy_url must be a valid http(s) URL")
		}
	}
	if (c.HTTP.CertFile == "") != (c.HTTP.KeyFile == "") {
		return fmt.Errorf("http.cert_file and http.key_file must be set together")
	}
	if c.HTTP.DNSTTLMS < 0 || c.HTTP.DNSTTLMS > 3600_000 {
		return fmt.Errorf("http.dns_ttl_ms must be between 0 and 3600000")
	}
	if len(c.HTTP.HostHeader) > 256 {
		return fmt.Errorf("http.host_header is too long (max 256)")
	}
	if len(c.HTTP.Headers) > 100 {
		return fmt.Errorf("too many http.headers (max 100)")
	}
	for k, v := range c.HTTP.Headers {
		if k == "" || len(k) > 256 || len(v) > 8192 {
			return fmt.Errorf("invalid http header %q", k)
		}
	}
	if c.MaxIterations < 0 || c.MaxIterations > 1_000_000_000 {
		return fmt.Errorf("max_iterations must be between 0 and 1000000000")
	}
	if c.WarmupSeconds < 0 || c.WarmupSeconds > 14400 {
		return fmt.Errorf("warmup_seconds must be between 0 and 14400")
	}
	if c.WarmupSeconds > 0 {
		if total := c.Duration(); total > 0 && c.WarmupSeconds >= int(total.Seconds()) {
			return fmt.Errorf("warmup_seconds must be shorter than the run duration")
		}
	}
	if len(c.Thresholds) > MaxThresholds {
		return fmt.Errorf("too many thresholds (max %d)", MaxThresholds)
	}
	for i, threshold := range c.Thresholds {
		if err := threshold.Validate(); err != nil {
			return fmt.Errorf("thresholds[%d]: %w", i, err)
		}
	}
	if len(c.Variables) > 200 {
		return fmt.Errorf("too many variables (max 200)")
	}
	for k, v := range c.Variables {
		if k == "" || len(k) > 128 || len(v) > 4096 {
			return fmt.Errorf("invalid variable %q", k)
		}
	}
	return nil
}

func validateBaseURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("base_url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("base_url must use http or https")
	}
	if u.Host == "" {
		return fmt.Errorf("base_url must include a host")
	}
	return nil
}

// validateWSBaseURL accepts an empty value or a ws(s) origin. WebSocket paths
// belong to the endpoint URL, so a path/query/fragment in the base is rejected.
func validateWSBaseURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("ws_base_url: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return fmt.Errorf("ws_base_url must use ws or wss")
	}
	if u.Host == "" {
		return fmt.Errorf("ws_base_url must include a host")
	}
	if strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("ws_base_url must be an origin such as ws://host:8080 (no path, query or fragment)")
	}
	return nil
}

var sensitiveHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
	"x-api-key":           true,
	"x-auth-token":        true,
}

// Redacted returns a copy safe to persist and serve over the API.
func (c RunConfig) Redacted() RunConfig {
	out := c
	if len(c.HTTP.Headers) > 0 {
		out.HTTP.Headers = make(map[string]string, len(c.HTTP.Headers))
		for k, v := range c.HTTP.Headers {
			if sensitiveHeaders[strings.ToLower(k)] {
				out.HTTP.Headers[k] = "***"
			} else {
				out.HTTP.Headers[k] = v
			}
		}
	}
	return out
}

// Timeout returns the request timeout as a duration.
func (c RunConfig) Timeout() time.Duration {
	return time.Duration(c.HTTP.TimeoutMS) * time.Millisecond
}

// ConnectTimeout returns the dial timeout as a duration.
func (c RunConfig) ConnectTimeout() time.Duration {
	return time.Duration(c.HTTP.ConnectTimeoutMS) * time.Millisecond
}

// EffectiveProfile returns the configured profile, mapping the legacy
// users/spawn_rate/duration shorthand when none was supplied.
func (c RunConfig) EffectiveProfile() LoadProfile {
	if c.Profile != nil {
		return *c.Profile
	}
	return LegacyProfile(c.Users, c.SpawnRate, c.DurationSeconds)
}

// Duration returns the configured run duration (0 means until stopped).
func (c RunConfig) Duration() time.Duration {
	if c.Profile == nil {
		return time.Duration(c.DurationSeconds) * time.Second
	}
	return c.Profile.TotalDuration()
}

// validateTargetMetrics checks the optional Prometheus sampling config.
func validateTargetMetrics(cfg *TargetMetricsConfig) error {
	if cfg == nil {
		return nil
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.URL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("target_metrics.url must be a valid http(s) URL")
	}
	if interval := cfg.IntervalSeconds; interval < 0 || interval > 3600 {
		return fmt.Errorf("target_metrics.interval_seconds must be between 0 and 3600")
	}
	if timeout := cfg.TimeoutMS; timeout < 0 || timeout > 60000 {
		return fmt.Errorf("target_metrics.timeout_ms must be between 0 and 60000")
	}
	if len(cfg.Queries) == 0 || len(cfg.Queries) > 50 {
		return fmt.Errorf("target_metrics.queries must contain between 1 and 50 entries")
	}
	names := make(map[string]bool, len(cfg.Queries))
	for i, query := range cfg.Queries {
		name := strings.TrimSpace(query.Name)
		if name == "" || len(name) > 64 {
			return fmt.Errorf("target_metrics.queries[%d].name must be between 1 and 64 characters", i)
		}
		if names[name] {
			return fmt.Errorf("target_metrics.queries[%d].name %q is duplicated", i, name)
		}
		names[name] = true
		if strings.TrimSpace(query.Query) == "" || len(query.Query) > 2048 {
			return fmt.Errorf("target_metrics.queries[%d].query must be between 1 and 2048 characters", i)
		}
	}
	if len(cfg.Headers) > 20 {
		return fmt.Errorf("target_metrics.headers has too many entries (max 20)")
	}
	return nil
}
