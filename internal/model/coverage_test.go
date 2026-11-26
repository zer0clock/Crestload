package model

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDefaultOptionsAndConfig(t *testing.T) {
	httpOpts := DefaultHTTPOptions()
	if httpOpts.TimeoutMS != 10000 || httpOpts.ConnectTimeoutMS != 5000 {
		t.Fatalf("default http options = %+v", httpOpts)
	}
	if !httpOpts.FollowRedirects {
		t.Fatalf("default http options must follow redirects: %+v", httpOpts)
	}
	cfg := DefaultRunConfig()
	if cfg.Users != 100 || cfg.SpawnRate != 10 || cfg.DurationSeconds != 60 {
		t.Fatalf("default run config = %+v", cfg)
	}
	if cfg.HTTP.TimeoutMS != httpOpts.TimeoutMS || cfg.HTTP.ConnectTimeoutMS != httpOpts.ConnectTimeoutMS || cfg.HTTP.FollowRedirects != httpOpts.FollowRedirects {
		t.Fatalf("default run config http = %+v, want %+v", cfg.HTTP, httpOpts)
	}
}

func TestValidateBoundaries(t *testing.T) {
	valid := func() RunConfig {
		cfg := DefaultRunConfig()
		cfg.Normalize()
		return cfg
	}
	// A fully populated but valid config must pass.
	good := valid()
	good.BaseURL = "https://example.com/api"
	good.HTTP.MaxConnsPerHost = 10
	good.HTTP.Headers = map[string]string{"X-Trace": "abc"}
	good.Variables = map[string]string{"env": "test"}
	good.ThinkTime = &WaitMS{MinMS: 0, MaxMS: 600000}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*RunConfig)
		want   string
	}{
		{"users too many", func(c *RunConfig) { c.Users = 1_000_001 }, "users must be"},
		{"spawn rate too many", func(c *RunConfig) { c.SpawnRate = 1_000_001 }, "spawn_rate must be"},
		{"duration too long", func(c *RunConfig) { c.DurationSeconds = 14401 }, "duration_seconds must be"},
		{"timeout too long", func(c *RunConfig) { c.HTTP.TimeoutMS = 300001 }, "http.timeout_ms must be"},
		{"connect timeout too long", func(c *RunConfig) { c.HTTP.ConnectTimeoutMS = 300001 }, "http.connect_timeout_ms must be"},
		{"max conns too low", func(c *RunConfig) { c.HTTP.MaxConnsPerHost = 0 }, "http.max_conns_per_host must be"},
		{"think time negative", func(c *RunConfig) { c.ThinkTime = &WaitMS{MinMS: -1, MaxMS: 10} }, "think_time_ms must satisfy"},
		{"think time too long", func(c *RunConfig) { c.ThinkTime = &WaitMS{MinMS: 10, MaxMS: 600001} }, "think_time_ms must satisfy"},
		{"too many headers", func(c *RunConfig) {
			c.HTTP.Headers = map[string]string{}
			for i := 0; i <= 100; i++ {
				c.HTTP.Headers[string(rune('a'+i%26))+string(rune('a'+i/26))] = "v"
			}
		}, "too many http.headers"},
		{"empty header name", func(c *RunConfig) { c.HTTP.Headers = map[string]string{"": "v"} }, "invalid http header"},
		{"long header name", func(c *RunConfig) { c.HTTP.Headers = map[string]string{strings.Repeat("h", 257): "v"} }, "invalid http header"},
		{"long header value", func(c *RunConfig) { c.HTTP.Headers = map[string]string{"X": strings.Repeat("v", 8193)} }, "invalid http header"},
		{"too many variables", func(c *RunConfig) {
			c.Variables = map[string]string{}
			for i := 0; i <= 200; i++ {
				c.Variables[string(rune('a'+i%26))+string(rune('a'+i/26))] = "v"
			}
		}, "too many variables"},
		{"empty variable name", func(c *RunConfig) { c.Variables = map[string]string{"": "v"} }, "invalid variable"},
		{"long variable name", func(c *RunConfig) { c.Variables = map[string]string{strings.Repeat("k", 129): "v"} }, "invalid variable"},
		{"long variable value", func(c *RunConfig) { c.Variables = map[string]string{"k": strings.Repeat("v", 4097)} }, "invalid variable"},
		{"bad base url", func(c *RunConfig) { c.BaseURL = "http://[::1" }, "base_url:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("config should be invalid: %+v", cfg)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestValidateBaseURL(t *testing.T) {
	if err := validateBaseURL(""); err != nil {
		t.Fatalf("empty base url: %v", err)
	}
	if err := validateBaseURL("http://localhost:8080"); err != nil {
		t.Fatalf("http base url: %v", err)
	}
	if err := validateBaseURL("https://example.com/"); err != nil {
		t.Fatalf("https base url: %v", err)
	}
	if err := validateBaseURL("ftp://example.com"); err == nil || !strings.Contains(err.Error(), "http or https") {
		t.Fatalf("ftp base url err = %v", err)
	}
	if err := validateBaseURL("http://"); err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("hostless base url err = %v", err)
	}
	// An unparseable URL must surface the url.Parse error.
	if _, err := url.Parse("http://[::1"); err == nil {
		t.Fatal("test fixture must be unparseable")
	}
	if err := validateBaseURL("http://[::1"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("unparseable base url err = %v", err)
	}
}

func TestSystemSnapshotToPoint(t *testing.T) {
	snap := SystemSnapshot{
		CPU:      SystemCPU{Total: 0.25},
		Memory:   SystemMemory{UsedPercent: 0.5},
		Swap:     SystemSwap{UsedPercent: 0.1},
		DiskIO:   DiskIOStats{ReadMBps: 1.5, WriteMBps: 2.5, ReadIOPS: 3.5, WriteIOPS: 4.5},
		NetIO:    NetIOStats{RecvMBps: 5.5, SendMBps: 6.5},
		DataDisk: DiskUsage{UsedPercent: 0.75},
		Process:  ProcessStats{RSSMB: 512, HeapMB: 128, Goroutines: 42},
	}
	point := snap.ToPoint(1700000000)
	want := SystemPoint{
		T:                   1700000000,
		SystemCPU:           0.25,
		MemoryUsedPercent:   0.5,
		SwapUsedPercent:     0.1,
		DiskReadMBps:        1.5,
		DiskWriteMBps:       2.5,
		DiskReadIOPS:        3.5,
		DiskWriteIOPS:       4.5,
		NetRecvMBps:         5.5,
		NetSendMBps:         6.5,
		DataDiskUsedPercent: 0.75,
		ProcessRSSMB:        512,
		ProcessHeapMB:       128,
		Goroutines:          42,
	}
	if point != want {
		t.Fatalf("ToPoint = %+v, want %+v", point, want)
	}
	if zero := (SystemSnapshot{}).ToPoint(0); zero.T != 0 || zero.SystemCPU != 0 {
		t.Fatalf("zero ToPoint = %+v", zero)
	}
}

func TestScriptMetaDropsContent(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	script := Script{
		ID: "scr_1", Name: "demo", Type: ScriptTypeStarlark, Content: "def x(): pass",
		Hash: "sha256:abc", Size: 13, CreatedAt: now, UpdatedAt: now.Add(time.Minute),
	}
	meta := script.Meta()
	want := ScriptMeta{ID: script.ID, Name: script.Name, Type: script.Type, Hash: script.Hash, Size: script.Size, CreatedAt: script.CreatedAt, UpdatedAt: script.UpdatedAt}
	if meta != want {
		t.Fatalf("Meta = %+v, want %+v", meta, want)
	}
}
