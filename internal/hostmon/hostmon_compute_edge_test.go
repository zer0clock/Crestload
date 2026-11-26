package hostmon

import (
	"testing"
)

func TestClampHelpers(t *testing.T) {
	if got := clamp01(-0.25); got != 0 {
		t.Fatalf("clamp01(-0.25) = %v, want 0", got)
	}
	if got := clamp01(0.25); got != 0.25 {
		t.Fatalf("clamp01(0.25) = %v, want 0.25", got)
	}
	if got := clamp01(1.25); got != 1 {
		t.Fatalf("clamp01(1.25) = %v, want 1", got)
	}
	if got := clampRange(0.5, 1, 2); got != 1 {
		t.Fatalf("clampRange(below) = %v, want 1", got)
	}
	if got := clampRange(1.5, 1, 2); got != 1.5 {
		t.Fatalf("clampRange(inside) = %v, want 1.5", got)
	}
	if got := clampRange(3, 1, 2); got != 2 {
		t.Fatalf("clampRange(above) = %v, want 2", got)
	}
}

func TestComputeCPUSkipsCoreWithoutBaseline(t *testing.T) {
	previous := []rawCPUTimes{{Name: "cpu0", Idle: 1}}
	current := []rawCPUTimes{
		{Name: "cpu0", Idle: 1, User: 1},
		{Name: "cpu1", Idle: 10, User: 20},
	}
	cpu := computeCPU(previous, current, 1, true)
	if !cpu.Available {
		t.Fatal("computeCPU reported unavailable, want available for the baseline core")
	}
	if len(cpu.PerCore) != 1 || cpu.PerCore[0] != 1 {
		t.Fatalf("PerCore = %v, want [1] (cpu1 has no baseline and must be skipped)", cpu.PerCore)
	}
	if cpu.Total != 1 {
		t.Fatalf("Total = %v, want 1", cpu.Total)
	}
	if cpu.IOWait != 0 {
		t.Fatalf("IOWait = %v, want 0", cpu.IOWait)
	}
}

func TestComputeMemoryClampsUsedAboveTotal(t *testing.T) {
	memory := computeMemory(rawMemory{TotalBytes: 4 * mib, UsedBytes: 8 * mib, AvailableBytes: 1 * mib}, true)
	if !memory.Available {
		t.Fatal("computeMemory reported unavailable")
	}
	if memory.TotalMB != 4 || memory.UsedMB != 4 || memory.AvailableMB != 1 {
		t.Fatalf("memory = %+v, want total/used/available 4/4/1 MB", memory)
	}
	if memory.UsedPercent != 1 {
		t.Fatalf("UsedPercent = %v, want 1 when used exceeds total", memory.UsedPercent)
	}
}

func TestComputeSwapClampsUsedAboveTotal(t *testing.T) {
	swap := computeSwap(rawSwap{TotalBytes: 8 * mib, UsedBytes: 16 * mib}, true)
	if !swap.Available {
		t.Fatal("computeSwap reported unavailable")
	}
	if swap.TotalMB != 8 || swap.UsedMB != 8 {
		t.Fatalf("swap = %+v, want total/used 8/8 MB", swap)
	}
	if swap.UsedPercent != 1 {
		t.Fatalf("UsedPercent = %v, want 1 when used exceeds total", swap.UsedPercent)
	}

	// A readable host without a page file reports zeros but stays available.
	empty := computeSwap(rawSwap{}, true)
	if !empty.Available || empty.UsedPercent != 0 || empty.TotalMB != 0 {
		t.Fatalf("empty swap = %+v, want available with zero values", empty)
	}
}

func TestComputeDiskIOWithoutMatchingDevices(t *testing.T) {
	previous := diskIOMap([]rawDiskIO{{Name: "sda"}})
	current := []rawDiskIO{{Name: "sdb", ReadBytes: 100, WriteBytes: 100}}
	stats := computeDiskIO(previous, current, 1, true)
	if stats.Available {
		t.Fatalf("DiskIO = %+v, want unavailable when no device has a baseline", stats)
	}
	if len(stats.Devices) != 0 {
		t.Fatalf("Devices = %+v, want none", stats.Devices)
	}
}

