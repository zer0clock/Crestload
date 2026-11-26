//go:build windows

package platform

import (
	"strconv"
	"syscall"
	"unsafe"
)

const (
	regPathTCPIP                     = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters`
	regDynamicPortRangeStartPort     = "DynamicPortRangeStartPort"
	regDynamicPortRangeNumberOfPorts = "DynamicPortRangeNumberOfPorts"

	defaultDynamicPortStart = 49152
	defaultDynamicPorts     = 16384 // 49152..65535

	hkeyLocalMachine = 0x80000002
	keyRead          = 0x20019
	regDWORD         = 4
)

// Detect returns the Windows dynamic port range and handle limits.
//
// The dynamic port range is read from
// HKLM\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters. When the values
// are not configured (the common case on modern Windows, which uses the
// standard range implicitly) the documented default 49152/16384 is used.
// Windows does not impose a low per-process handle limit, so MaxOpenFiles is 0.
func Detect() Limits {
	lim := Limits{Detail: map[string]string{}}

	start, startErr := readRegistryDWORD(regPathTCPIP, regDynamicPortRangeStartPort)
	count, countErr := readRegistryDWORD(regPathTCPIP, regDynamicPortRangeNumberOfPorts)
	if startErr == nil && countErr == nil && count > 0 {
		lim.DynamicPorts = int(count)
		lim.Detail["dynamic_port_start"] = strconv.FormatUint(uint64(start), 10)
		lim.Detail["dynamic_port_end"] = strconv.FormatUint(uint64(start+count-1), 10)
		lim.Detail["dynamic_ports_source"] = "registry"
	} else {
		lim.DynamicPorts = defaultDynamicPorts
		lim.Detail["dynamic_port_start"] = strconv.Itoa(defaultDynamicPortStart)
		lim.Detail["dynamic_port_end"] = strconv.Itoa(defaultDynamicPortStart + defaultDynamicPorts - 1)
		lim.Detail["dynamic_ports_source"] = "default"
	}

	lim.MaxOpenFiles = 0
	lim.Detail["max_open_files"] = "unlimited"
	return lim
}

// readRegistryDWORD reads a REG_DWORD value below HKEY_LOCAL_MACHINE.
func readRegistryDWORD(subkey, name string) (uint32, error) {
	var handle syscall.Handle
	err := syscall.RegOpenKeyEx(hkeyLocalMachine, syscall.StringToUTF16Ptr(subkey), 0, keyRead, &handle)
	if err != nil {
		return 0, err
	}
	defer syscall.RegCloseKey(handle)

	var (
		valueType uint32
		size      uint32 = 4
		value     uint32
	)
	err = syscall.RegQueryValueEx(handle, syscall.StringToUTF16Ptr(name), nil, &valueType, (*byte)(unsafe.Pointer(&value)), &size)
	if err != nil {
		return 0, err
	}
	if valueType != regDWORD {
		return 0, syscall.EINVAL
	}
	return value, nil
}

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	psapi                       = syscall.NewLazyDLL("psapi.dll")
	procK32GetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	procGetProcessMemoryInfo    = psapi.NewProc("GetProcessMemoryInfo")
)

// processMemoryCounters mirrors PROCESS_MEMORY_COUNTERS from psapi.h.
type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// RSSMB returns the process working set in mebibytes.
func RSSMB() float64 {
	var counters processMemoryCounters
	counters.CB = uint32(unsafe.Sizeof(counters))
	handle, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	ok, _, _ := procK32GetProcessMemoryInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&counters)), unsafe.Sizeof(counters))
	if ok == 0 {
		// K32GetProcessMemoryInfo exists since Windows 7; fall back to psapi.
		ok, _, _ = procGetProcessMemoryInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&counters)), unsafe.Sizeof(counters))
	}
	if ok == 0 {
		return 0
	}
	return float64(counters.WorkingSetSize) / (1024 * 1024)
}
