package hostmon

import (
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"crestload/internal/model"
)

// collect takes one sample, updates sampler state and publishes it. The whole
// sample is serialized under s.mu so Current/Series/Subscribe always observe a
// consistent snapshot; a panic is recovered by safeSample (or the caller).
func (s *Sampler) collect(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}

	elapsed := 0.0
	haveBaseline := false
	if s.haveBaseline {
		elapsed = now.Sub(s.baselineAt).Seconds()
		haveBaseline = elapsed > 0
	}

	snapshot := model.SystemSnapshot{SampledAt: now}

	if cpus, ok := s.readRaw.CPU(); ok {
		snapshot.CPU = computeCPU(s.prevCPU, cpus, elapsed, haveBaseline)
		s.prevCPU = cpus
	} else {
		snapshot.CPU = model.SystemCPU{Available: false}
		s.prevCPU = nil
	}

	memory, memoryOK := s.readRaw.Memory()
	snapshot.Memory = computeMemory(memory, memoryOK)

	swap, swapOK := s.readRaw.Swap()
	snapshot.Swap = computeSwap(swap, swapOK)

	loadStat, loadOK := s.readRaw.Load()
	snapshot.Load = computeLoad(loadStat, loadOK)

	s.refreshDiskUsageLocked(now)
	snapshot.Disks = s.cachedDisks
	snapshot.DataDisk = s.cachedDataDisk

	if counters, ok := s.readRaw.DiskIO(); ok {
		snapshot.DiskIO = computeDiskIO(s.prevDiskIO, counters, elapsed, haveBaseline)
		s.prevDiskIO = diskIOMap(counters)
	} else {
		snapshot.DiskIO = model.DiskIOStats{Available: false}
		s.prevDiskIO = nil
	}

	if counters, ok := s.readRaw.NetIO(); ok {
		snapshot.NetIO = computeNetIO(s.prevNetIO, counters, elapsed, haveBaseline)
		s.prevNetIO = netIOMap(counters)
	} else {
		snapshot.NetIO = model.NetIOStats{Available: false}
		s.prevNetIO = nil
	}

	process, processOK := s.readRaw.Process()
	snapshot.Process = s.updateProcessLocked(process, processOK, elapsed, haveBaseline)

	evaluateHealth(&snapshot)

	s.current = snapshot
	s.haveCurrent = true
	s.appendPointLocked(snapshot)
	s.publishLocked(snapshot)
	s.baselineAt = now
	s.haveBaseline = true
}

// Current returns a deep copy of the latest snapshot. ok is false until the
// first sample has completed.
func (s *Sampler) Current() (model.SystemSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.haveCurrent {
		return model.SystemSnapshot{}, false
	}
	return cloneSnapshot(s.current), true
}

// Series returns up to limit most recent points in ascending time order.
// limit<=0 returns everything retained (at most Window points).
func (s *Sampler) Series(limit int) []model.SystemPoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	retained := len(s.series)
	if retained == 0 {
		return []model.SystemPoint{}
	}
	if limit <= 0 || limit > retained {
		limit = retained
	}
	points := make([]model.SystemPoint, limit)
	copy(points, s.series[retained-limit:])
	return points
}

// Subscribe returns a buffered channel of future snapshots plus an idempotent
// unsubscribe function. The sampling loop never blocks on a consumer: when the
// buffer is full the oldest snapshot is dropped. The channel is closed by
// unsubscribe and by Close.
func (s *Sampler) Subscribe() (<-chan model.SystemSnapshot, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	channel := make(chan model.SystemSnapshot, subscriberBuffer)
	if s.closed {
		close(channel)
		return channel, func() {}
	}

	id := s.nextSubscriberID
	s.nextSubscriberID++
	subscription := &subscriber{ch: channel}
	s.subscribers[id] = subscription

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			current, ok := s.subscribers[id]
			if !ok || current != subscription {
				return
			}
			delete(s.subscribers, id)
			close(channel)
		})
	}
	return channel, unsubscribe
}

// StaticInfo returns cached host information. The underlying platform reads run
// once; failures leave fields empty/zero instead of failing.
func (s *Sampler) StaticInfo() model.HostInfo {
	s.staticOnce.Do(func() {
		loader := s.loadStatic
		if loader == nil {
			loader = readStaticHostInfo
		}
		s.static = loader()
	})
	return s.static
}

