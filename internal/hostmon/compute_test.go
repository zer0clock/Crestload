package hostmon

import (
	"testing"
)

func TestComputeCPUFromBaselineDelta(t *testing.T) {
	previous := []rawCPUTimes{
		{Name: "cpu0", User: 10, Idle: 10},
		{Name: "cpu1", User: 10, Idle: 10},
	}
	current := []rawCPUTimes{
		{Name: "cpu0", User: 10.5, Idle: 10.5}, // 0.5 busy
		{Name: "cpu1", User: 11.0, Idle: 10.0}, // 1.0 busy
	}
	reading := computeCPU(previous, current, 1, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.Total, 0.75, "Total")
	if len(reading.PerCore) != 2 {
		t.Fatalf("PerCore len = %d, want 2", len(reading.PerCore))
	}
	requireClose(t, reading.PerCore[0], 0.5, "PerCore[0]")
	requireClose(t, reading.PerCore[1], 1.0, "PerCore[1]")
	requireClose(t, reading.IOWait, 0, "IOWait")
}

func TestComputeCPUIOWait(t *testing.T) {
	previous := []rawCPUTimes{{Name: "cpu0", User: 5, Idle: 5, Iowait: 0}}
	current := []rawCPUTimes{{Name: "cpu0", User: 5.5, Idle: 5.25, Iowait: 0.25}}
	reading := computeCPU(previous, current, 1, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	// total delta 1s, idle delta 0.25, iowait 0.25 -> busy 0.5
	requireClose(t, reading.Total, 0.5, "Total")
	requireClose(t, reading.IOWait, 0.25, "IOWait")
	requireClose(t, reading.PerCore[0], 0.5, "PerCore[0]")
}

func TestComputeCPURequiresBaseline(t *testing.T) {
	current := []rawCPUTimes{{Name: "cpu0", User: 10, Idle: 10}}
	if reading := computeCPU(nil, current, 1, false); reading.Available {
		t.Fatalf("first sample Available = true, want false")
	}
	if reading := computeCPU(nil, current, 0, true); reading.Available {
		t.Fatalf("zero elapsed Available = true, want false")
	}
	if reading := computeCPU(nil, nil, 1, true); reading.Available {
		t.Fatalf("missing counters Available = true, want false")
	}
}

func TestComputeCPUResetCountersClampToZero(t *testing.T) {
	previous := []rawCPUTimes{{Name: "cpu0", User: 100, Idle: 100}}
	current := []rawCPUTimes{{Name: "cpu0", User: 1, Idle: 1}}
	reading := computeCPU(previous, current, 1, true)
	if reading.Available {
		t.Fatalf("counter reset Available = true, want false")
	}
}

func TestComputeCPUPartialResetKeepsOtherCores(t *testing.T) {
	previous := []rawCPUTimes{
		{Name: "cpu0", User: 10, Idle: 10},
		{Name: "cpu1", User: 100, Idle: 100},
	}
	current := []rawCPUTimes{
		{Name: "cpu0", User: 10.5, Idle: 10.5},
		{Name: "cpu1", User: 1, Idle: 1}, // reset
	}
	reading := computeCPU(previous, current, 1, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.Total, 0.5, "Total")
	requireClose(t, reading.PerCore[0], 0.5, "PerCore[0]")
	requireClose(t, reading.PerCore[1], 0, "PerCore[1]")
}

func TestComputeMemory(t *testing.T) {
	const mib = 1024 * 1024
	reading := computeMemory(rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib, AvailableBytes: 384 * mib}, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.TotalMB, 1024, "TotalMB")
	requireClose(t, reading.UsedMB, 512, "UsedMB")
	requireClose(t, reading.AvailableMB, 384, "AvailableMB")
	requireClose(t, reading.UsedPercent, 0.5, "UsedPercent")

	if reading := computeMemory(rawMemory{}, false); reading.Available {
		t.Fatalf("failed read Available = true, want false")
	}
	if reading := computeMemory(rawMemory{UsedBytes: 10}, true); reading.Available {
		t.Fatalf("zero total Available = true, want false")
	}
}

func TestComputeSwap(t *testing.T) {
	const mib = 1024 * 1024
	reading := computeSwap(rawSwap{TotalBytes: 2 * 1024 * mib, UsedBytes: 512 * mib}, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.TotalMB, 2048, "TotalMB")
	requireClose(t, reading.UsedMB, 512, "UsedMB")
	requireClose(t, reading.UsedPercent, 0.25, "UsedPercent")

	empty := computeSwap(rawSwap{}, true)
	if !empty.Available {
		t.Fatalf("no swap Available = false, want true")
	}
	requireClose(t, empty.UsedPercent, 0, "no swap UsedPercent")
	if failed := computeSwap(rawSwap{TotalBytes: 1}, false); failed.Available {
		t.Fatalf("failed read Available = true, want false")
	}
}

func TestComputeLoad(t *testing.T) {
	reading := computeLoad(rawLoad{Load1: 1.5, Load5: 1.0, Load15: 0.5}, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.Load1, 1.5, "Load1")
	if failed := computeLoad(rawLoad{Load1: 3}, false); failed.Available {
		t.Fatalf("failed read Available = true, want false")
	}
}

func TestComputeDiskUsage(t *testing.T) {
	const mib = 1024 * 1024
	reading := diskUsageFromRaw("C:", "NTFS", rawUsage{TotalBytes: 100 * mib, UsedBytes: 50 * mib, FreeBytes: 50 * mib})
	if reading.Mount != "C:" || reading.FS != "NTFS" {
		t.Fatalf("unexpected identity: %+v", reading)
	}
	requireClose(t, reading.TotalMB, 100, "TotalMB")
	requireClose(t, reading.FreeMB, 50, "FreeMB")
	requireClose(t, reading.UsedPercent, 0.5, "UsedPercent")

	// Used counter larger than total is clamped instead of producing >100%.
	clamped := diskUsageFromRaw("C:", "NTFS", rawUsage{TotalBytes: 10 * mib, UsedBytes: 20 * mib})
	requireClose(t, clamped.UsedPercent, 1, "clamped UsedPercent")
}

