package hostmon

import (
	"os"
	"runtime"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"crestload/internal/model"
)

// Static host call hooks. Production uses the gopsutil and os functions
// directly; tests replace them to exercise the fallback paths.
var (
	readHostInfo     = host.Info
	readHostUptime   = host.Uptime
	readCPUInfo      = cpu.Info
	readStaticMemory = mem.VirtualMemory
	readOSHostname   = os.Hostname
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
	if hostname, err := readOSHostname(); err == nil {
		info.Hostname = hostname
	}

	if hostInfo, err := readHostInfo(); err == nil && hostInfo != nil {
		if hostInfo.Hostname != "" {
			info.Hostname = hostInfo.Hostname
		}
		info.KernelVersion = hostInfo.KernelVersion
		info.UptimeSeconds = hostInfo.Uptime
	} else if uptime, uptimeErr := readHostUptime(); uptimeErr == nil {
		info.UptimeSeconds = uptime
	}

	if cpuInfo, err := readCPUInfo(); err == nil && len(cpuInfo) > 0 {
		info.CPUModel = cpuInfo[0].ModelName
	}

	if virtualMemory, err := readStaticMemory(); err == nil && virtualMemory != nil {
		info.MemoryTotalMB = bytesToMB(virtualMemory.Total)
	}
	return info
}
