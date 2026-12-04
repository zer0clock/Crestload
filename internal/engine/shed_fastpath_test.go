package engine

import (
	"testing"

	"crestload/internal/model"
)

// TestShedSuccessOnACleanGateIsFree covers the fast path: a healthy run must
// not write the shared gate state on every request.
func TestShedSuccessOnACleanGateIsFree(t *testing.T) {
	gate := newShedGate()
	for index := 0; index < 100; index++ {
		gate.record(model.OutcomeSuccess, "")
	}
	if gate.failures.Load() != 0 || gate.openUntil.Load() != 0 {
		t.Fatalf("clean gate was written: failures=%d until=%d", gate.failures.Load(), gate.openUntil.Load())
	}
}
