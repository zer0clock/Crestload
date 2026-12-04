package hostmon

import (
	"os"
	"runtime"
	runtimemetrics "runtime/metrics"
	"sort"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	gprocess "github.com/shirou/gopsutil/v4/process"

	"crestload/internal/platform"
)

// This file holds the uncooked readings and the production reader that fills
// them from gopsutil and the Go runtime. Everything here is deliberately
// simple data conversion so the arithmetic lives in compute.go and can be
// tested with deterministic fakes.

// rawCPUTimes is one logical CPU's cumulative time counters in seconds.
type rawCPUTimes struct {
	Name      string
	User      float64
	System    float64
	Idle      float64
	Nice      float64
	Iowait    float64
	Irq       float64
	Softirq   float64
	Steal     float64
	Guest     float64
	GuestNice float64
}

// total returns the cumulative total CPU seconds, mirroring gopsutil's
// TimesStat.Total (Linux guest time is already accounted for under nice/user).
func (t rawCPUTimes) total() float64 {
	return cpuTotal(t, runtime.GOOS == "linux")
}

// cpuTotal sums the cumulative counters. Linux guest time is already accounted
// for under nice/user, so Linux subtracts it.
func cpuTotal(t rawCPUTimes, linux bool) float64 {
	total := t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq +
		t.Softirq + t.Steal + t.Guest + t.GuestNice
	if linux {
		total -= t.Guest + t.GuestNice
	}
	return total
}

// rawMemory is one virtual memory reading in bytes.
type rawMemory struct {
	TotalBytes     uint64
	UsedBytes      uint64
	AvailableBytes uint64
}

// rawSwap is one swap reading in bytes.
type rawSwap struct {
	TotalBytes uint64
	UsedBytes  uint64
}

// rawLoad is one Unix load average reading.
type rawLoad struct {
	Load1  float64
	Load5  float64
	Load15 float64
}

// rawPartition is one mounted filesystem.
type rawPartition struct {
	Mountpoint string
	Device     string
	Fstype     string
}

// rawUsage is one filesystem usage reading in bytes.
type rawUsage struct {
	TotalBytes uint64
	UsedBytes  uint64
	FreeBytes  uint64
}

// rawDiskIO is one block device's cumulative I/O counters.
type rawDiskIO struct {
	Name       string
	ReadBytes  uint64
	WriteBytes uint64
	ReadCount  uint64
	WriteCount uint64
}

// rawNetIO is one network interface's cumulative I/O counters.
type rawNetIO struct {
	Name        string
	RecvBytes   uint64
	SendBytes   uint64
	RecvPackets uint64
	SendPackets uint64
}

// rawProcess is one reading of the crestload process itself.
type rawProcess struct {
	CPUSeconds float64 // cumulative user+system seconds
	CPUOK      bool
	RSSMB      float64
	HeapBytes  uint64
	Goroutines int64
	Threads    int
	ThreadsOK  bool
	OpenFDs    int
	OpenFDsOK  bool
	ReadBytes  uint64
	WriteBytes uint64
	IOOK       bool
}

// rawReader reads uncooked platform counters. Each group reports ok=false when
// the platform call failed; callers degrade that metric group to
// Available=false instead of failing the whole sample. Tests replace the whole
// reader with deterministic fakes.
type rawReader interface {
	CPU() ([]rawCPUTimes, bool)
	Memory() (rawMemory, bool)
	Swap() (rawSwap, bool)
	Load() (rawLoad, bool)
	Partitions() ([]rawPartition, bool)
	Usage(path string) (rawUsage, bool)
	DiskIO() ([]rawDiskIO, bool)
	NetIO() ([]rawNetIO, bool)
	Process() (rawProcess, bool)
}

// Platform call hooks. Production uses the gopsutil functions directly; tests
// replace them to simulate failing or partial platform reads on any host.
var (
	readCPUTimes       = cpu.Times
	readVirtualMemory  = mem.VirtualMemory
	readSwapMemory     = mem.SwapMemory
	readLoadAvg        = load.Avg
	readPartitions     = disk.Partitions
	readDiskUsage      = disk.Usage
	readDiskIOCounters = disk.IOCounters
	readNetIOCounters  = gnet.IOCounters
	newOSProcess       = gprocess.NewProcess
)

// platformReader is the production rawReader backed by gopsutil v4.
type platformReader struct{}

func (platformReader) CPU() ([]rawCPUTimes, bool) {
	stats, err := readCPUTimes(true)
	if err != nil || len(stats) == 0 {
		return nil, false
	}
	current := make([]rawCPUTimes, 0, len(stats))
	for _, stat := range stats {
		current = append(current, rawCPUTimes{
			Name:      stat.CPU,
			User:      stat.User,
			System:    stat.System,
			Idle:      stat.Idle,
			Nice:      stat.Nice,
			Iowait:    stat.Iowait,
			Irq:       stat.Irq,
			Softirq:   stat.Softirq,
			Steal:     stat.Steal,
			Guest:     stat.Guest,
			GuestNice: stat.GuestNice,
		})
	}
	return current, true
}

func (platformReader) Memory() (rawMemory, bool) {
	stat, err := readVirtualMemory()
	if err != nil || stat == nil || stat.Total == 0 {
		return rawMemory{}, false
	}
	return rawMemory{
		TotalBytes:     stat.Total,
		UsedBytes:      stat.Used,
		AvailableBytes: stat.Available,
	}, true
}

