package hostmon

import (
	"sort"

	"crestload/internal/model"
)

// This file converts raw cumulative counters into per-interval rates. Every
// function takes an explicit elapsed interval and degrades to Available=false
// when no trustworthy baseline exists (the first sample, a counter reset, or a
// failed platform read). Counter deltas that go backwards are clamped to zero,
// matching the v1.1 contract.

const (
	bytesPerMB = 1024 * 1024

	// topDeviceCount bounds the device/interface detail lists so a host with
	// dozens of NICs does not bloat every API response.
	topDeviceCount = 5
)

func bytesToMB(bytes uint64) float64 {
	return float64(bytes) / bytesPerMB
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func clampRange(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// counterDelta returns the non-negative difference of two cumulative counters.
func counterDelta(current, previous uint64) float64 {
	if current < previous {
		return 0
	}
	return float64(current - previous)
}

// computeCPU derives machine and per-core busy fractions from two cumulative
// cpu.Times(true) reads. Iowait is reported separately and excluded from busy,
// mirroring gopsutil's own CPU percentage calculation.
func computeCPU(previous, current []rawCPUTimes, elapsed float64, haveBaseline bool) model.SystemCPU {
	if !haveBaseline || elapsed <= 0 || len(current) == 0 {
		return model.SystemCPU{Available: false}
	}
	previousByName := make(map[string]rawCPUTimes, len(previous))
	for _, stat := range previous {
		previousByName[stat.Name] = stat
	}

	perCore := make([]float64, 0, len(current))
	var totalDelta, busyDelta, iowaitDelta float64
	for _, stat := range current {
		previousStat, ok := previousByName[stat.Name]
		if !ok {
			continue
		}
		delta := stat.total() - previousStat.total()
		if delta <= 0 {
			// Counter reset or no time passed for this CPU: report zero for
			// this core instead of fabricating load.
			perCore = append(perCore, 0)
			continue
		}
		idle := clampRange(stat.Idle-previousStat.Idle, 0, delta)
		iowait := clampRange(stat.Iowait-previousStat.Iowait, 0, delta)
		busy := clampRange(delta-idle-iowait, 0, delta)

		totalDelta += delta
		busyDelta += busy
		iowaitDelta += iowait
		perCore = append(perCore, clamp01(busy/delta))
	}
	if totalDelta <= 0 || len(perCore) == 0 {
		return model.SystemCPU{Available: false}
	}
	return model.SystemCPU{
		Total:     clamp01(busyDelta / totalDelta),
		PerCore:   perCore,
		IOWait:    clamp01(iowaitDelta / totalDelta),
		Available: true,
	}
}

// computeMemory converts one byte reading. A zero total (or a failed read) is
// reported as unavailable instead of a fake 0% reading.
func computeMemory(raw rawMemory, ok bool) model.SystemMemory {
	if !ok || raw.TotalBytes == 0 {
		return model.SystemMemory{Available: false}
	}
	used := raw.UsedBytes
	if used > raw.TotalBytes {
		used = raw.TotalBytes
	}
	return model.SystemMemory{
		TotalMB:     bytesToMB(raw.TotalBytes),
		UsedMB:      bytesToMB(used),
		AvailableMB: bytesToMB(raw.AvailableBytes),
		UsedPercent: clamp01(float64(used) / float64(raw.TotalBytes)),
		Available:   true,
	}
}

// computeSwap converts one swap reading. A successfully read host with no page
// file reports total 0, used 0, percent 0 and Available=true.
func computeSwap(raw rawSwap, ok bool) model.SystemSwap {
	if !ok {
		return model.SystemSwap{Available: false}
	}
	usedPercent := 0.0
	used := raw.UsedBytes
	if raw.TotalBytes > 0 {
		if used > raw.TotalBytes {
			used = raw.TotalBytes
		}
		usedPercent = clamp01(float64(used) / float64(raw.TotalBytes))
	}
	return model.SystemSwap{
		TotalMB:     bytesToMB(raw.TotalBytes),
		UsedMB:      bytesToMB(used),
		UsedPercent: usedPercent,
		Available:   true,
	}
}

func computeLoad(raw rawLoad, ok bool) model.SystemLoad {
	if !ok {
		return model.SystemLoad{Available: false}
	}
	return model.SystemLoad{
		Load1:     raw.Load1,
		Load5:     raw.Load5,
		Load15:    raw.Load15,
		Available: true,
	}
}

// diskUsageFromRaw renders one mounted filesystem for model.DiskUsage.
func diskUsageFromRaw(mount, filesystem string, raw rawUsage) model.DiskUsage {
	used := raw.UsedBytes
	if used > raw.TotalBytes {
		used = raw.TotalBytes
	}
	usedPercent := 0.0
	if raw.TotalBytes > 0 {
		usedPercent = clamp01(float64(used) / float64(raw.TotalBytes))
	}
	return model.DiskUsage{
		Mount:       mount,
		FS:          filesystem,
		TotalMB:     bytesToMB(raw.TotalBytes),
		UsedMB:      bytesToMB(used),
		FreeMB:      bytesToMB(raw.FreeBytes),
		UsedPercent: usedPercent,
	}
}

// computeDiskIO derives aggregate and per-device throughput from cumulative
// disk.IOCounters reads.
func computeDiskIO(previous map[string]rawDiskIO, current []rawDiskIO, elapsed float64, haveBaseline bool) model.DiskIOStats {
	if !haveBaseline || elapsed <= 0 || len(current) == 0 {
		return model.DiskIOStats{Available: false}
	}
	devices := make([]model.DiskDeviceIO, 0, len(current))
	var totalReadBytes, totalWriteBytes, totalReadOps, totalWriteOps float64
	matched := 0
	for _, counter := range current {
		previousCounter, ok := previous[counter.Name]
		if !ok {
			continue
		}
		matched++
		readBytes := counterDelta(counter.ReadBytes, previousCounter.ReadBytes)
		writeBytes := counterDelta(counter.WriteBytes, previousCounter.WriteBytes)
		readOps := counterDelta(counter.ReadCount, previousCounter.ReadCount)
		writeOps := counterDelta(counter.WriteCount, previousCounter.WriteCount)
		totalReadBytes += readBytes
		totalWriteBytes += writeBytes
		totalReadOps += readOps
		totalWriteOps += writeOps
		device := model.DiskDeviceIO{
			Device:    counter.Name,
			ReadMBps:  readBytes / elapsed / bytesPerMB,
			WriteMBps: writeBytes / elapsed / bytesPerMB,
			ReadIOPS:  readOps / elapsed,
			WriteIOPS: writeOps / elapsed,
		}
		if device.ReadMBps > 0 || device.WriteMBps > 0 || device.ReadIOPS > 0 || device.WriteIOPS > 0 {
			devices = append(devices, device)
		}
	}
	if matched == 0 {
		return model.DiskIOStats{Available: false}
	}
	sortDevices(devices)
	if len(devices) > topDeviceCount {
		devices = devices[:topDeviceCount]
	}
	return model.DiskIOStats{
		Available: true,
		ReadMBps:  totalReadBytes / elapsed / bytesPerMB,
		WriteMBps: totalWriteBytes / elapsed / bytesPerMB,
		ReadIOPS:  totalReadOps / elapsed,
		WriteIOPS: totalWriteOps / elapsed,
		Devices:   devices,
	}
}

// computeNetIO derives aggregate and per-interface throughput from cumulative
// net.IOCounters(true) reads.
func computeNetIO(previous map[string]rawNetIO, current []rawNetIO, elapsed float64, haveBaseline bool) model.NetIOStats {
	if !haveBaseline || elapsed <= 0 || len(current) == 0 {
		return model.NetIOStats{Available: false}
	}
	interfaces := make([]model.NetInterfaceIO, 0, len(current))
	var totalRecvBytes, totalSendBytes, totalRecvPackets, totalSendPackets float64
	matched := 0
	for _, counter := range current {
		previousCounter, ok := previous[counter.Name]
		if !ok {
			continue
		}
		matched++
		recvBytes := counterDelta(counter.RecvBytes, previousCounter.RecvBytes)
		sendBytes := counterDelta(counter.SendBytes, previousCounter.SendBytes)
		recvPackets := counterDelta(counter.RecvPackets, previousCounter.RecvPackets)
		sendPackets := counterDelta(counter.SendPackets, previousCounter.SendPackets)
		totalRecvBytes += recvBytes
		totalSendBytes += sendBytes
		totalRecvPackets += recvPackets
		totalSendPackets += sendPackets
		entry := model.NetInterfaceIO{
			Name:     counter.Name,
			RecvMBps: recvBytes / elapsed / bytesPerMB,
			SendMBps: sendBytes / elapsed / bytesPerMB,
			RecvPPS:  recvPackets / elapsed,
			SendPPS:  sendPackets / elapsed,
		}
		if entry.RecvMBps > 0 || entry.SendMBps > 0 || entry.RecvPPS > 0 || entry.SendPPS > 0 {
			interfaces = append(interfaces, entry)
		}
	}
	if matched == 0 {
		return model.NetIOStats{Available: false}
	}
	sort.SliceStable(interfaces, func(i, j int) bool {
		left := interfaces[i].RecvMBps + interfaces[i].SendMBps
		right := interfaces[j].RecvMBps + interfaces[j].SendMBps
		if left != right {
			return left > right
		}
		return interfaces[i].Name < interfaces[j].Name
	})
	if len(interfaces) > topDeviceCount {
		interfaces = interfaces[:topDeviceCount]
	}
	return model.NetIOStats{
		Available:  true,
		RecvMBps:   totalRecvBytes / elapsed / bytesPerMB,
		SendMBps:   totalSendBytes / elapsed / bytesPerMB,
		RecvPPS:    totalRecvPackets / elapsed,
		SendPPS:    totalSendPackets / elapsed,
		Interfaces: interfaces,
	}
}

func sortDevices(devices []model.DiskDeviceIO) {
	sort.SliceStable(devices, func(i, j int) bool {
		left := devices[i].ReadMBps + devices[i].WriteMBps
		right := devices[j].ReadMBps + devices[j].WriteMBps
		if left != right {
			return left > right
		}
		return devices[i].Device < devices[j].Device
	})
}

func diskIOMap(counters []rawDiskIO) map[string]rawDiskIO {
	out := make(map[string]rawDiskIO, len(counters))
	for _, counter := range counters {
		out[counter.Name] = counter
	}
	return out
}

func netIOMap(counters []rawNetIO) map[string]rawNetIO {
	out := make(map[string]rawNetIO, len(counters))
	for _, counter := range counters {
		out[counter.Name] = counter
	}
	return out
}
