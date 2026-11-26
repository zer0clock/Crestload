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
	if c.Users == 0 {
		c.Users = 100
	}
	if c.SpawnRate == 0 {
		c.SpawnRate = 10
	}
	if c.HTTP.TimeoutMS == 0 {
		c.HTTP.TimeoutMS = 10000
	}
	if c.HTTP.ConnectTimeoutMS == 0 {
		c.HTTP.ConnectTimeoutMS = 5000
	}
	if c.HTTP.MaxConnsPerHost == 0 {
		c.HTTP.MaxConnsPerHost = c.Users
		if c.HTTP.MaxConnsPerHost > 14000 {
			c.HTTP.MaxConnsPerHost = 14000
		}
	}
	if c.Variables == nil {
		c.Variables = map[string]string{}
	}
	if c.Seed == 0 {
		c.Seed = time.Now().UnixNano()
	}
}

// Validate checks config invariants. Call Normalize first.
func (c RunConfig) Validate() error {
	if c.Users < 1 || c.Users > 1_000_000 {
		return fmt.Errorf("users must be between 1 and 1000000")
	}
	if c.SpawnRate <= 0 || c.SpawnRate > 1_000_000 {
		return fmt.Errorf("spawn_rate must be between 0 and 1000000")
	}
	if c.DurationSeconds < 0 || c.DurationSeconds > 14400 {
		return fmt.Errorf("duration_seconds must be between 0 and 14400")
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
	if err := validateBaseURL(c.BaseURL); err != nil {
		return err
	}
	if len(c.HTTP.Headers) > 100 {
		return fmt.Errorf("too many http.headers (max 100)")
	}
	for k, v := range c.HTTP.Headers {
		if k == "" || len(k) > 256 || len(v) > 8192 {
			return fmt.Errorf("invalid http header %q", k)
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

// Duration returns the configured run duration (0 means until stopped).
func (c RunConfig) Duration() time.Duration {
	return time.Duration(c.DurationSeconds) * time.Second
}
