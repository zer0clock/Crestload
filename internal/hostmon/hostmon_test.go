package hostmon

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gostress/internal/model"
)

const mib = 1024 * 1024 // mebibyte, matches the model's MB units

func TestNewDefaultsAndEmptyState(t *testing.T) {
	sampler := New(Options{})
	if sampler.interval != time.Second {
		t.Fatalf("interval = %v, want %v", sampler.interval, time.Second)
	}
	if sampler.window != defaultWindow {
		t.Fatalf("window = %d, want %d", sampler.window, defaultWindow)
	}
	if sampler.logger == nil {
		t.Fatalf("logger is nil")
	}
	if _, ok := sampler.Current(); ok {
		t.Fatalf("Current() reported a sample before Start")
	}
	if points := sampler.Series(0); points == nil || len(points) != 0 {
		t.Fatalf("Series(0) = %v, want empty non-nil slice", points)
	}

	custom := New(Options{Interval: 250 * time.Millisecond, Window: 5})
	if custom.interval != 250*time.Millisecond || custom.window != 5 {
		t.Fatalf("custom options not applied: interval=%v window=%d", custom.interval, custom.window)
	}

	// Close before Start must be harmless and idempotent.
	sampler.Close()
	sampler.Close()

	// A sampler that was never started cannot subscribe.
	channel, unsubscribe := sampler.Subscribe()
	if _, open := <-channel; open {
		t.Fatalf("Subscribe after Close returned an open channel")
	}
	unsubscribe()
}

// buildFullReader returns a reader with one prepared sample sequence per group.
func buildFullReader() *fakeReader {
	cpuFeed := &feed[[]rawCPUTimes]{samples: buildCPUSequence(2, [][]float64{{0, 0}, {0.5, 1.0}})}
	diskFeed := &feed[[]rawDiskIO]{samples: [][]rawDiskIO{
		{{Name: "sda", ReadBytes: 0, WriteBytes: 0, ReadCount: 0, WriteCount: 0}},
		{{Name: "sda", ReadBytes: 2 * mib, WriteBytes: 1 * mib, ReadCount: 100, WriteCount: 50}},
	}}
	netFeed := &feed[[]rawNetIO]{samples: [][]rawNetIO{
		{{Name: "eth0", RecvBytes: 0, SendBytes: 0, RecvPackets: 0, SendPackets: 0}},
		{{Name: "eth0", RecvBytes: 3 * mib, SendBytes: 1 * mib, RecvPackets: 200, SendPackets: 100}},
	}}
	processFeed := &feed[rawProcess]{samples: []rawProcess{
		{CPUSeconds: 1, CPUOK: true, RSSMB: 100, HeapBytes: 64 * mib, Goroutines: 42, Threads: 10, ThreadsOK: true, OpenFDs: 5, OpenFDsOK: true, ReadBytes: 1000, WriteBytes: 2000, IOOK: true},
		{CPUSeconds: 1.5, CPUOK: true, RSSMB: 120, HeapBytes: 96 * mib, Goroutines: 50, Threads: 12, ThreadsOK: true, OpenFDs: 7, OpenFDsOK: true, ReadBytes: 1000 + 2*mib, WriteBytes: 2000 + mib, IOOK: true},
	}}
	memory := rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib, AvailableBytes: 384 * mib}
	return &fakeReader{
		cpu:        func() ([]rawCPUTimes, bool) { return cpuFeed.next(), true },
		memory:     func() (rawMemory, bool) { return memory, true },
		swap:       func() (rawSwap, bool) { return rawSwap{TotalBytes: 1024 * mib, UsedBytes: 256 * mib}, true },
		load:       func() (rawLoad, bool) { return rawLoad{Load1: 1.5, Load5: 1.0, Load15: 0.5}, true },
		partitions: func() ([]rawPartition, bool) { return []rawPartition{{Mountpoint: "/data", Fstype: "ext4"}}, true },
		usage: func(string) (rawUsage, bool) {
			return rawUsage{TotalBytes: 100 * mib, UsedBytes: 50 * mib, FreeBytes: 50 * mib}, true
		},
		diskIO:  func() ([]rawDiskIO, bool) { return diskFeed.next(), true },
		netIO:   func() ([]rawNetIO, bool) { return netFeed.next(), true },
		process: func() (rawProcess, bool) { return processFeed.next(), true },
	}
}

