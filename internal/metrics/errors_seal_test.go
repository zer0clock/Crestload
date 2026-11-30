package metrics

import (
	"strings"
	"testing"
	"time"
)

// TestErrorAggregateSealsRepeatedSamples covers the storm case: the same line
// repeated thousands of times must stop taking the capture lock instead of
// filling the sample list forever.
func TestErrorAggregateSealsRepeatedSamples(t *testing.T) {
	aggregate := newErrorAggregate("local_socket", "generator")
	now := time.Unix(1700000000, 0)

	for index := 0; index < 100; index++ {
		aggregate.record(now, "boom", "cannot assign requested address")
	}

	stat := aggregate.stat()
	if stat.Count != 100 {
		t.Fatalf("count = %d, want 100", stat.Count)
	}
	if strings.Count(stat.Sample, "cannot assign") != 1 {
		t.Fatalf("sample = %q, want one deduplicated line", stat.Sample)
	}
	if !aggregate.samplesSealed.Load() {
		t.Fatalf("samples were not sealed after %d attempts", maxSampleAttempts)
	}

	// Once sealed, a new distinct sample no longer takes the lock or lands.
	aggregate.record(now, "boom", "a different failure")
	if got := aggregate.stat().Sample; strings.Contains(got, "a different failure") {
		t.Fatalf("sealed aggregate still captured %q", got)
	}
}

// TestErrorAggregateSealsWhenSamplesFill keeps the ordinary path: three
// distinct samples fill the list and seal it.
func TestErrorAggregateSealsWhenSamplesFill(t *testing.T) {
	aggregate := newErrorAggregate("boom", "generator")
	now := time.Unix(1700000000, 0)
	for index := 0; index < maxErrorSamples; index++ {
		aggregate.record(now, "boom", "sample-"+string(rune('a'+index)))
	}
	if !aggregate.samplesSealed.Load() {
		t.Fatalf("samples were not sealed after %d distinct lines", maxErrorSamples)
	}
}
