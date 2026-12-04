// Package version exposes build-time version information.
package version

import "runtime"

// These variables are overridden at build time with -ldflags "-X".
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

// GoVersion returns the Go toolchain that built the binary.
func GoVersion() string { return runtime.Version() }

// String returns a human readable version line.
func String() string {
	return "Crestload " + Version + " (" + Commit + ", " + BuildDate + ", " + GoVersion() + ")"
}