func TestFirstSampleWarmupAndSecondSampleRates(t *testing.T) {
	sampler := newTestSampler(t, buildFullReader(), Options{DataDir: "/data/gostress"})
	base := time.Unix(1700000000, 0)

	sampler.collect(base)
	first := mustCurrent(t, sampler)

	if first.CPU.Available {
		t.Fatalf("first sample CPU.Available = true, want false")
	}
	if first.DiskIO.Available {
		t.Fatalf("first sample DiskIO.Available = true, want false")
	}
	if first.NetIO.Available {
		t.Fatalf("first sample NetIO.Available = true, want false")
	}
	if first.Process.IOAvailable {
		t.Fatalf("first sample Process.IOAvailable = true, want false")
	}
	if !first.Memory.Available {
		t.Fatalf("first sample Memory.Available = false, want true")
	}
	requireClose(t, first.Memory.UsedPercent, 0.5, "first Memory.UsedPercent")
	if !first.Swap.Available || !first.Load.Available {
		t.Fatalf("swap/load unexpectedly unavailable: swap=%+v load=%+v", first.Swap, first.Load)
	}
	if len(first.Disks) != 1 {
		t.Fatalf("Disks len = %d, want 1", len(first.Disks))
	}
	if first.DataDisk.Mount != "/data" || first.DataDisk.TotalMB != 100 {
		t.Fatalf("DataDisk = %+v, want mount /data total 100MB", first.DataDisk)
	}
	if first.Process.Threads != 10 || first.Process.OpenFDs != 5 {
		t.Fatalf("first process threads/fds = %d/%d, want 10/5", first.Process.Threads, first.Process.OpenFDs)
	}
	if first.Process.Goroutines != 42 || first.Process.RSSMB != 100 {
		t.Fatalf("first process goroutines/rss = %d/%v, want 42/100", first.Process.Goroutines, first.Process.RSSMB)
	}
	if first.Health != model.HealthOK {
		t.Fatalf("first Health = %q, want ok", first.Health)
	}

	sampler.collect(base.Add(time.Second))
	second := mustCurrent(t, sampler)

	if !second.CPU.Available {
		t.Fatalf("second CPU.Available = false, want true")
	}
	requireClose(t, second.CPU.Total, 0.75, "second CPU.Total")
	requireClose(t, second.CPU.PerCore[0], 0.5, "second CPU.PerCore[0]")
	requireClose(t, second.CPU.PerCore[1], 1.0, "second CPU.PerCore[1]")
	if !second.DiskIO.Available {
		t.Fatalf("second DiskIO.Available = false, want true")
	}
	requireClose(t, second.DiskIO.ReadMBps, 2, "second DiskIO.ReadMBps")
	requireClose(t, second.DiskIO.WriteMBps, 1, "second DiskIO.WriteMBps")
	requireClose(t, second.DiskIO.ReadIOPS, 100, "second DiskIO.ReadIOPS")
	if !second.NetIO.Available {
		t.Fatalf("second NetIO.Available = false, want true")
	}
	requireClose(t, second.NetIO.RecvMBps, 3, "second NetIO.RecvMBps")
	requireClose(t, second.NetIO.SendMBps, 1, "second NetIO.SendMBps")
	requireClose(t, second.NetIO.RecvPPS, 200, "second NetIO.RecvPPS")
	if !second.Process.IOAvailable {
		t.Fatalf("second Process.IOAvailable = false, want true")
	}
	requireClose(t, second.Process.ReadMBps, 2, "second Process.ReadMBps")
	requireClose(t, second.Process.WriteMBps, 1, "second Process.WriteMBps")
	requireClose(t, second.Process.CPUPercent, 0.5/float64(sampler.numCPU), "second Process.CPUPercent")
	if second.Process.Threads != 12 || second.Process.OpenFDs != 7 {
		t.Fatalf("second process threads/fds = %d/%d, want 12/7", second.Process.Threads, second.Process.OpenFDs)
	}

	point := sampler.Series(1)[0]
	if point.T != base.Add(time.Second).Unix() {
		t.Fatalf("series T = %d, want %d", point.T, base.Add(time.Second).Unix())
	}
	requireClose(t, point.SystemCPU, second.CPU.Total, "point SystemCPU")
	requireClose(t, point.MemoryUsedPercent, second.Memory.UsedPercent, "point MemoryUsedPercent")
	requireClose(t, point.DiskReadMBps, second.DiskIO.ReadMBps, "point DiskReadMBps")
	requireClose(t, point.ProcessRSSMB, second.Process.RSSMB, "point ProcessRSSMB")
	if point.Goroutines != second.Process.Goroutines {
		t.Fatalf("point Goroutines = %d, want %d", point.Goroutines, second.Process.Goroutines)
	}
}