// publishLocked fans the snapshot out to every subscriber without blocking.
// Each subscriber gets its own copy because consumers may retain the value.
func (s *Sampler) publishLocked(snapshot model.SystemSnapshot) {
	for _, subscription := range s.subscribers {
		copied := cloneSnapshot(snapshot)
		select {
		case subscription.ch <- copied:
		default:
			// Slow consumer: drop the oldest buffered snapshot and retry once.
			select {
			case <-subscription.ch:
			default:
			}
			select {
			case subscription.ch <- copied:
			default:
			}
		}
	}
}

// appendPointLocked projects the snapshot into the compact chart series and
// keeps the ring bounded at Window points.
func (s *Sampler) appendPointLocked(snapshot model.SystemSnapshot) {
	point := model.SystemPoint{
		T:                   snapshot.SampledAt.Unix(),
		SystemCPU:           snapshot.CPU.Total,
		MemoryUsedPercent:   snapshot.Memory.UsedPercent,
		SwapUsedPercent:     snapshot.Swap.UsedPercent,
		DiskReadMBps:        snapshot.DiskIO.ReadMBps,
		DiskWriteMBps:       snapshot.DiskIO.WriteMBps,
		DiskReadIOPS:        snapshot.DiskIO.ReadIOPS,
		DiskWriteIOPS:       snapshot.DiskIO.WriteIOPS,
		NetRecvMBps:         snapshot.NetIO.RecvMBps,
		NetSendMBps:         snapshot.NetIO.SendMBps,
		DataDiskUsedPercent: snapshot.DataDisk.UsedPercent,
		ProcessRSSMB:        snapshot.Process.RSSMB,
		ProcessHeapMB:       snapshot.Process.HeapMB,
		Goroutines:          snapshot.Process.Goroutines,
	}
	if len(s.series) >= s.window {
		copy(s.series, s.series[len(s.series)-s.window+1:])
		s.series = s.series[:s.window-1]
	}
	s.series = append(s.series, point)
}

// updateProcessLocked turns the raw process reading into model.ProcessStats.
// Each sub-counter is independently tolerated: failed thread/fd reads keep the
// last known value and failed I/O reads force IOUavailable=false.
func (s *Sampler) updateProcessLocked(raw rawProcess, ok bool, elapsed float64, haveBaseline bool) model.ProcessStats {
	previous := s.lastProcess
	if !ok {
		return model.ProcessStats{
			Threads:     previous.Threads,
			OpenFDs:     previous.OpenFDs,
			IOAvailable: false,
		}
	}

	stats := model.ProcessStats{
		RSSMB:      raw.RSSMB,
		HeapMB:     bytesToMB(raw.HeapBytes),
		Goroutines: raw.Goroutines,
		Threads:    previous.Threads,
		OpenFDs:    previous.OpenFDs,
	}
	if raw.ThreadsOK {
		stats.Threads = raw.Threads
	}
	if raw.OpenFDsOK {
		stats.OpenFDs = raw.OpenFDs
	}

	if haveBaseline && raw.CPUOK && s.havePrevProcessCPU && elapsed > 0 {
		delta := raw.CPUSeconds - s.prevProcessCPUSeconds
		if delta < 0 {
			delta = 0
		}
		// Normalize to the whole machine (0..1) like SystemCPU.Total so the
		// two numbers are directly comparable, and keep the absolute core count
		// so clamping cannot hide a saturated generator.
		cores := delta / elapsed
		stats.CPUCores = cores
		stats.CPUPercent = clamp01(cores / float64(s.numCPU))
	}

	if haveBaseline && raw.IOOK && s.havePrevProcessIO && elapsed > 0 {
		stats.IOAvailable = true
		stats.ReadMBps = counterDelta(raw.ReadBytes, s.prevProcessReadBytes) / elapsed / bytesPerMB
		stats.WriteMBps = counterDelta(raw.WriteBytes, s.prevProcessWriteBytes) / elapsed / bytesPerMB
	}

	if raw.CPUOK {
		s.prevProcessCPUSeconds = raw.CPUSeconds
		s.havePrevProcessCPU = true
	} else {
		s.havePrevProcessCPU = false
	}
	if raw.IOOK {
		s.prevProcessReadBytes = raw.ReadBytes
		s.prevProcessWriteBytes = raw.WriteBytes
		s.havePrevProcessIO = true
	} else {
		s.havePrevProcessIO = false
	}

	s.lastProcess = stats
	return stats
}

