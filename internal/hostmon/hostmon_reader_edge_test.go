package hostmon

import (
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	gprocess "github.com/shirou/gopsutil/v4/process"
)

// swapHook replaces one package-level platform hook for the duration of a test.
func swapHook[T any](t *testing.T, target *T, replacement T) {
	t.Helper()
	original := *target
	*target = replacement
	t.Cleanup(func() { *target = original })
}

func TestPlatformReaderCPU(t *testing.T) {
	swapHook(t, &readCPUTimes, func(percpu bool) ([]cpu.TimesStat, error) {
		if !percpu {
			t.Fatal("readCPUTimes called with percpu=false")
		}
		return nil, errors.New("cpu read failed")
	})
	if stats, ok := (platformReader{}).CPU(); ok || stats != nil {
		t.Fatalf("CPU() = %v/%v, want nil/false on a failed read", stats, ok)
	}

	swapHook(t, &readCPUTimes, func(bool) ([]cpu.TimesStat, error) { return nil, nil })
	if _, ok := (platformReader{}).CPU(); ok {
		t.Fatal("CPU() reported empty stats as available")
	}

	swapHook(t, &readCPUTimes, func(bool) ([]cpu.TimesStat, error) {
		return []cpu.TimesStat{{
			CPU: "cpu0", User: 1, System: 2, Idle: 3, Nice: 4, Iowait: 5,
			Irq: 6, Softirq: 7, Steal: 8, Guest: 9, GuestNice: 10,
		}}, nil
	})
	stats, ok := (platformReader{}).CPU()
	want := rawCPUTimes{
		Name: "cpu0", User: 1, System: 2, Idle: 3, Nice: 4, Iowait: 5,
		Irq: 6, Softirq: 7, Steal: 8, Guest: 9, GuestNice: 10,
	}
	if !ok || len(stats) != 1 || stats[0] != want {
		t.Fatalf("CPU() = %+v/%v, want [%+v]/true", stats, ok, want)
	}
}

func TestPlatformReaderMemory(t *testing.T) {
	swapHook(t, &readVirtualMemory, func() (*mem.VirtualMemoryStat, error) {
		return nil, errors.New("memory read failed")
	})
	if _, ok := (platformReader{}).Memory(); ok {
		t.Fatal("Memory() reported available on a failed read")
	}

	swapHook(t, &readVirtualMemory, func() (*mem.VirtualMemoryStat, error) { return nil, nil })
	if _, ok := (platformReader{}).Memory(); ok {
		t.Fatal("Memory() reported available for a nil reading")
	}

	swapHook(t, &readVirtualMemory, func() (*mem.VirtualMemoryStat, error) {
		return &mem.VirtualMemoryStat{}, nil
	})
	if _, ok := (platformReader{}).Memory(); ok {
		t.Fatal("Memory() reported available when total is zero")
	}

	swapHook(t, &readVirtualMemory, func() (*mem.VirtualMemoryStat, error) {
		return &mem.VirtualMemoryStat{Total: 100, Used: 40, Available: 60}, nil
	})
	memory, ok := (platformReader{}).Memory()
	want := rawMemory{TotalBytes: 100, UsedBytes: 40, AvailableBytes: 60}
	if !ok || memory != want {
		t.Fatalf("Memory() = %+v/%v, want %+v/true", memory, ok, want)
	}
}

func TestPlatformReaderSwap(t *testing.T) {
	swapHook(t, &readSwapMemory, func() (*mem.SwapMemoryStat, error) {
		return nil, errors.New("swap read failed")
	})
	if _, ok := (platformReader{}).Swap(); ok {
		t.Fatal("Swap() reported available on a failed read")
	}

	swapHook(t, &readSwapMemory, func() (*mem.SwapMemoryStat, error) { return nil, nil })
	if _, ok := (platformReader{}).Swap(); ok {
		t.Fatal("Swap() reported available for a nil reading")
	}

	swapHook(t, &readSwapMemory, func() (*mem.SwapMemoryStat, error) {
		return &mem.SwapMemoryStat{Total: 4096, Used: 1024}, nil
	})
	swap, ok := (platformReader{}).Swap()
	want := rawSwap{TotalBytes: 4096, UsedBytes: 1024}
	if !ok || swap != want {
		t.Fatalf("Swap() = %+v/%v, want %+v/true", swap, ok, want)
	}
}

