// Package platform reports OS level resource limits that affect how many
// concurrent connections a load generator can sustain. Implementations are
// build tagged: platform_windows.go, platform_unix.go and platform_other.go.
package platform

// Limits describes the resources available to the current process.
type Limits struct {
	// DynamicPorts is the number of ephemeral ports available for outbound
	// connections. Zero means unknown.
	DynamicPorts int
	// MaxOpenFiles is the soft limit for file descriptors/handles. Zero means
	// the platform does not expose (or does not enforce) a per-process limit.
	MaxOpenFiles int
	// Container reports whether the process appears to run inside a container,
	// where bridge networking adds NAT and conntrack to every connection.
	Container bool
	// Detail carries human readable context such as the concrete port range
	// and where the values came from.
	Detail map[string]string
}

// clampUint64ToInt converts v to int, saturating at the platform int range.
func clampUint64ToInt(v uint64) int {
	maxInt := uint64(^uint(0) >> 1)
	if v > maxInt {
		return int(maxInt)
	}
	return int(v)
}
