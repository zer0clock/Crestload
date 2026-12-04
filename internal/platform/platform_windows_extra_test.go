//go:build windows

package platform

import (
	"syscall"
	"testing"
	"unsafe"
)

// withRegistryReader replaces the registry seam for one test.
func withRegistryReader(t *testing.T, reader func(subkey, name string) (uint32, error)) {
	t.Helper()
	original := readRegistryValue
	readRegistryValue = reader
	t.Cleanup(func() { readRegistryValue = original })
}

func TestDetectUsesConfiguredRegistryRange(t *testing.T) {
	withRegistryReader(t, func(subkey, name string) (uint32, error) {
		if subkey != regPathTCPIP {
			t.Fatalf("registry subkey = %q, want %q", subkey, regPathTCPIP)
		}
		switch name {
		case regDynamicPortRangeStartPort:
			return 50000, nil
		case regDynamicPortRangeNumberOfPorts:
			return 1000, nil
		default:
			return 0, syscall.EINVAL
		}
	})

	limits := Detect()
	if limits.DynamicPorts != 1000 {
		t.Fatalf("DynamicPorts = %d, want 1000", limits.DynamicPorts)
	}
	if got := limits.Detail["dynamic_port_start"]; got != "50000" {
		t.Fatalf("dynamic_port_start = %q, want 50000", got)
	}
	if got := limits.Detail["dynamic_port_end"]; got != "50999" {
		t.Fatalf("dynamic_port_end = %q, want 50999", got)
	}
	if got := limits.Detail["dynamic_ports_source"]; got != "registry" {
		t.Fatalf("dynamic_ports_source = %q, want registry", got)
	}
	if limits.MaxOpenFiles != 0 || limits.Detail["max_open_files"] != "unlimited" {
		t.Fatalf("handle limit = %d/%q, want 0/unlimited", limits.MaxOpenFiles, limits.Detail["max_open_files"])
	}
}

func TestDetectFallsBackWhenRegistryRangeUnusable(t *testing.T) {
	scenarios := []struct {
		name   string
		reader func(subkey, name string) (uint32, error)
	}{
		{
			name: "start read error",
			reader: func(subkey, name string) (uint32, error) {
				if name == regDynamicPortRangeNumberOfPorts {
					return 1000, nil
				}
				return 0, syscall.EINVAL
			},
		},
		{
			name: "count read error",
			reader: func(subkey, name string) (uint32, error) {
				if name == regDynamicPortRangeStartPort {
					return 50000, nil
				}
				return 0, syscall.EINVAL
			},
		},
		{
			name: "zero count",
			reader: func(subkey, name string) (uint32, error) {
				if name == regDynamicPortRangeStartPort {
					return 50000, nil
				}
				return 0, nil
			},
		},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			withRegistryReader(t, scenario.reader)
			limits := Detect()
			if limits.DynamicPorts != defaultDynamicPorts {
				t.Fatalf("DynamicPorts = %d, want default %d", limits.DynamicPorts, defaultDynamicPorts)
			}
			if got := limits.Detail["dynamic_port_start"]; got != "49152" {
				t.Fatalf("dynamic_port_start = %q, want 49152", got)
			}
			if got := limits.Detail["dynamic_port_end"]; got != "65535" {
				t.Fatalf("dynamic_port_end = %q, want 65535", got)
			}
			if got := limits.Detail["dynamic_ports_source"]; got != "default" {
				t.Fatalf("dynamic_ports_source = %q, want default", got)
			}
		})
	}
}

func TestReadRegistryDWORDReadsExistingDWORD(t *testing.T) {
	// ClearPageFileAtShutdown is a REG_DWORD on every supported Windows version;
	// its value is machine dependent, so only the successful typed read matters.
	value, err := readRegistryDWORD(
		`SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management`,
		"ClearPageFileAtShutdown")
	if err != nil {
		t.Fatalf("readRegistryDWORD(DWORD value) error = %v", err)
	}
	_ = value
}

func TestReadRegistryDWORDRejectsNonDWORDValue(t *testing.T) {
	// ComputerName is a REG_SZ on every supported Windows version.
	if _, err := readRegistryDWORD(
		`SYSTEM\CurrentControlSet\Control\ComputerName\ActiveComputerName`,
		"ComputerName"); err == nil {
		t.Fatal("readRegistryDWORD(REG_SZ value) returned no error")
	}
}