func (platformReader) Swap() (rawSwap, bool) {
	stat, err := readSwapMemory()
	if err != nil || stat == nil {
		return rawSwap{}, false
	}
	return rawSwap{TotalBytes: stat.Total, UsedBytes: stat.Used}, true
}

func (platformReader) Load() (rawLoad, bool) {
	return readLoad(runtime.GOOS, readLoadAvg)
}

// readLoad applies the per-OS availability rule before calling the platform
// load-average reader. Windows has no Unix load average: gopsutil synthesizes
// one from the processor queue length, so model.SystemLoad documents Windows as
// Available=false.
func readLoad(goos string, avg func() (*load.AvgStat, error)) (rawLoad, bool) {
	if goos == "windows" {
		return rawLoad{}, false
	}
	stat, err := avg()
	if err != nil || stat == nil {
		return rawLoad{}, false
	}
	return rawLoad{Load1: stat.Load1, Load5: stat.Load5, Load15: stat.Load15}, true
}

func (platformReader) Partitions() ([]rawPartition, bool) {
	stats, err := readPartitions(false)
	// Windows may return usable partitions together with a warning error (for
	// example a drive that is not ready); keep the partial result.
	current := make([]rawPartition, 0, len(stats))
	for _, stat := range stats {
		if stat.Mountpoint == "" {
			continue
		}
		current = append(current, rawPartition{
			Mountpoint: stat.Mountpoint,
			Device:     stat.Device,
			Fstype:     stat.Fstype,
		})
	}
	if len(current) == 0 {
		return nil, err == nil
	}
	return current, true
}

func (platformReader) Usage(path string) (rawUsage, bool) {
	if path == "" {
		return rawUsage{}, false
	}
	stat, err := readDiskUsage(path)
	if err != nil || stat == nil || stat.Total == 0 {
		return rawUsage{}, false
	}
	return rawUsage{
		TotalBytes: stat.Total,
		UsedBytes:  stat.Used,
		FreeBytes:  stat.Free,
	}, true
}

func (platformReader) DiskIO() ([]rawDiskIO, bool) {
	// A non-nil error can accompany a usable partial map; keep the map if any
	// counters were returned.
	counters, _ := readDiskIOCounters()
	if len(counters) == 0 {
		return nil, false
	}
	current := make([]rawDiskIO, 0, len(counters))
	for name, counter := range counters {
		current = append(current, rawDiskIO{
			Name:       name,
			ReadBytes:  counter.ReadBytes,
			WriteBytes: counter.WriteBytes,
			ReadCount:  counter.ReadCount,
			WriteCount: counter.WriteCount,
		})
	}
	sort.Slice(current, func(i, j int) bool { return current[i].Name < current[j].Name })
	return current, true
}

func (platformReader) NetIO() ([]rawNetIO, bool) {
	counters, err := readNetIOCounters(true)
	if err != nil || len(counters) == 0 {
		return nil, false
	}
	current := make([]rawNetIO, 0, len(counters))
	for _, counter := range counters {
		current = append(current, rawNetIO{
			Name:        counter.Name,
			RecvBytes:   counter.BytesRecv,
			SendBytes:   counter.BytesSent,
			RecvPackets: counter.PacketsRecv,
			SendPackets: counter.PacketsSent,
		})
	}
	sort.Slice(current, func(i, j int) bool { return current[i].Name < current[j].Name })
	return current, true
}

// Process reads runtime/metrics, the process working set and gopsutil process
// counters. Every sub-reading is tolerated independently: a failed process
// counter just leaves its ok flag false.
func (platformReader) Process() (rawProcess, bool) {
	current := rawProcess{RSSMB: platform.RSSMB()}
	current.HeapBytes, current.Goroutines = readRuntimeProcessMetrics()

	proc, err := newOSProcess(int32(os.Getpid()))
	if err != nil {
		return current, true
	}
	if times, timesErr := proc.Times(); timesErr == nil && times != nil {
		current.CPUSeconds = times.User + times.System
		current.CPUOK = true
	}
	if counters, ioErr := proc.IOCounters(); ioErr == nil && counters != nil {
		current.ReadBytes = counters.ReadBytes
		current.WriteBytes = counters.WriteBytes
		current.IOOK = true
	}
	if threads, threadsErr := proc.NumThreads(); threadsErr == nil {
		current.Threads = int(threads)
		current.ThreadsOK = true
	}
	if fds, fdsErr := proc.NumFDs(); fdsErr == nil {
		current.OpenFDs = int(fds)
		current.OpenFDsOK = true
	}
	return current, true
}

const (
	metricHeapObjects = "/memory/classes/heap/objects:bytes"
	metricGoroutines  = "/sched/goroutines:goroutines"
)

// readRuntimeProcessMetrics reads the Go heap size and goroutine count. The
// metrics API requires samples sorted in descending name order.
func readRuntimeProcessMetrics() (heapBytes uint64, goroutines int64) {
	samples := []runtimemetrics.Sample{
		{Name: metricHeapObjects},
		{Name: metricGoroutines},
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].Name > samples[j].Name })
	runtimemetrics.Read(samples)
	for _, sample := range samples {
		switch sample.Name {
		case metricHeapObjects:
			if sample.Value.Kind() == runtimemetrics.KindUint64 {
				heapBytes = sample.Value.Uint64()
			}
		case metricGoroutines:
			if sample.Value.Kind() == runtimemetrics.KindUint64 {
				goroutines = int64(sample.Value.Uint64())
			}
		}
	}
	return heapBytes, goroutines
}