func TestCurrentReturnsDeepCopy(t *testing.T) {
	reader := buildFullReader()
	// High memory pressure so Warnings is populated too.
	reader.memory = func() (rawMemory, bool) {
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 960 * mib, AvailableBytes: 0}, true
	}
	sampler := newTestSampler(t, reader, Options{DataDir: "/data/gostress"})
	base := time.Unix(1700000000, 0)
	sampler.collect(base)
	sampler.collect(base.Add(time.Second))

	first := mustCurrent(t, sampler)
	if len(first.CPU.PerCore) == 0 || len(first.Disks) == 0 || len(first.DiskIO.Devices) == 0 ||
		len(first.NetIO.Interfaces) == 0 || len(first.Warnings) == 0 {
		t.Fatalf("test fixture did not populate every slice: %+v", first)
	}
	first.CPU.PerCore[0] = 99
	first.Disks[0].Mount = "mutated"
	first.DiskIO.Devices[0].Device = "mutated"
	first.NetIO.Interfaces[0].Name = "mutated"
	first.Warnings[0] = "mutated"

	fresh := mustCurrent(t, sampler)
	requireClose(t, fresh.CPU.PerCore[0], 0.5, "PerCore after mutation")
	if fresh.Disks[0].Mount != "/data" {
		t.Fatalf("Disks mutated through Current(): %q", fresh.Disks[0].Mount)
	}
	if fresh.DiskIO.Devices[0].Device != "sda" {
		t.Fatalf("DiskIO.Devices mutated through Current(): %q", fresh.DiskIO.Devices[0].Device)
	}
	if fresh.NetIO.Interfaces[0].Name != "eth0" {
		t.Fatalf("NetIO.Interfaces mutated through Current(): %q", fresh.NetIO.Interfaces[0].Name)
	}
	if fresh.Warnings[0] == "mutated" {
		t.Fatalf("Warnings mutated through Current()")
	}
}

func TestSeriesRingAndLimit(t *testing.T) {
	reader := &fakeReader{memory: func() (rawMemory, bool) {
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib, AvailableBytes: 384 * mib}, true
	}}
	sampler := newTestSampler(t, reader, Options{})
	base := time.Unix(1700000000, 0)
	for index := 0; index < defaultWindow+50; index++ {
		sampler.collect(base.Add(time.Duration(index) * time.Second))
	}

	all := sampler.Series(0)
	if len(all) != defaultWindow {
		t.Fatalf("Series(0) len = %d, want %d", len(all), defaultWindow)
	}
	for index := 1; index < len(all); index++ {
		if all[index].T <= all[index-1].T {
			t.Fatalf("series not strictly ascending at %d: %d <= %d", index, all[index].T, all[index-1].T)
		}
	}
	if all[0].T != base.Add(50*time.Second).Unix() {
		t.Fatalf("oldest T = %d, want %d", all[0].T, base.Add(50*time.Second).Unix())
	}
	if all[len(all)-1].T != base.Add(949*time.Second).Unix() {
		t.Fatalf("newest T = %d, want %d", all[len(all)-1].T, base.Add(949*time.Second).Unix())
	}

	limited := sampler.Series(10)
	if len(limited) != 10 {
		t.Fatalf("Series(10) len = %d, want 10", len(limited))
	}
	if limited[len(limited)-1].T != all[len(all)-1].T {
		t.Fatalf("Series(10) does not end at the newest point")
	}
	if limited[0].T != all[len(all)-10].T {
		t.Fatalf("Series(10) does not start at the expected point")
	}
	if negative := sampler.Series(-3); len(negative) != defaultWindow {
		t.Fatalf("Series(-3) len = %d, want %d", len(negative), defaultWindow)
	}

	// Returned points are copies.
	limited[0].SystemCPU = 42
	if again := sampler.Series(1); again[0].SystemCPU == 42 {
		t.Fatalf("Series returned a slice sharing sampler state")
	}

	small := newTestSampler(t, reader, Options{Window: 5})
	for index := 0; index < 7; index++ {
		small.collect(base.Add(time.Duration(index) * time.Second))
	}
	if points := small.Series(0); len(points) != 5 || points[0].T != base.Add(2*time.Second).Unix() {
		t.Fatalf("small window = %+v, want 5 points starting at %d", points, base.Add(2*time.Second).Unix())
	}
}

