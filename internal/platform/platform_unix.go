//go:build unix

package platform

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

const procPortRangePath = "/proc/sys/net/ipv4/ip_local_port_range"
const procStatmPath = "/proc/self/statm"

// Detect returns the Unix file descriptor limit and, when the kernel exposes
// it, the ephemeral port range.
func Detect() Limits {
	lim := Limits{Detail: map[string]string{}}

	var rlimit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rlimit); err != nil {
		lim.Detail["max_open_files_error"] = err.Error()
	} else {
		lim.MaxOpenFiles = clampUint64ToInt(rlimit.Cur)
		lim.Detail["max_open_files"] = strconv.Itoa(lim.MaxOpenFiles)
		if clamped := clampUint64ToInt(rlimit.Max); clamped != lim.MaxOpenFiles {
			lim.Detail["max_open_files_hard"] = strconv.Itoa(clamped)
		}
	}

	if start, end, ok := readPortRange(procPortRangePath); ok {
		lim.DynamicPorts = end - start + 1
		lim.Detail["dynamic_port_start"] = strconv.Itoa(start)
		lim.Detail["dynamic_port_end"] = strconv.Itoa(end)
		lim.Detail["dynamic_ports_source"] = procPortRangePath
	} else {
		// Missing or unreadable (e.g. non-Linux) means unknown.
		lim.DynamicPorts = 0
		lim.Detail["dynamic_ports_source"] = "unknown"
	}
	return lim
}

// readPortRange parses a file containing "<low> <high>" ephemeral ports.
func readPortRange(path string) (start, end int, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return 0, 0, false
	}
	low, errLow := strconv.Atoi(fields[0])
	high, errHigh := strconv.Atoi(fields[1])
	if errLow != nil || errHigh != nil || low < 0 || high < low || high > 65535 {
		return 0, 0, false
	}
	return low, high, true
}

// RSSMB returns the resident set size in mebibytes. It prefers
// /proc/self/statm and falls back to getrusage.
func RSSMB() float64 {
	var bytes uint64
	if runtime.GOOS == "linux" {
		if b, err := os.ReadFile(procStatmPath); err == nil {
			fields := strings.Fields(string(b))
			if len(fields) >= 2 {
				if pages, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					bytes = pages * uint64(os.Getpagesize())
				}
			}
		}
	}
	if bytes == 0 {
		var usage syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err == nil {
			bytes = rusageRSSBytes(uint64(usage.Maxrss))
		}
	}
	return float64(bytes) / (1024 * 1024)
}

// rusageRSSBytes converts getrusage(2) ru_maxrss to bytes. Linux and the BSDs
// report kilobytes, macOS reports bytes.
func rusageRSSBytes(maxrss uint64) uint64 {
	switch runtime.GOOS {
	case "darwin", "ios":
		return maxrss
	default:
		return maxrss * 1024
	}
}
