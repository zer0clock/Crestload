package hostmon

import (
	"fmt"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"crestload/internal/model"
)

const (
	// dataDiskMinFreeRatio and dataDiskMinFreeMB are the v1.1 preflight floor
	// for the data directory volume: warn below 10% free or below 5 GiB.
	dataDiskMinFreeRatio = 0.10
	dataDiskMinFreeMB    = 5 * 1024
	// minAvailableMemoryMB warns when the machine has less than 1 GiB RAM left.
	minAvailableMemoryMB = 1024
)

// Package level hooks so tests can simulate disk and memory pressure without
// touching the real machine.
var (
	readPreflightDiskUsage     = disk.Usage
	readPreflightVirtualMemory = mem.VirtualMemory
)

// Preflight runs the non-blocking startup checks for host capacity: the data
// disk should keep 10% / 5 GiB free and the machine should have at least 1 GiB
// available memory. Problems are returned as warnings; Preflight never blocks a
// run.
func Preflight(dataDir string) []model.PreflightWarning {
	warnings := make([]model.PreflightWarning, 0, 2)

	if dataDir != "" {
		usage, err := readPreflightDiskUsage(dataDir)
		if err == nil && usage != nil && usage.Total > 0 {
			freePercent := float64(usage.Free) / float64(usage.Total)
			freeMB := bytesToMB(usage.Free)
			if freePercent < dataDiskMinFreeRatio || freeMB < dataDiskMinFreeMB {
				warnings = append(warnings, model.PreflightWarning{
					Level: "warn",
					Code:  "data_disk_low_space",
					Message: fmt.Sprintf(
						"数据目录 %s 所在磁盘剩余空间不足：可用 %.1f%%，约 %.2f GB（建议至少保留 %.0f%% 且 %.0f GB）",
						dataDir, freePercent*100, freeMB/1024, dataDiskMinFreeRatio*100, float64(dataDiskMinFreeMB)/1024),
				})
			}
		}
	}

	if virtualMemory, err := readPreflightVirtualMemory(); err == nil && virtualMemory != nil && virtualMemory.Total > 0 {
		availableMB := bytesToMB(virtualMemory.Available)
		if availableMB < minAvailableMemoryMB {
			warnings = append(warnings, model.PreflightWarning{
				Level: "warn",
				Code:  "memory_low",
				Message: fmt.Sprintf(
					"可用内存不足：当前约 %.2f GB，低于建议的 %.0f GB；压测可能因内存压力提前失真",
					availableMB/1024, float64(minAvailableMemoryMB)/1024),
			})
		}
	}
	return warnings
}