func TestStartSamplesAndCloseStops(t *testing.T) {
	var reads atomic.Int64
	reader := &fakeReader{memory: func() (rawMemory, bool) {
		reads.Add(1)
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib, AvailableBytes: 384 * mib}, true
	}}
	sampler := newTestSampler(t, reader, Options{Interval: 5 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sampler.Start(ctx)
	sampler.Start(ctx) // idempotent
	waitForSample(t, sampler)

	deadline := time.Now().Add(2 * time.Second)
	for reads.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if reads.Load() < 2 {
		t.Fatalf("sampling loop did not keep ticking")
	}

	sampler.Close()
	sampler.Close() // idempotent
	stopped := reads.Load()
	time.Sleep(20 * time.Millisecond)
	if reads.Load() != stopped {
		t.Fatalf("sampling continued after Close: %d -> %d", stopped, reads.Load())
	}
	if _, ok := sampler.Current(); !ok {
		t.Fatalf("Current() lost the last sample after Close")
	}

	// A direct collect after Close must be a no-op.
	before := len(sampler.Series(0))
	sampler.collect(time.Unix(1800000000, 0))
	if after := len(sampler.Series(0)); after != before {
		t.Fatalf("collect after Close appended a point: %d -> %d", before, after)
	}
}

func TestStartIsIdempotentWithSingleLoop(t *testing.T) {
	var reads atomic.Int64
	reader := &fakeReader{memory: func() (rawMemory, bool) {
		reads.Add(1)
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib}, true
	}}
	sampler := newTestSampler(t, reader, Options{Interval: time.Hour})
	sampler.Start(context.Background())
	sampler.Start(context.Background())
	waitForSample(t, sampler)
	time.Sleep(20 * time.Millisecond)
	if got := reads.Load(); got != 1 {
		t.Fatalf("memory reads = %d after Start twice with a 1h interval, want 1", got)
	}
	sampler.Close()
}

func TestSamplePanicIsRecovered(t *testing.T) {
	var calls atomic.Int64
	reader := &fakeReader{memory: func() (rawMemory, bool) {
		if calls.Add(1) == 1 {
			panic("boom")
		}
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib, AvailableBytes: 384 * mib}, true
	}}
	sampler := newTestSampler(t, reader, Options{Interval: 5 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sampler.Start(ctx)

	waitForSample(t, sampler)
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if calls.Load() < 2 {
		t.Fatalf("sampling loop stopped after a panic")
	}
	snapshot := mustCurrent(t, sampler)
	if !snapshot.Memory.Available {
		t.Fatalf("recovered sample has Memory.Available = false")
	}
	sampler.Close()
}

func TestSubscribeDropsOldestAndUnsubscribeCloses(t *testing.T) {
	reader := &fakeReader{memory: func() (rawMemory, bool) {
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 512 * mib}, true
	}}
	sampler := newTestSampler(t, reader, Options{})
	channel, unsubscribe := sampler.Subscribe()
	base := time.Unix(1700000000, 0)
	published := subscriberBuffer + 3
	for index := 0; index < published; index++ {
		sampler.collect(base.Add(time.Duration(index) * time.Second))
	}

	var received []model.SystemSnapshot
drain:
	for {
		select {
		case snapshot := <-channel:
			received = append(received, snapshot)
		default:
			break drain
		}
	}
	if len(received) != subscriberBuffer {
		t.Fatalf("received %d snapshots, want %d (bounded channel)", len(received), subscriberBuffer)
	}
	if !received[0].SampledAt.Equal(base.Add(3 * time.Second)) {
		t.Fatalf("oldest buffered snapshot = %v, want %v", received[0].SampledAt, base.Add(3*time.Second))
	}
	last := received[len(received)-1]
	if !last.SampledAt.Equal(base.Add(time.Duration(published-1) * time.Second)) {
		t.Fatalf("newest buffered snapshot = %v, want %v", last.SampledAt, base.Add(time.Duration(published-1)*time.Second))
	}

	unsubscribe()
	if _, open := <-channel; open {
		t.Fatalf("unsubscribe did not close the channel")
	}
	unsubscribe() // idempotent
	sampler.collect(base.Add(time.Minute))
	sampler.Close()
}