func TestComputeDiskIOFromDelta(t *testing.T) {
	const mib = 1024 * 1024
	previous := map[string]rawDiskIO{
		"sda": {Name: "sda", ReadBytes: 10 * mib, WriteBytes: 20 * mib, ReadCount: 10, WriteCount: 20},
	}
	current := []rawDiskIO{
		{Name: "sda", ReadBytes: 12 * mib, WriteBytes: 21 * mib, ReadCount: 110, WriteCount: 70},
	}
	reading := computeDiskIO(previous, current, 1, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.ReadMBps, 2, "ReadMBps")
	requireClose(t, reading.WriteMBps, 1, "WriteMBps")
	requireClose(t, reading.ReadIOPS, 100, "ReadIOPS")
	requireClose(t, reading.WriteIOPS, 50, "WriteIOPS")
	if len(reading.Devices) != 1 {
		t.Fatalf("Devices len = %d, want 1", len(reading.Devices))
	}
	requireClose(t, reading.Devices[0].ReadMBps, 2, "device ReadMBps")
}

func TestComputeDiskIORequiresBaselineAndToleratesReset(t *testing.T) {
	const mib = 1024 * 1024
	current := []rawDiskIO{{Name: "sda", ReadBytes: 5 * mib}}
	if reading := computeDiskIO(nil, current, 1, false); reading.Available {
		t.Fatalf("first sample Available = true, want false")
	}
	previous := map[string]rawDiskIO{"sda": {Name: "sda", ReadBytes: 10 * mib, WriteBytes: 10 * mib}}
	reset := []rawDiskIO{{Name: "sda", ReadBytes: 1 * mib, WriteBytes: 1 * mib}}
	reading := computeDiskIO(previous, reset, 1, true)
	if !reading.Available {
		t.Fatalf("reset Available = false, want true")
	}
	requireClose(t, reading.ReadMBps, 0, "reset ReadMBps")
	requireClose(t, reading.WriteMBps, 0, "reset WriteMBps")
	if len(reading.Devices) != 0 {
		t.Fatalf("reset Devices = %+v, want none", reading.Devices)
	}
}

func TestComputeDiskIOTopDevices(t *testing.T) {
	previous := map[string]rawDiskIO{}
	current := make([]rawDiskIO, 0, 6)
	for index := 0; index < 6; index++ {
		name := string(rune('a' + index))
		readBytes := uint64((6 - index) * 1024 * 1024)
		previous[name] = rawDiskIO{Name: name}
		current = append(current, rawDiskIO{Name: name, ReadBytes: readBytes})
	}
	reading := computeDiskIO(previous, current, 1, true)
	if len(reading.Devices) != topDeviceCount {
		t.Fatalf("Devices len = %d, want %d", len(reading.Devices), topDeviceCount)
	}
	for index := 1; index < len(reading.Devices); index++ {
		previousMBps := reading.Devices[index-1].ReadMBps
		if reading.Devices[index].ReadMBps > previousMBps {
			t.Fatalf("devices not sorted descending: %+v", reading.Devices)
		}
	}
	if reading.Devices[0].Device != "a" {
		t.Fatalf("top device = %q, want a", reading.Devices[0].Device)
	}
}

func TestComputeNetIOFromDelta(t *testing.T) {
	const mib = 1024 * 1024
	previous := map[string]rawNetIO{
		"eth0": {Name: "eth0", RecvBytes: 10 * mib, SendBytes: 10 * mib, RecvPackets: 1000, SendPackets: 1000},
	}
	current := []rawNetIO{
		{Name: "eth0", RecvBytes: 12 * mib, SendBytes: 11 * mib, RecvPackets: 1100, SendPackets: 1050},
	}
	reading := computeNetIO(previous, current, 1, true)
	if !reading.Available {
		t.Fatalf("Available = false, want true")
	}
	requireClose(t, reading.RecvMBps, 2, "RecvMBps")
	requireClose(t, reading.SendMBps, 1, "SendMBps")
	requireClose(t, reading.RecvPPS, 100, "RecvPPS")
	requireClose(t, reading.SendPPS, 50, "SendPPS")
	if len(reading.Interfaces) != 1 {
		t.Fatalf("Interfaces len = %d, want 1", len(reading.Interfaces))
	}
	requireClose(t, reading.Interfaces[0].RecvMBps, 2, "interface RecvMBps")
}

func TestComputeNetIONoBaselineAndReset(t *testing.T) {
	current := []rawNetIO{{Name: "eth0", RecvBytes: 5}}
	if reading := computeNetIO(nil, current, 1, false); reading.Available {
		t.Fatalf("first sample Available = true, want false")
	}
	previous := map[string]rawNetIO{"eth0": {Name: "eth0", RecvBytes: 100, SendBytes: 100, RecvPackets: 100, SendPackets: 100}}
	reset := []rawNetIO{{Name: "eth0", RecvBytes: 1, SendBytes: 1, RecvPackets: 1, SendPackets: 1}}
	reading := computeNetIO(previous, reset, 1, true)
	if !reading.Available {
		t.Fatalf("reset Available = false, want true")
	}
	requireClose(t, reading.RecvMBps, 0, "reset RecvMBps")
	requireClose(t, reading.RecvPPS, 0, "reset RecvPPS")
}
