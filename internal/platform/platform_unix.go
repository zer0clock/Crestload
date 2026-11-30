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

// sysctlProbes are the kernel settings that decide whether a high-concurrency
// run can survive connection churn. Missing files are simply skipped.
var sysctlProbes = []struct{ key, path string }{
	{"somaxconn", "/proc/sys/net/core/somaxconn"},
	{"tcp_tw_reuse", "/proc/sys/net/ipv4/tcp_tw_reuse"},
	{"tcp_max_tw_buckets", "/proc/sys/net/ipv4/tcp_max_tw_buckets"},
	{"nf_conntrack_count", "/proc/sys/net/netfilter/nf_conntrack_count"},
	{"nf_conntrack_max", "/proc/sys/net/netfilter/nf_conntrack_max"},
	{"cgroup_cpu_max", "/sys/fs/cgroup/cpu.max"},
}

// containerMarkers identify a container runtime from the filesystem.
var containerMarkers = []string{"/.dockerenv", "/run/.containerenv"}

// File seams so tests can simulate container and kernel settings.
var (
	statFile     = os.Stat
	readFileText = os.ReadFile
)

// detectContainer reports whether the process runs inside a container.
func detectContainer() bool {
	for _, marker := range containerMarkers {
		if _, err := statFile(marker); err == nil {
			return true
		}
	}
	// cgroup v1 puts the container id in /proc/1/cgroup; v2 has a namespaced
	// root, so only the v1 style strings are decisive here.
	if data, err := readFileText("/proc/1/cgroup"); err == nil {
		text := string(data)
		if strings.Contains(text, "docker") || strings.Contains(text, "kubepods") ||
			strings.Contains(text, "containerd") || strings.Contains(text, "lxc") {
			return true
		}
	}
	return false
}

// readTrimmed reads a small file and returns its trimmed contents.
func readTrimmed(path string) (string, bool) {
	data, err := readFileText(path)
	if err != nil {
		return "", false
	}
	value := strings.TrimSpace(string(data))
	return value, value != ""
}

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

	lim.Container = detectContainer()
	lim.Detail["container"] = strconv.FormatBool(lim.Container)
	lim.Detail["gomaxprocs"] = strconv.Itoa(runtime.GOMAXPROCS(0))
	for _, probe := range sysctlProbes {
		if value, ok := readTrimmed(probe.path); ok {
			lim.Detail[probe.key] = value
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

// CPUSeconds returns the process CPU time (user+system) in seconds. It comes
// from getrusage(2), which advances every clock tick, unlike the runtime's
// /cpu/classes/* counters that only move when a GC cycle completes.
func CPUSeconds() (float64, bool) {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0, false
	}
	return timevalSeconds(usage.Utime) + timevalSeconds(usage.Stime), true
}

// timevalSeconds converts a getrusage time value to seconds.
func timevalSeconds(tv syscall.Timeval) float64 {
	return float64(tv.Sec) + float64(tv.Usec)/1e6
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