func TestSubscribeAfterCloseIsClosed(t *testing.T) {
	sampler := newTestSampler(t, &fakeReader{}, Options{})
	sampler.Close()
	channel, unsubscribe := sampler.Subscribe()
	if _, open := <-channel; open {
		t.Fatalf("Subscribe on a closed sampler returned an open channel")
	}
	unsubscribe()
}

func TestCloseClosesSubscriptions(t *testing.T) {
	sampler := newTestSampler(t, &fakeReader{}, Options{Interval: 5 * time.Millisecond})
	channel, _ := sampler.Subscribe()
	sampler.Close()
	if _, open := <-channel; open {
		t.Fatalf("Close did not close subscription channels")
	}
}

func TestStaticInfoIsCached(t *testing.T) {
	loads := 0
	sampler := newTestSampler(t, &fakeReader{}, Options{})
	sampler.loadStatic = func() model.HostInfo {
		loads++
		return model.HostInfo{Hostname: "alpha", CPUModel: "test-cpu", CPUCores: 8, MemoryTotalMB: 1024}
	}
	first := sampler.StaticInfo()
	second := sampler.StaticInfo()
	if loads != 1 {
		t.Fatalf("static loader calls = %d, want 1", loads)
	}
	if first.Hostname != "alpha" || second.CPUModel != "test-cpu" || second.MemoryTotalMB != 1024 {
		t.Fatalf("unexpected static info: %+v", first)
	}
}

func TestStaticInfoToleratesEmptyLoader(t *testing.T) {
	sampler := newTestSampler(t, &fakeReader{}, Options{})
	sampler.loadStatic = func() model.HostInfo { return model.HostInfo{} }
	if info := sampler.StaticInfo(); info != (model.HostInfo{}) {
		t.Fatalf("empty static info = %+v", info)
	}
}

func TestDiskUsageCachedAndDataDiskSeparate(t *testing.T) {
	percentUsage := func(percent float64) rawUsage {
		total := uint64(100) * 1024 * mib
		used := uint64(percent * float64(total))
		return rawUsage{TotalBytes: total, UsedBytes: used, FreeBytes: total - used}
	}
	partitionCalls := 0
	usageCalls := 0
	partitionPercent := 0.5
	dataPercent := 0.6
	reader := &fakeReader{
		partitions: func() ([]rawPartition, bool) {
			partitionCalls++
			return []rawPartition{{Mountpoint: "/data", Fstype: "ext4"}}, true
		},
		usage: func(path string) (rawUsage, bool) {
			usageCalls++
			switch path {
			case "/data":
				return percentUsage(partitionPercent), true
			case "/data/gostress":
				return percentUsage(dataPercent), true
			default:
				return rawUsage{}, false
			}
		},
	}
	sampler := newTestSampler(t, reader, Options{DataDir: "/data/gostress"})
	base := time.Unix(1700000000, 0)

	sampler.collect(base)
	first := mustCurrent(t, sampler)
	if len(first.Disks) != 1 {
		t.Fatalf("Disks len = %d, want 1", len(first.Disks))
	}
	requireClose(t, first.Disks[0].UsedPercent, 0.5, "first disk UsedPercent")
	requireClose(t, first.DataDisk.UsedPercent, 0.6, "first DataDisk UsedPercent")
	if first.DataDisk.Mount != "/data" {
		t.Fatalf("DataDisk.Mount = %q, want /data", first.DataDisk.Mount)
	}
	requireClose(t, first.DataDisk.TotalMB, 100*1024, "first DataDisk TotalMB")
	if partitionCalls != 1 || usageCalls != 2 {
		t.Fatalf("first refresh calls partitions=%d usage=%d, want 1/2", partitionCalls, usageCalls)
	}

	// Values change, but within the 5s cache window nothing is re-read.
	partitionPercent = 0.9
	dataPercent = 0.95
	sampler.collect(base.Add(time.Second))
	cached := mustCurrent(t, sampler)
	requireClose(t, cached.Disks[0].UsedPercent, 0.5, "cached disk UsedPercent")
	requireClose(t, cached.DataDisk.UsedPercent, 0.6, "cached DataDisk UsedPercent")
	if partitionCalls != 1 || usageCalls != 2 {
		t.Fatalf("cached sample re-read disk usage: partitions=%d usage=%d", partitionCalls, usageCalls)
	}

	// After the cache interval the values refresh.
	sampler.collect(base.Add(5 * time.Second))
	refreshed := mustCurrent(t, sampler)
	requireClose(t, refreshed.Disks[0].UsedPercent, 0.9, "refreshed disk UsedPercent")
	requireClose(t, refreshed.DataDisk.UsedPercent, 0.95, "refreshed DataDisk UsedPercent")
	if partitionCalls != 2 || usageCalls != 4 {
		t.Fatalf("refresh calls partitions=%d usage=%d, want 2/4", partitionCalls, usageCalls)
	}
}

