package health

import (
	"runtime"
	"testing"
	"time"

	"crestload/internal/version"
)

func TestEnvironment(t *testing.T) {
	before := time.Now()
	environment := Environment()
	after := time.Now()

	if environment.Hostname == "" {
		t.Fatal("Hostname is empty")
	}
	if environment.OS != runtime.GOOS {
		t.Fatalf("OS = %q, want %q", environment.OS, runtime.GOOS)
	}
	if environment.Arch != runtime.GOARCH {
		t.Fatalf("Arch = %q, want %q", environment.Arch, runtime.GOARCH)
	}
	if environment.CPUs != runtime.NumCPU() {
		t.Fatalf("CPUs = %d, want %d", environment.CPUs, runtime.NumCPU())
	}
	if environment.GoVersion != version.GoVersion() {
		t.Fatalf("GoVersion = %q, want %q", environment.GoVersion, version.GoVersion())
	}
	if environment.CrestloadVersion != version.Version {
		t.Fatalf("CrestloadVersion = %q, want %q", environment.CrestloadVersion, version.Version)
	}
	if environment.StartedAt.Before(before) || environment.StartedAt.After(after) {
		t.Fatalf("StartedAt = %v, outside [%v, %v]", environment.StartedAt, before, after)
	}
	if environment.Limits == nil {
		t.Fatal("Limits is nil")
	}
	if _, ok := environment.Limits["dynamic_ports"]; !ok {
		t.Fatalf("Limits missing dynamic_ports: %v", environment.Limits)
	}
	if _, ok := environment.Limits["max_open_files"]; !ok {
		t.Fatalf("Limits missing max_open_files: %v", environment.Limits)
	}
}
