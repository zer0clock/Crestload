//go:build !windows && !unix

package platform

// Detect returns empty limits on platforms without a dedicated implementation.
func Detect() Limits {
	return Limits{Detail: map[string]string{"supported": "false"}}
}

// RSSMB returns 0 when RSS is unavailable.
func RSSMB() float64 { return 0 }
