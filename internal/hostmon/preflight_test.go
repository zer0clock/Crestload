package hostmon

import (
	"errors"
	"strings"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"crestload/internal/model"
)

func withPreflightHooks(
	t *testing.T,
	usage func(string) (*disk.UsageStat, error),
	virtualMemory func() (*mem.VirtualMemoryStat, error),
) {
	t.Helper()
	previousUsage := readPreflightDiskUsage
	previousMemory := readPreflightVirtualMemory
	if usage != nil {
		readPreflightDiskUsage = usage
	}
	if virtualMemory != nil {
		readPreflightVirtualMemory = virtualMemory
	}
	t.Cleanup(func() {
		readPreflightDiskUsage = previousUsage
		readPreflightVirtualMemory = previousMemory
	})
}

func healthyMemory() (*mem.VirtualMemoryStat, error) {
	return &mem.VirtualMemoryStat{Total: 16 * 1024 * mib, Available: 8 * 1024 * mib}, nil
}

func findPreflightWarning(warnings []model.PreflightWarning, code string) *model.PreflightWarning {
	for index := range warnings {
		if warnings[index].Code == code {
			return &warnings[index]
		}
	}
	return nil
}

func TestPreflightHealthyHost(t *testing.T) {
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 100 * 1024 * mib, Free: 50 * 1024 * mib}, nil
	}, healthyMemory)
	warnings := Preflight("/data/crestload")
	if len(warnings) != 0 {
		t.Fatalf("healthy preflight warnings = %+v, want none", warnings)
	}
	if warnings == nil {
		t.Fatalf("Preflight returned a nil slice")
	}
}

func TestPreflightDataDiskLowPercent(t *testing.T) {
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 100 * 1024 * mib, Free: 5 * 1024 * mib}, nil
	}, healthyMemory)
	warnings := Preflight("/data/crestload")
	warning := findPreflightWarning(warnings, "data_disk_low_space")
	if warning == nil {
		t.Fatalf("missing data_disk_low_space warning: %+v", warnings)
	}
	if warning.Level != "warn" {
		t.Fatalf("level = %q, want warn", warning.Level)
	}
	if !strings.Contains(warning.Message, "10") {
		t.Fatalf("message %q should mention the 10%% floor", warning.Message)
	}
}

func TestPreflightDataDiskLowAbsoluteSpace(t *testing.T) {
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		// 40% free but only 4 GiB left: still below the 5 GiB floor.
		return &disk.UsageStat{Total: 10 * 1024 * mib, Free: 4 * 1024 * mib}, nil
	}, healthyMemory)
	warnings := Preflight("/data/crestload")
	if findPreflightWarning(warnings, "data_disk_low_space") == nil {
		t.Fatalf("missing data_disk_low_space warning: %+v", warnings)
	}
}

func TestPreflightLowAvailableMemory(t *testing.T) {
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 100 * 1024 * mib, Free: 50 * 1024 * mib}, nil
	}, func() (*mem.VirtualMemoryStat, error) {
		return &mem.VirtualMemoryStat{Total: 16 * 1024 * mib, Available: 512 * mib}, nil
	})
	warnings := Preflight("/data/crestload")
	warning := findPreflightWarning(warnings, "memory_low")
	if warning == nil {
		t.Fatalf("missing memory_low warning: %+v", warnings)
	}
	if warning.Level != "warn" {
		t.Fatalf("level = %q, want warn", warning.Level)
	}
}

func TestPreflightReadFailuresAreSilent(t *testing.T) {
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		return nil, errors.New("disk unavailable")
	}, func() (*mem.VirtualMemoryStat, error) {
		return nil, errors.New("memory unavailable")
	})
	warnings := Preflight("/data/crestload")
	if len(warnings) != 0 {
		t.Fatalf("read failures produced warnings: %+v", warnings)
	}
}

func TestPreflightEmptyDataDirSkipsDisk(t *testing.T) {
	usageCalled := false
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		usageCalled = true
		return &disk.UsageStat{Total: 100 * 1024 * mib, Free: mib}, nil
	}, healthyMemory)
	if warnings := Preflight(""); len(warnings) != 0 {
		t.Fatalf("empty data dir warnings = %+v", warnings)
	}
	if usageCalled {
		t.Fatalf("disk usage was read without a data directory")
	}
}

func TestPreflightZeroTotalIsIgnored(t *testing.T) {
	withPreflightHooks(t, func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 0, Free: 0}, nil
	}, func() (*mem.VirtualMemoryStat, error) {
		return &mem.VirtualMemoryStat{Total: 0, Available: 0}, nil
	})
	if warnings := Preflight("/data/crestload"); len(warnings) != 0 {
		t.Fatalf("zero-total readings produced warnings: %+v", warnings)
	}
}
