//go:build unix

package platform

import (
	"syscall"
	"testing"
)

// TestCPUSecondsIsMonotonic checks the getrusage source: it must report a
// usable counter and never go backwards between two reads.
func TestCPUSecondsIsMonotonic(t *testing.T) {
	first, ok := CPUSeconds()
	if !ok {
		t.Fatalf("CPUSeconds ok = false, want true on unix")
	}
	if first <= 0 {
		t.Fatalf("CPUSeconds = %v, want a positive process CPU time", first)
	}
	second, ok := CPUSeconds()
	if !ok {
		t.Fatalf("second CPUSeconds ok = false")
	}
	if second < first {
		t.Fatalf("CPUSeconds went backwards: %v then %v", first, second)
	}
}

func TestTimevalSeconds(t *testing.T) {
	cases := []struct {
		name string
		tv   syscall.Timeval
		want float64
	}{
		{"zero", syscall.Timeval{Sec: 0, Usec: 0}, 0},
		{"whole", syscall.Timeval{Sec: 2, Usec: 0}, 2},
		{"fraction", syscall.Timeval{Sec: 2, Usec: 500000}, 2.5},
		{"sub-second", syscall.Timeval{Sec: 0, Usec: 250000}, 0.25},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := timevalSeconds(testCase.tv); got != testCase.want {
				t.Fatalf("timevalSeconds = %v, want %v", got, testCase.want)
			}
		})
	}
}