// refreshDiskUsageLocked rebuilds the partition usage list and the data-disk
// usage at most every diskRefreshInterval. A failed partition enumeration
// clears the list; individual usage failures are skipped.
func (s *Sampler) refreshDiskUsageLocked(now time.Time) {
	if s.haveDiskCache && now.Sub(s.lastDiskRefresh) < diskRefreshInterval {
		return
	}
	s.haveDiskCache = true
	s.lastDiskRefresh = now

	partitions, partitionsOK := s.readRaw.Partitions()
	if !partitionsOK && len(partitions) == 0 {
		partitions = nil
	}

	disks := make([]model.DiskUsage, 0, len(partitions))
	for _, partition := range partitions {
		if partition.Mountpoint == "" {
			continue
		}
		usage, ok := s.readRaw.Usage(partition.Mountpoint)
		if !ok {
			continue
		}
		disks = append(disks, diskUsageFromRaw(displayMount(partition.Mountpoint), partition.Fstype, usage))
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].Mount < disks[j].Mount })
	s.cachedDisks = disks
	s.cachedDataDisk = s.readDataDiskLocked(partitions)
}

// readDataDiskLocked samples the volume that holds DataDir separately from the
// partition list, as required by the contract.
func (s *Sampler) readDataDiskLocked(partitions []rawPartition) model.DiskUsage {
	dataDir := strings.TrimSpace(s.opts.DataDir)
	if dataDir == "" {
		return model.DiskUsage{}
	}
	usage, ok := s.readRaw.Usage(dataDir)
	if !ok {
		return model.DiskUsage{}
	}
	mount, filesystem := dataDirVolume(dataDir, partitions)
	return diskUsageFromRaw(mount, filesystem, usage)
}

// dataDirVolume picks the mounted volume that contains dataDir, preferring the
// longest matching mountpoint. It falls back to the data directory itself so the
// API still has a label when enumeration failed.
func dataDirVolume(dataDir string, partitions []rawPartition) (string, string) {
	target := comparablePath(dataDir)
	bestMount := ""
	bestFilesystem := ""
	for _, partition := range partitions {
		if partition.Mountpoint == "" {
			continue
		}
		mount := comparablePath(partition.Mountpoint)
		if mount == "" {
			continue
		}
		if target == mount || strings.HasPrefix(target, mount+"/") {
			if len(mount) > len(comparablePath(bestMount)) {
				bestMount = partition.Mountpoint
				bestFilesystem = partition.Fstype
			}
		}
	}
	if bestMount == "" {
		return displayMount(dataDir), ""
	}
	return displayMount(bestMount), bestFilesystem
}

// comparablePath normalizes a path for prefix comparison.
func comparablePath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	normalized := filepath.ToSlash(filepath.Clean(path))
	if len(normalized) > 1 {
		normalized = strings.TrimRight(normalized, "/")
	}
	if runtime.GOOS == "windows" {
		normalized = strings.ToLower(normalized)
	}
	return normalized
}

// displayMount renders a mountpoint for the API. Drive roots lose their
// trailing separator (C:\ becomes C:) to match the v1.1 contract example;
// other paths keep their native separators.
func displayMount(mount string) string {
	mount = strings.TrimSpace(mount)
	if mount == "" {
		return ""
	}
	trimmed := strings.TrimRight(mount, "\\/")
	if trimmed == "" {
		return mount
	}
	return trimmed
}

// cloneSnapshot deep copies every slice so callers can never mutate sampler
// state (the contract requires Current to hand out a deep copy).
func cloneSnapshot(snapshot model.SystemSnapshot) model.SystemSnapshot {
	out := snapshot
	if snapshot.Warnings != nil {
		out.Warnings = make([]string, len(snapshot.Warnings))
		copy(out.Warnings, snapshot.Warnings)
	}
	if snapshot.CPU.PerCore != nil {
		out.CPU.PerCore = make([]float64, len(snapshot.CPU.PerCore))
		copy(out.CPU.PerCore, snapshot.CPU.PerCore)
	}
	if snapshot.Disks != nil {
		out.Disks = make([]model.DiskUsage, len(snapshot.Disks))
		copy(out.Disks, snapshot.Disks)
	}
	if snapshot.DiskIO.Devices != nil {
		out.DiskIO.Devices = make([]model.DiskDeviceIO, len(snapshot.DiskIO.Devices))
		copy(out.DiskIO.Devices, snapshot.DiskIO.Devices)
	}
	if snapshot.NetIO.Interfaces != nil {
		out.NetIO.Interfaces = make([]model.NetInterfaceIO, len(snapshot.NetIO.Interfaces))
		copy(out.NetIO.Interfaces, snapshot.NetIO.Interfaces)
	}
	return out
}