func TestDiskUsageFailuresAreSkipped(t *testing.T) {
	reader := &fakeReader{
		partitions: func() ([]rawPartition, bool) {
			return []rawPartition{
				{Mountpoint: "/data", Fstype: "ext4"},
				{Mountpoint: "/broken", Fstype: "ext4"},
			}, true
		},
		usage: func(path string) (rawUsage, bool) {
			if path == "/broken" {
				return rawUsage{}, false
			}
			return rawUsage{TotalBytes: 100 * mib, UsedBytes: 25 * mib, FreeBytes: 75 * mib}, true
		},
	}
	sampler := newTestSampler(t, reader, Options{DataDir: "/data/gostress"})
	sampler.collect(time.Unix(1700000000, 0))
	snapshot := mustCurrent(t, sampler)
	if len(snapshot.Disks) != 1 || snapshot.Disks[0].Mount != "/data" {
		t.Fatalf("Disks = %+v, want only /data", snapshot.Disks)
	}
	if snapshot.DataDisk.TotalMB == 0 {
		t.Fatalf("DataDisk unexpectedly unavailable")
	}

	// When every usage read fails, the sample is still produced.
	reader.usage = func(string) (rawUsage, bool) { return rawUsage{}, false }
	reader.partitions = func() ([]rawPartition, bool) { return nil, false }
	failing := newTestSampler(t, reader, Options{DataDir: "/data/gostress"})
	failing.collect(time.Unix(1700000000, 0))
	empty := mustCurrent(t, failing)
	if len(empty.Disks) != 0 || empty.DataDisk.TotalMB != 0 {
		t.Fatalf("failed usage snapshot = %+v, want empty disks and zero data disk", empty)
	}
}

func TestDataDiskEmptyDataDir(t *testing.T) {
	called := 0
	reader := &fakeReader{
		partitions: func() ([]rawPartition, bool) { return nil, false },
		usage: func(string) (rawUsage, bool) {
			called++
			return rawUsage{TotalBytes: 100 * mib, UsedBytes: 50 * mib}, true
		},
	}
	sampler := newTestSampler(t, reader, Options{})
	sampler.collect(time.Unix(1700000000, 0))
	snapshot := mustCurrent(t, sampler)
	if snapshot.DataDisk != (model.DiskUsage{}) {
		t.Fatalf("DataDisk = %+v, want zero value when DataDir is empty", snapshot.DataDisk)
	}
	if called != 0 {
		t.Fatalf("usage called %d times without DataDir and partitions", called)
	}
}

