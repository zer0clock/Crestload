package hostmon

import (
	"errors"
	"runtime"
	"testing"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
)

func TestReadStaticHostInfoUptimeFallback(t *testing.T) {
	swapHook(t, &readOSHostname, func() (string, error) { return "", errors.New("hostname failed") })
	swapHook(t, &readHostInfo, func() (*host.InfoStat, error) { return nil, errors.New("host info failed") })
	swapHook(t, &readHostUptime, func() (uint64, error) { return 4242, nil })
	swapHook(t, &readCPUInfo, func() ([]cpu.InfoStat, error) { return nil, errors.New("cpu info failed") })
	swapHook(t, &readStaticMemory, func() (*mem.VirtualMemoryStat, error) {
		return nil, errors.New("memory failed")
	})

	info := readStaticHostInfo()
	if info.Hostname != "" || info.KernelVersion != "" || info.CPUModel != "" || info.MemoryTotalMB != 0 {
		t.Fatalf("info = %+v, want empty optional fields", info)
	}
	if info.OS != runtime.GOOS || info.Arch != runtime.GOARCH || info.CPUCores != runtime.NumCPU() {
		t.Fatalf("info platform = %+v, want %q/%q/%d", info, runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
	}
	if info.UptimeSeconds != 4242 {
		t.Fatalf("UptimeSeconds = %d, want 4242 from the uptime fallback", info.UptimeSeconds)
	}
}

func TestReadStaticHostInfoFull(t *testing.T) {
	swapHook(t, &readOSHostname, func() (string, error) { return "local-name", nil })
	swapHook(t, &readHostInfo, func() (*host.InfoStat, error) {
		return &host.InfoStat{Hostname: "remote-name", KernelVersion: "10.0.26100", Uptime: 99}, nil
	})
	swapHook(t, &readHostUptime, func() (uint64, error) {
		t.Fatal("host uptime must not be read when host.Info succeeds")
		return 0, nil
	})
	swapHook(t, &readCPUInfo, func() ([]cpu.InfoStat, error) {
		return []cpu.InfoStat{{ModelName: "Test CPU"}}, nil
	})
	swapHook(t, &readStaticMemory, func() (*mem.VirtualMemoryStat, error) {
		return &mem.VirtualMemoryStat{Total: 16 * 1024 * mib}, nil
	})

	info := readStaticHostInfo()
	if info.Hostname != "remote-name" || info.KernelVersion != "10.0.26100" || info.UptimeSeconds != 99 {
		t.Fatalf("info = %+v, want host.Info values", info)
	}
	if info.CPUModel != "Test CPU" {
		t.Fatalf("CPUModel = %q, want Test CPU", info.CPUModel)
	}
	if info.MemoryTotalMB != 16*1024 {
		t.Fatalf("MemoryTotalMB = %v, want %d", info.MemoryTotalMB, 16*1024)
	}
}

func TestReadStaticHostInfoNilHostInfo(t *testing.T) {
	swapHook(t, &readOSHostname, func() (string, error) { return "local-name", nil })
	swapHook(t, &readHostInfo, func() (*host.InfoStat, error) { return nil, nil })
	swapHook(t, &readHostUptime, func() (uint64, error) { return 7, nil })
	swapHook(t, &readCPUInfo, func() ([]cpu.InfoStat, error) { return nil, nil })
	swapHook(t, &readStaticMemory, func() (*mem.VirtualMemoryStat, error) { return nil, nil })

	info := readStaticHostInfo()
	if info.Hostname != "local-name" {
		t.Fatalf("Hostname = %q, want local-name", info.Hostname)
	}
	if info.UptimeSeconds != 7 {
		t.Fatalf("UptimeSeconds = %d, want 7", info.UptimeSeconds)
	}
	if info.CPUModel != "" || info.MemoryTotalMB != 0 {
		t.Fatalf("info = %+v, want empty cpu/memory", info)
	}
}
