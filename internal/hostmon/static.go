package hostmon

import (
	"os"
	"runtime"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"gostress/internal/model"
)

// readStaticHostInfo loads the static host description once. Each platform call
// is best effort: a failure leaves the corresponding field empty or zero rather
// than failing the whole snapshot.
func readStaticHostInfo() model.HostInfo {
	info := model.HostInfo{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		CPUCores: runtime.NumCPU(),
	}
	if hostname, err := os.Hostname(); err == nil {
		info.Hostname = hostname
	}

	if hostInfo, err := host.Info(); err == nil && hostInfo != nil {
		if hostInfo.Hostname != "" {
			info.Hostname = hostInfo.Hostname
		}
		info.KernelVersion = hostInfo.KernelVersion
		info.UptimeSeconds = hostInfo.Uptime
	} else if uptime, uptimeErr := host.Uptime(); uptimeErr == nil {
		info.UptimeSeconds = uptime
	}

	if cpuInfo, err := cpu.Info(); err == nil && len(cpuInfo) > 0 {
		info.CPUModel = cpuInfo[0].ModelName
	}

	if virtualMemory, err := mem.VirtualMemory(); err == nil && virtualMemory != nil {
		info.MemoryTotalMB = bytesToMB(virtualMemory.Total)
	}
	return info
}