func TestReadLoadRules(t *testing.T) {
	if _, ok := readLoad("windows", func() (*load.AvgStat, error) {
		t.Fatal("load.Avg must not be called on windows")
		return nil, nil
	}); ok {
		t.Fatal("readLoad(windows) reported available")
	}

	stat, ok := readLoad("linux", func() (*load.AvgStat, error) {
		return &load.AvgStat{Load1: 1, Load5: 2, Load15: 3}, nil
	})
	want := rawLoad{Load1: 1, Load5: 2, Load15: 3}
	if !ok || stat != want {
		t.Fatalf("readLoad(linux) = %+v/%v, want %+v/true", stat, ok, want)
	}

	if _, ok := readLoad("linux", func() (*load.AvgStat, error) {
		return nil, errors.New("load failed")
	}); ok {
		t.Fatal("readLoad(linux, error) reported available")
	}

	if _, ok := readLoad("darwin", func() (*load.AvgStat, error) { return nil, nil }); ok {
		t.Fatal("readLoad(darwin, nil stat) reported available")
	}

	if _, ok := (platformReader{}).Load(); ok {
		t.Fatal("platformReader.Load() reported available on windows")
	}
}

func TestPlatformReaderPartitions(t *testing.T) {
	swapHook(t, &readPartitions, func(all bool) ([]disk.PartitionStat, error) {
		if all {
			t.Fatal("readPartitions called with all=true")
		}
		return []disk.PartitionStat{
			{Mountpoint: "", Device: "skip"},
			{Mountpoint: "/data", Device: "sda", Fstype: "ext4"},
		}, nil
	})
	partitions, ok := (platformReader{}).Partitions()
	want := rawPartition{Mountpoint: "/data", Device: "sda", Fstype: "ext4"}
	if !ok || len(partitions) != 1 || partitions[0] != want {
		t.Fatalf("Partitions() = %+v/%v, want [%+v]/true", partitions, ok, want)
	}

	// An enumeration without usable mountpoints is not an error: the group is
	// available but empty.
	swapHook(t, &readPartitions, func(bool) ([]disk.PartitionStat, error) { return nil, nil })
	if partitions, ok := (platformReader{}).Partitions(); !ok || partitions != nil {
		t.Fatalf("Partitions(empty) = %v/%v, want nil/true", partitions, ok)
	}

	swapHook(t, &readPartitions, func(bool) ([]disk.PartitionStat, error) {
		return nil, errors.New("partition enumeration failed")
	})
	if partitions, ok := (platformReader{}).Partitions(); ok || partitions != nil {
		t.Fatalf("Partitions(error) = %v/%v, want nil/false", partitions, ok)
	}
}

func TestPlatformReaderUsage(t *testing.T) {
	swapHook(t, &readDiskUsage, func(path string) (*disk.UsageStat, error) {
		t.Fatalf("readDiskUsage called with empty path")
		return nil, nil
	})
	if _, ok := (platformReader{}).Usage(""); ok {
		t.Fatal("Usage(empty path) reported available")
	}

	swapHook(t, &readDiskUsage, func(path string) (*disk.UsageStat, error) {
		if path != "/data" {
			t.Fatalf("readDiskUsage path = %q, want /data", path)
		}
		return nil, errors.New("usage failed")
	})
	if _, ok := (platformReader{}).Usage("/data"); ok {
		t.Fatal("Usage(error) reported available")
	}

	swapHook(t, &readDiskUsage, func(string) (*disk.UsageStat, error) { return nil, nil })
	if _, ok := (platformReader{}).Usage("/data"); ok {
		t.Fatal("Usage(nil stat) reported available")
	}

	swapHook(t, &readDiskUsage, func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{}, nil
	})
	if _, ok := (platformReader{}).Usage("/data"); ok {
		t.Fatal("Usage(zero total) reported available")
	}

	swapHook(t, &readDiskUsage, func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 100, Used: 40, Free: 60}, nil
	})
	usage, ok := (platformReader{}).Usage("/data")
	want := rawUsage{TotalBytes: 100, UsedBytes: 40, FreeBytes: 60}
	if !ok || usage != want {
		t.Fatalf("Usage() = %+v/%v, want %+v/true", usage, ok, want)
	}
}