func TestProcessStatsDeltaAndTolerance(t *testing.T) {
	processFeed := &feed[rawProcess]{samples: []rawProcess{
		{CPUSeconds: 1, CPUOK: true, RSSMB: 100, HeapBytes: 64 * mib, Goroutines: 42, Threads: 10, ThreadsOK: true, OpenFDs: 5, OpenFDsOK: true, ReadBytes: 1000, WriteBytes: 2000, IOOK: true},
		{CPUSeconds: 1.5, CPUOK: true, RSSMB: 120, HeapBytes: 96 * mib, Goroutines: 50, Threads: 11, ThreadsOK: true, OpenFDs: 6, OpenFDsOK: true, ReadBytes: 1000 + 2*mib, WriteBytes: 2000 + mib, IOOK: true},
		{CPUSeconds: 2.0, CPUOK: true, RSSMB: 130, HeapBytes: 100 * mib, Goroutines: 55, Threads: 99, ThreadsOK: false, OpenFDs: 99, OpenFDsOK: false, ReadBytes: 0, WriteBytes: 0, IOOK: false},
	}}
	reader := &fakeReader{process: func() (rawProcess, bool) { return processFeed.next(), true }}
	sampler := newTestSampler(t, reader, Options{})
	base := time.Unix(1700000000, 0)

	sampler.collect(base)
	first := mustCurrent(t, sampler)
	if first.Process.IOAvailable || first.Process.CPUPercent != 0 {
		t.Fatalf("first process stats = %+v, want unavailable IO and zero CPU", first.Process)
	}

	sampler.collect(base.Add(time.Second))
	second := mustCurrent(t, sampler)
	requireClose(t, second.Process.CPUPercent, 0.5/float64(sampler.numCPU), "second Process.CPUPercent")
	requireClose(t, second.Process.ReadMBps, 2, "second Process.ReadMBps")
	requireClose(t, second.Process.WriteMBps, 1, "second Process.WriteMBps")
	if second.Process.Threads != 11 || second.Process.OpenFDs != 6 {
		t.Fatalf("second threads/fds = %d/%d, want 11/6", second.Process.Threads, second.Process.OpenFDs)
	}
	requireClose(t, second.Process.HeapMB, 96, "second Process.HeapMB")

	// Failed thread/fd/IO sub-reads keep the last known counts, clear the rate.
	sampler.collect(base.Add(2 * time.Second))
	third := mustCurrent(t, sampler)
	if third.Process.IOAvailable {
		t.Fatalf("third Process.IOAvailable = true, want false after a failed IO read")
	}
	requireClose(t, third.Process.ReadMBps, 0, "third Process.ReadMBps")
	if third.Process.Threads != 11 || third.Process.OpenFDs != 6 {
		t.Fatalf("third threads/fds = %d/%d, want last known 11/6", third.Process.Threads, third.Process.OpenFDs)
	}
}

func TestProcessGroupFailureIsTolerated(t *testing.T) {
	ok := true
	reader := &fakeReader{process: func() (rawProcess, bool) {
		if !ok {
			return rawProcess{}, false
		}
		return rawProcess{CPUSeconds: 1, CPUOK: true, RSSMB: 64, Threads: 7, ThreadsOK: true, OpenFDs: 3, OpenFDsOK: true}, true
	}}
	sampler := newTestSampler(t, reader, Options{})
	base := time.Unix(1700000000, 0)
	sampler.collect(base)
	sampler.collect(base.Add(time.Second))
	before := mustCurrent(t, sampler)
	if before.Process.Threads != 7 || before.Process.OpenFDs != 3 {
		t.Fatalf("process stats = %+v, want threads 7 fds 3", before.Process)
	}

	ok = false
	sampler.collect(base.Add(2 * time.Second))
	after := mustCurrent(t, sampler)
	if after.Process.IOAvailable {
		t.Fatalf("failed process group reported IOAvailable = true")
	}
	if after.Process.Threads != 7 || after.Process.OpenFDs != 3 {
		t.Fatalf("failed process group lost last known threads/fds: %+v", after.Process)
	}
	if after.Health != model.HealthOK {
		t.Fatalf("failed process group changed host health to %q", after.Health)
	}
}

func TestLoadUnavailableIsReported(t *testing.T) {
	available := &fakeReader{load: func() (rawLoad, bool) { return rawLoad{Load1: 2}, true }}
	sampler := newTestSampler(t, available, Options{})
	sampler.collect(time.Unix(1700000000, 0))
	snapshot := mustCurrent(t, sampler)
	if !snapshot.Load.Available {
		t.Fatalf("Load.Available = false, want true")
	}
	requireClose(t, snapshot.Load.Load1, 2, "Load1")

	unavailable := &fakeReader{load: func() (rawLoad, bool) { return rawLoad{}, false }}
	failing := newTestSampler(t, unavailable, Options{})
	failing.collect(time.Unix(1700000000, 0))
	failed := mustCurrent(t, failing)
	if failed.Load.Available {
		t.Fatalf("failed load reported Available = true")
	}
	if failed.Health != model.HealthOK {
		t.Fatalf("failed load changed health to %q", failed.Health)
	}
}