func TestReadRegistryDWORDRejectsNonDWORDType(t *testing.T) {
	original := queryRegistryValue
	queryRegistryValue = func(handle syscall.Handle, name *uint16, reserved *uint32, valueType *uint32, data *byte, size *uint32) error {
		*valueType = 1 // REG_SZ: a successful query of the wrong value type.
		*size = 2
		return nil
	}
	t.Cleanup(func() { queryRegistryValue = original })

	_, err := readRegistryDWORD(regPathTCPIP, regDynamicPortRangeStartPort)
	if err != syscall.EINVAL {
		t.Fatalf("readRegistryDWORD(non-DWORD type) error = %v, want EINVAL", err)
	}
}

func TestReadRegistryDWORDMissingSubkey(t *testing.T) {
	if _, err := readRegistryDWORD(`SYSTEM\CrestloadNoSuchSubkeyForTest`, "Any"); err == nil {
		t.Fatal("readRegistryDWORD(missing subkey) returned no error")
	}
}

// withProcessMemorySeams replaces the RSSMB platform seams for one test.
func withProcessMemorySeams(
	t *testing.T,
	currentProcess func() (syscall.Handle, error),
	k32 func(handle syscall.Handle, counters *processMemoryCounters) uintptr,
	psapi func(handle syscall.Handle, counters *processMemoryCounters) uintptr,
) {
	t.Helper()
	originalCurrent, originalK32, originalPSAPI := getCurrentProcess, k32GetProcessMemoryInfo, psapiGetProcessMemoryInfo
	getCurrentProcess, k32GetProcessMemoryInfo, psapiGetProcessMemoryInfo = currentProcess, k32, psapi
	t.Cleanup(func() {
		getCurrentProcess, k32GetProcessMemoryInfo, psapiGetProcessMemoryInfo = originalCurrent, originalK32, originalPSAPI
	})
}

func TestRSSMBGetCurrentProcessFailure(t *testing.T) {
	withProcessMemorySeams(
		t,
		func() (syscall.Handle, error) { return 0, syscall.EINVAL },
		func(syscall.Handle, *processMemoryCounters) uintptr {
			t.Fatal("K32GetProcessMemoryInfo called after GetCurrentProcess failed")
			return 0
		},
		func(syscall.Handle, *processMemoryCounters) uintptr {
			t.Fatal("psapi GetProcessMemoryInfo called after GetCurrentProcess failed")
			return 0
		},
	)
	if got := RSSMB(); got != 0 {
		t.Fatalf("RSSMB() = %v, want 0 when GetCurrentProcess fails", got)
	}
}

func TestRSSMBFallsBackToPSAPI(t *testing.T) {
	withProcessMemorySeams(
		t,
		func() (syscall.Handle, error) { return 7, nil },
		func(handle syscall.Handle, counters *processMemoryCounters) uintptr {
			if handle != 7 {
				t.Fatalf("K32 handle = %d, want 7", handle)
			}
			if counters.CB == 0 {
				t.Fatal("K32 counters.CB was not initialized")
			}
			return 0
		},
		func(handle syscall.Handle, counters *processMemoryCounters) uintptr {
			if handle != 7 {
				t.Fatalf("psapi handle = %d, want 7", handle)
			}
			counters.WorkingSetSize = 3 * 1024 * 1024
			return 1
		},
	)
	if got := RSSMB(); got != 3 {
		t.Fatalf("RSSMB() = %v, want 3 from the psapi fallback", got)
	}
}

func TestPSAPIGetProcessMemoryInfoDirect(t *testing.T) {
	handle, err := syscall.GetCurrentProcess()
	if err != nil {
		t.Fatalf("GetCurrentProcess: %v", err)
	}
	var counters processMemoryCounters
	counters.CB = uint32(unsafe.Sizeof(counters))
	if ok := psapiGetProcessMemoryInfo(handle, &counters); ok == 0 {
		t.Fatal("psapi GetProcessMemoryInfo failed for the current process")
	}
	if counters.WorkingSetSize == 0 {
		t.Fatal("psapi WorkingSetSize = 0, want > 0")
	}
}

func TestRSSMBAllSourcesFail(t *testing.T) {
	withProcessMemorySeams(
		t,
		func() (syscall.Handle, error) { return 1, nil },
		func(handle syscall.Handle, counters *processMemoryCounters) uintptr {
			counters.WorkingSetSize = 99 * 1024 * 1024
			return 0
		},
		func(syscall.Handle, *processMemoryCounters) uintptr { return 0 },
	)
	if got := RSSMB(); got != 0 {
		t.Fatalf("RSSMB() = %v, want 0 when both memory info calls fail", got)
	}
}