func TestComputeNetIOWithoutMatchingInterfaces(t *testing.T) {
	previous := netIOMap([]rawNetIO{{Name: "eth0"}})
	current := []rawNetIO{{Name: "eth1", RecvBytes: 100}}
	stats := computeNetIO(previous, current, 1, true)
	if stats.Available {
		t.Fatalf("NetIO = %+v, want unavailable when no interface has a baseline", stats)
	}
	if len(stats.Interfaces) != 0 {
		t.Fatalf("Interfaces = %+v, want none", stats.Interfaces)
	}
}

func TestComputeDiskIOSortTieBreakAndTruncation(t *testing.T) {
	names := []string{"sdf", "sde", "sdd", "sdc", "sdb", "sda"}
	previous := make(map[string]rawDiskIO, len(names))
	for _, name := range names {
		previous[name] = rawDiskIO{Name: name}
	}
	current := make([]rawDiskIO, 0, len(names))
	for _, name := range names {
		current = append(current, rawDiskIO{
			Name:       name,
			ReadBytes:  1 * mib,
			WriteBytes: 1 * mib,
			ReadCount:  1,
			WriteCount: 1,
		})
	}
	stats := computeDiskIO(previous, current, 1, true)
	if !stats.Available {
		t.Fatal("computeDiskIO reported unavailable")
	}
	if stats.ReadMBps != 6 || stats.WriteMBps != 6 {
		t.Fatalf("aggregate read/write = %v/%v MBps, want 6/6", stats.ReadMBps, stats.WriteMBps)
	}
	want := []string{"sda", "sdb", "sdc", "sdd", "sde"}
	if len(stats.Devices) != len(want) {
		t.Fatalf("Devices = %+v, want %d entries", stats.Devices, len(want))
	}
	for index, name := range want {
		if stats.Devices[index].Device != name {
			t.Fatalf("Devices[%d] = %q, want %q (equal rates sort by name)", index, stats.Devices[index].Device, name)
		}
	}
}

func TestComputeNetIOSortsByTotalThroughput(t *testing.T) {
	previous := map[string]rawNetIO{
		"eth0": {Name: "eth0"},
		"eth1": {Name: "eth1"},
	}
	current := []rawNetIO{
		{Name: "eth0", RecvBytes: 1 * mib, RecvPackets: 1, SendPackets: 1},
		{Name: "eth1", RecvBytes: 3 * mib, RecvPackets: 1, SendPackets: 1},
	}
	stats := computeNetIO(previous, current, 1, true)
	if len(stats.Interfaces) != 2 {
		t.Fatalf("Interfaces = %+v, want 2 entries", stats.Interfaces)
	}
	if stats.Interfaces[0].Name != "eth1" || stats.Interfaces[1].Name != "eth0" {
		t.Fatalf("interface order = %q,%q, want eth1,eth0 (higher total throughput first)",
			stats.Interfaces[0].Name, stats.Interfaces[1].Name)
	}
}

func TestComputeNetIOSortTieBreakAndTruncation(t *testing.T) {
	names := []string{"eth5", "eth4", "eth3", "eth2", "eth1", "eth0"}
	previous := make(map[string]rawNetIO, len(names))
	for _, name := range names {
		previous[name] = rawNetIO{Name: name}
	}
	current := make([]rawNetIO, 0, len(names))
	for _, name := range names {
		current = append(current, rawNetIO{
			Name:        name,
			RecvBytes:   1 * mib,
			SendBytes:   1 * mib,
			RecvPackets: 1,
			SendPackets: 1,
		})
	}
	stats := computeNetIO(previous, current, 1, true)
	if !stats.Available {
		t.Fatal("computeNetIO reported unavailable")
	}
	if stats.RecvMBps != 6 || stats.SendMBps != 6 {
		t.Fatalf("aggregate recv/send = %v/%v MBps, want 6/6", stats.RecvMBps, stats.SendMBps)
	}
	want := []string{"eth0", "eth1", "eth2", "eth3", "eth4"}
	if len(stats.Interfaces) != len(want) {
		t.Fatalf("Interfaces = %+v, want %d entries", stats.Interfaces, len(want))
	}
	for index, name := range want {
		if stats.Interfaces[index].Name != name {
			t.Fatalf("Interfaces[%d] = %q, want %q (equal rates sort by name)", index, stats.Interfaces[index].Name, name)
		}
	}
}