// TestLivePlatformSmoke exercises the real gopsutil-backed reader once. It is
// the only test that touches the host; the deterministic coverage lives in the
// fake-reader tests above.
func TestLivePlatformSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live platform smoke test in short mode")
	}
	dataDir := t.TempDir()
	sampler := New(Options{Interval: 50 * time.Millisecond, DataDir: dataDir, Logger: testLogger()})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sampler.Start(ctx)
	defer sampler.Close()

	deadline := time.Now().Add(5 * time.Second)
	var snapshot model.SystemSnapshot
	for time.Now().Before(deadline) {
		current, ok := sampler.Current()
		if ok && current.CPU.Available && current.Memory.Available {
			snapshot = current
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !snapshot.CPU.Available {
		t.Fatalf("live CPU never became available (per-core counters missing)")
	}
	if len(snapshot.CPU.PerCore) == 0 {
		t.Fatalf("live CPU sample has no per-core readings")
	}
	if snapshot.Memory.TotalMB <= 0 || snapshot.Memory.UsedPercent <= 0 || snapshot.Memory.UsedPercent > 1 {
		t.Fatalf("live memory sample = %+v", snapshot.Memory)
	}
	if snapshot.DataDisk.TotalMB <= 0 {
		t.Fatalf("live data disk sample = %+v", snapshot.DataDisk)
	}

	info := sampler.StaticInfo()
	if info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Fatalf("StaticInfo OS/Arch = %q/%q, want %q/%q", info.OS, info.Arch, runtime.GOOS, runtime.GOARCH)
	}
	if info.CPUCores <= 0 || info.MemoryTotalMB <= 0 {
		t.Fatalf("StaticInfo = %+v, want positive cores and memory", info)
	}

	for _, warning := range Preflight(dataDir) {
		if warning.Level == "" || warning.Code == "" || warning.Message == "" {
			t.Fatalf("live Preflight returned an incomplete warning: %+v", warning)
		}
	}
}

func TestConcurrentAccessIsRaceFree(t *testing.T) {
	cpuFeed := &feed[[]rawCPUTimes]{samples: buildCPUSequence(2, [][]float64{{0, 0}, {0.5, 0.5}})}
	reader := &fakeReader{
		cpu: func() ([]rawCPUTimes, bool) { return cpuFeed.next(), true },
		memory: func() (rawMemory, bool) {
			return rawMemory{TotalBytes: 8 * 1024 * mib, UsedBytes: 2 * 1024 * mib}, true
		},
		swap: func() (rawSwap, bool) { return rawSwap{TotalBytes: 1024 * mib, UsedBytes: 128 * mib}, true },
		load: func() (rawLoad, bool) { return rawLoad{Load1: 0.5}, true },
		partitions: func() ([]rawPartition, bool) {
			return []rawPartition{{Mountpoint: "/data", Fstype: "ext4"}}, true
		},
		usage: func(string) (rawUsage, bool) {
			return rawUsage{TotalBytes: 100 * mib, UsedBytes: 50 * mib, FreeBytes: 50 * mib}, true
		},
		diskIO: func() ([]rawDiskIO, bool) {
			return []rawDiskIO{{Name: "sda", ReadBytes: 100, WriteBytes: 200, ReadCount: 1, WriteCount: 2}}, true
		},
		netIO: func() ([]rawNetIO, bool) {
			return []rawNetIO{{Name: "eth0", RecvBytes: 100, SendBytes: 200, RecvPackets: 1, SendPackets: 2}}, true
		},
		process: func() (rawProcess, bool) {
			return rawProcess{CPUSeconds: 1, CPUOK: true, RSSMB: 64, HeapBytes: 32 * mib, Goroutines: 10, Threads: 8, ThreadsOK: true, OpenFDs: 4, OpenFDsOK: true, ReadBytes: 100, WriteBytes: 200, IOOK: true}, true
		},
	}
	sampler := newTestSampler(t, reader, Options{Interval: 2 * time.Millisecond, DataDir: "/data/gostress"})
	sampler.loadStatic = func() model.HostInfo { return model.HostInfo{Hostname: "race"} }

	ctx, cancel := context.WithCancel(context.Background())
	sampler.Start(ctx)

	deadline := time.Now().Add(80 * time.Millisecond)
	var group sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for time.Now().Before(deadline) {
				sampler.Current()
				sampler.Series(7)
				channel, unsubscribe := sampler.Subscribe()
				select {
				case <-channel:
				default:
				}
				unsubscribe()
				unsubscribe()
				sampler.StaticInfo()
				runtime.Gosched()
			}
		}()
	}
	group.Wait()
	cancel()
	sampler.Close()

	if points := sampler.Series(0); len(points) > defaultWindow {
		t.Fatalf("series grew past the window: %d", len(points))
	}
}
