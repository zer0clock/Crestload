//go:build windows

package platform

import (
	"math"
	"syscall"
	"testing"
	"time"
)

// withProcessTimes replaces the GetProcessTimes seam for one test.
func withProcessTimes(t *testing.T, fn func(handle syscall.Handle, creation, exit, kernel, user *fileTime) uintptr) {
	t.Helper()
	original := getProcessTimes
	getProcessTimes = fn
	t.Cleanup(func() { getProcessTimes = original })
}

// withCurrentProcess replaces the process handle seam for one test.
func withCurrentProcess(t *testing.T, fn func() (syscall.Handle, error)) {
	t.Helper()
	original := getCurrentProcess
	getCurrentProcess = fn
	t.Cleanup(func() { getCurrentProcess = original })
}

func TestCPUSecondsSumsKernelAndUser(t *testing.T) {
	withCurrentProcess(t, func() (syscall.Handle, error) { return 7, nil })
	withProcessTimes(t, func(_ syscall.Handle, creation, exit, kernel, user *fileTime) uintptr {
		if creation == nil || exit == nil || kernel == nil || user == nil {
			t.Fatalf("GetProcessTimes received a nil out parameter")
		}
		*kernel = fileTime{LowDateTime: 10_000_000} // 1s in 100ns units
		*user = fileTime{LowDateTime: 5_000_000}    // 0.5s
		return 1
	})

	seconds, ok := CPUSeconds()
	if !ok {
		t.Fatalf("CPUSeconds ok = false, want true")
	}
	if math.Abs(seconds-1.5) > 1e-9 {
		t.Fatalf("CPUSeconds = %v, want 1.5", seconds)
	}
}

// TestCPUSecondsReadsTheRealProcess covers the production GetProcessTimes path:
// replacing the seam in every other test would leave it unexercised.
func TestCPUSecondsReadsTheRealProcess(t *testing.T) {
	first, ok := CPUSeconds()
	if !ok {
		t.Fatalf("CPUSeconds ok = false, want true for the current process")
	}
	if first < 0 {
		t.Fatalf("CPUSeconds = %v, want a non-negative CPU time", first)
	}

	// Windows refreshes process times on the scheduler quantum, so burn a
	// couple of them before checking the counter moves forward.
	deadline := time.Now().Add(80 * time.Millisecond)
	for time.Now().Before(deadline) {
	}

	second, ok := CPUSeconds()
	if !ok {
		t.Fatalf("second CPUSeconds ok = false")
	}
	if second < first {
		t.Fatalf("CPUSeconds went backwards: %v then %v", first, second)
	}
}

func TestCPUSecondsHandlesHighWord(t *testing.T) {
	fraction := fileTime{LowDateTime: 0, HighDateTime: 1}
	// 1<<32 in 100ns units is 429.4967296 seconds.
	if got := fraction.seconds(); math.Abs(got-429.4967296) > 1e-6 {
		t.Fatalf("seconds() = %v, want 429.4967296", got)
	}
}

func TestCPUSecondsFailsWhenProcessHandleFails(t *testing.T) {
	withCurrentProcess(t, func() (syscall.Handle, error) { return 0, syscall.EINVAL })
	if _, ok := CPUSeconds(); ok {
		t.Fatalf("CPUSeconds ok = true, want false when the handle lookup fails")
	}
}

func TestCPUSecondsFailsWhenProcessTimesFails(t *testing.T) {
	withCurrentProcess(t, func() (syscall.Handle, error) { return 3, nil })
	withProcessTimes(t, func(syscall.Handle, *fileTime, *fileTime, *fileTime, *fileTime) uintptr { return 0 })
	if _, ok := CPUSeconds(); ok {
		t.Fatalf("CPUSeconds ok = true, want false when GetProcessTimes fails")
	}
}