func TestPlatformReaderDiskIO(t *testing.T) {
	swapHook(t, &readDiskIOCounters, func(names ...string) (map[string]disk.IOCountersStat, error) {
		if len(names) != 0 {
			t.Fatalf("readDiskIOCounters names = %v, want none", names)
		}
		return map[string]disk.IOCountersStat{}, nil
	})
	if _, ok := (platformReader{}).DiskIO(); ok {
		t.Fatal("DiskIO() reported available for an empty map")
	}

	swapHook(t, &readDiskIOCounters, func(...string) (map[string]disk.IOCountersStat, error) {
		return map[string]disk.IOCountersStat{
			"vdb": {ReadBytes: 2, WriteBytes: 3, ReadCount: 4, WriteCount: 5},
			"vda": {ReadBytes: 6, WriteBytes: 7, ReadCount: 8, WriteCount: 9},
		}, nil
	})
	counters, ok := (platformReader{}).DiskIO()
	if !ok || len(counters) != 2 {
		t.Fatalf("DiskIO() = %+v/%v, want 2 entries/true", counters, ok)
	}
	if counters[0].Name != "vda" || counters[1].Name != "vdb" {
		t.Fatalf("DiskIO() order = %q,%q, want vda,vdb", counters[0].Name, counters[1].Name)
	}
	if counters[0].ReadBytes != 6 || counters[0].WriteBytes != 7 || counters[0].ReadCount != 8 || counters[0].WriteCount != 9 {
		t.Fatalf("DiskIO() vda counters = %+v", counters[0])
	}
}

func TestPlatformReaderNetIO(t *testing.T) {
	swapHook(t, &readNetIOCounters, func(pernic bool) ([]gnet.IOCountersStat, error) {
		if !pernic {
			t.Fatal("readNetIOCounters called with pernic=false")
		}
		return nil, errors.New("net read failed")
	})
	if _, ok := (platformReader{}).NetIO(); ok {
		t.Fatal("NetIO() reported available on a failed read")
	}

	swapHook(t, &readNetIOCounters, func(bool) ([]gnet.IOCountersStat, error) { return nil, nil })
	if _, ok := (platformReader{}).NetIO(); ok {
		t.Fatal("NetIO() reported available for an empty list")
	}

	swapHook(t, &readNetIOCounters, func(bool) ([]gnet.IOCountersStat, error) {
		return []gnet.IOCountersStat{
			{Name: "eth1", BytesRecv: 2, BytesSent: 3, PacketsRecv: 4, PacketsSent: 5},
			{Name: "eth0", BytesRecv: 6, BytesSent: 7, PacketsRecv: 8, PacketsSent: 9},
		}, nil
	})
	counters, ok := (platformReader{}).NetIO()
	if !ok || len(counters) != 2 {
		t.Fatalf("NetIO() = %+v/%v, want 2 entries/true", counters, ok)
	}
	if counters[0].Name != "eth0" || counters[1].Name != "eth1" {
		t.Fatalf("NetIO() order = %q,%q, want eth0,eth1", counters[0].Name, counters[1].Name)
	}
	if counters[0].RecvBytes != 6 || counters[0].SendBytes != 7 || counters[0].RecvPackets != 8 || counters[0].SendPackets != 9 {
		t.Fatalf("NetIO() eth0 counters = %+v", counters[0])
	}
}

func TestPlatformReaderProcessNewProcessFailure(t *testing.T) {
	swapHook(t, &newOSProcess, func(pid int32) (*gprocess.Process, error) {
		if pid != int32(os.Getpid()) {
			t.Fatalf("newOSProcess pid = %d, want %d", pid, os.Getpid())
		}
		return nil, errors.New("process unavailable")
	})
	process, ok := (platformReader{}).Process()
	if !ok {
		t.Fatal("Process() reported the whole group unavailable")
	}
	if process.CPUOK || process.IOOK || process.ThreadsOK || process.OpenFDsOK {
		t.Fatalf("process sub-reads = %+v, want all failed", process)
	}
	if process.HeapBytes == 0 || process.Goroutines <= 0 {
		t.Fatalf("process runtime metrics = heap %d goroutines %d, want positive", process.HeapBytes, process.Goroutines)
	}
}

func TestCPUTotal(t *testing.T) {
	sample := rawCPUTimes{
		User: 1, System: 2, Idle: 3, Nice: 4, Iowait: 5,
		Irq: 6, Softirq: 7, Steal: 8, Guest: 9, GuestNice: 10,
	}
	if got := cpuTotal(sample, false); got != 55 {
		t.Fatalf("cpuTotal(non-linux) = %v, want 55", got)
	}
	if got := cpuTotal(sample, true); got != 36 {
		t.Fatalf("cpuTotal(linux) = %v, want 36 (guest time subtracted)", got)
	}
	// total() applies the live GOOS rule.
	wantLive := 55.0
	if runtime.GOOS == "linux" {
		wantLive = 36
	}
	if got := sample.total(); got != wantLive {
		t.Fatalf("rawCPUTimes.total() = %v, want %v on %s", got, wantLive, runtime.GOOS)
	}
}
