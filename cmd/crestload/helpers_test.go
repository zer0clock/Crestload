package main

import (
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"crestload/internal/api"
	"crestload/internal/health"
	"crestload/internal/model"
	"crestload/internal/store"
)

func TestCheckListen(t *testing.T) {
	cases := []struct {
		addr        string
		allowRemote bool
		wantErr     string
	}{
		{addr: "127.0.0.1:8089"},
		{addr: "localhost:8089"},
		{addr: "[::1]:8089"},
		{addr: "127.0.0.1:8089", allowRemote: true},
		{addr: "192.0.2.10:8089", allowRemote: true},
		{addr: ":8089", wantErr: "refusing to bind"},
		{addr: "0.0.0.0:8089", wantErr: "refusing to bind"},
		{addr: "[::]:8089", wantErr: "refusing to bind"},
		{addr: "192.0.2.10:8089", wantErr: "non-loopback"},
		{addr: "not-an-address", wantErr: "listen address:"},
	}
	for _, tc := range cases {
		t.Run(tc.addr, func(t *testing.T) {
			err := checkListen(tc.addr, tc.allowRemote)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("checkListen(%q, %v) = %v, want nil", tc.addr, tc.allowRemote, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("checkListen(%q, %v) = %v, want error containing %q", tc.addr, tc.allowRemote, err, tc.wantErr)
			}
		})
	}
}

func TestDetectType(t *testing.T) {
	cases := []struct {
		path    string
		want    model.ScriptType
		wantErr bool
	}{
		{path: "scenario.yaml", want: model.ScriptTypeYAML},
		{path: "scenario.YML", want: model.ScriptTypeYAML},
		{path: "scenario.json", want: model.ScriptTypeYAML},
		{path: "script.star", want: model.ScriptTypeStarlark},
		{path: "script.Starlark", want: model.ScriptTypeStarlark},
		{path: "scenario.txt", wantErr: true},
		{path: "noext", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			got, err := detectType(tc.path)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "cannot detect script type") {
					t.Fatalf("detectType(%q) error = %v, want detection error", tc.path, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("detectType(%q) = %q, %v; want %q", tc.path, got, err, tc.want)
			}
		})
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 10); got != "short" {
		t.Fatalf("truncate(short) = %q", got)
	}
	if got := truncate("exact", 5); got != "exact" {
		t.Fatalf("truncate(exact) = %q", got)
	}
	if got := truncate("abcdef", 3); got != "abc..." {
		t.Fatalf("truncate(long) = %q, want abc...", got)
	}
	if got := truncate("abc", 0); got != "..." {
		t.Fatalf("truncate(0) = %q, want ...", got)
	}
}

func TestApplyHostInfo(t *testing.T) {
	base := model.Environment{Hostname: "h", CPUModel: "old", MemoryTotalMB: 1, KernelVersion: "k", UptimeSeconds: 1}
	if got := applyHostInfo(base, model.HostInfo{}); !reflect.DeepEqual(got, base) {
		t.Fatalf("applyHostInfo(zero) = %+v, want unchanged %+v", got, base)
	}
	info := model.HostInfo{CPUModel: "new", MemoryTotalMB: 4096, KernelVersion: "kv", UptimeSeconds: 99}
	got := applyHostInfo(base, info)
	if got.CPUModel != "new" || got.MemoryTotalMB != 4096 || got.KernelVersion != "kv" || got.UptimeSeconds != 99 {
		t.Fatalf("applyHostInfo(full) = %+v, want overridden fields", got)
	}
	if got.Hostname != "h" {
		t.Fatalf("applyHostInfo must preserve Hostname, got %+v", got)
	}
}

func TestApplyStaticSystemInfo(t *testing.T) {
	got := applyStaticSystemInfo(api.SystemInfo{}, model.HostInfo{MemoryTotalMB: 8192, CPUModel: "cpu-x"})
	if got.MemoryMB != 8192 || got.CPUModel != "cpu-x" {
		t.Fatalf("applyStaticSystemInfo(zero) = %+v, want filled fields", got)
	}
	kept := api.SystemInfo{}
	kept.MemoryMB = 512
	kept.CPUModel = "kept"
	got2 := applyStaticSystemInfo(kept, model.HostInfo{MemoryTotalMB: 2048, CPUModel: "other"})
	if got2.MemoryMB != 512 || got2.CPUModel != "kept" {
		t.Fatalf("applyStaticSystemInfo(nonzero) = %+v, want preserved fields", got2)
	}
}

func TestHostEnvironmentNilHost(t *testing.T) {
	want := health.Environment()
	got := hostEnvironment(nil)
	// Environment() records a fresh StartedAt; compare the stable fields.
	got.StartedAt = want.StartedAt
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hostEnvironment(nil) = %+v, want %+v", got, want)
	}
}

func TestSystemInfoNilHost(t *testing.T) {
	env := health.Environment()
	info := systemInfo(nil)
	if info.Hostname != env.Hostname || info.OS != env.OS || info.Arch != env.Arch || info.CPUs != env.CPUs {
		t.Fatalf("systemInfo(nil) = %+v, want environment fields %+v", info, env)
	}
	if info.MemoryMB != uint64(env.MemoryTotalMB) {
		t.Fatalf("systemInfo(nil).MemoryMB = %d, want %d", info.MemoryMB, uint64(env.MemoryTotalMB))
	}
	if info.Defaults.Users != model.DefaultRunConfig().Users {
		t.Fatalf("systemInfo(nil).Defaults = %+v, want defaults", info.Defaults)
	}
}

func TestNewManagerNilHost(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr, err := newManager(st, log, nil)
	if err != nil {
		t.Fatalf("newManager(nil host): %v", err)
	}
	if mgr == nil || mgr.Active() != nil {
		t.Fatalf("newManager(nil host) = %v, want idle manager", mgr)
	}
}

func TestCompileScript(t *testing.T) {
	script := model.Script{Name: "t", Type: model.ScriptTypeYAML, Content: scenarioYAML("http://127.0.0.1:1")}
	rt, err := compileScript(script, model.DefaultRunConfig())
	if err != nil {
		t.Fatalf("compileScript(valid): %v", err)
	}
	if rt.BaseURL() != "http://127.0.0.1:1" {
		t.Fatalf("compiled BaseURL = %q", rt.BaseURL())
	}
	bad := model.Script{Name: "bad", Type: model.ScriptTypeYAML, Content: "flows: ["}
	if _, err := compileScript(bad, model.DefaultRunConfig()); err == nil {
		t.Fatal("compileScript(invalid) = nil error, want error")
	}
}
