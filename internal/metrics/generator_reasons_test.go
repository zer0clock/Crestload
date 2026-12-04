package metrics

import (
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

// TestLocalSocketErrorsSurfaceThePortExhaustionReason covers the diagnosis that
// turns a pile of "cannot assign requested address" errors into an explicit,
// machine readable cause.
func TestLocalSocketErrorsSurfaceThePortExhaustionReason(t *testing.T) {
	collector, base := newTestCollector(t)

	collector.RecordError("local_socket", "generator", "dial tcp: connect: cannot assign requested address", "")
	collector.RecordError("timeout", "target", "context deadline exceeded", "")
	collector.RecordError("local_socket", "generator", "dial tcp: connect: cannot assign requested address", "")

	if got := collector.LocalSocketErrors(); got != 2 {
		t.Fatalf("LocalSocketErrors = %d, want 2 (target errors must not count)", got)
	}

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Quality.GeneratorReasons) != 1 || snapshot.Quality.GeneratorReasons[0] != reasonEphemeralPortExhaustion {
		t.Fatalf("generator reasons = %v, want [%s]", snapshot.Quality.GeneratorReasons, reasonEphemeralPortExhaustion)
	}
	notes := strings.Join(snapshot.Quality.Notes, " ")
	if !strings.Contains(notes, "local_socket") {
		t.Fatalf("notes = %q, want the local_socket count", notes)
	}
}

// TestNoReasonsOnACleanRun keeps the fields empty unless something happened.
func TestNoReasonsOnACleanRun(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordError("timeout", "target", "slow", "")
	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Quality.GeneratorReasons) != 0 {
		t.Fatalf("generator reasons = %v, want none", snapshot.Quality.GeneratorReasons)
	}
}

// TestShedIterationsAreReported makes deliberate backoff visible.
func TestShedIterationsAreReported(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordShed(0) // ignored
	collector.RecordShed(4)
	if got := collector.ShedIterations(); got != 4 {
		t.Fatalf("ShedIterations = %d, want 4", got)
	}

	point := collector.Tick(base.Add(time.Second), model.GeneratorSnapshot{})
	if point.ShedIterations != 4 {
		t.Fatalf("series shed_iterations = %d, want 4", point.ShedIterations)
	}
	if next := collector.Tick(base.Add(2*time.Second), model.GeneratorSnapshot{}); next.ShedIterations != 0 {
		t.Fatalf("series shed_iterations after the interval = %d, want 0", next.ShedIterations)
	}

	snapshot := collector.Snapshot(base.Add(2*time.Second), false)
	if !strings.Contains(strings.Join(snapshot.Quality.Notes, " "), "退避") {
		t.Fatalf("notes = %v, want a backoff note", snapshot.Quality.Notes)
	}
}

// TestSeriesCarriesLocalSocketErrorsPerInterval checks the per-second counter
// resets, so the chart shows a rate rather than a running total.
func TestSeriesCarriesLocalSocketErrorsPerInterval(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordError("local_socket", "generator", "boom", "")
	point := collector.Tick(base.Add(time.Second), model.GeneratorSnapshot{})
	if point.LocalSocketErrors != 1 {
		t.Fatalf("series local_socket_errors = %d, want 1", point.LocalSocketErrors)
	}
	next := collector.Tick(base.Add(2*time.Second), model.GeneratorSnapshot{})
	if next.LocalSocketErrors != 0 {
		t.Fatalf("series local_socket_errors after the interval = %d, want 0", next.LocalSocketErrors)
	}
}

// TestErrorAggregateCapturesOnce covers the lock-free capture path: the message
// is stored once and at most maxErrorSamples distinct samples are kept.
func TestErrorAggregateCapturesOnce(t *testing.T) {
	aggregate := newErrorAggregate("boom", "generator")
	now := time.Unix(1700000000, 0)
	aggregate.record(now, "first", "sample-1")
	aggregate.record(now, "second", "sample-1")
	aggregate.record(now, "third", "sample-2")
	aggregate.record(now, "", "sample-3")

	stat := aggregate.stat()
	if stat.Count != 4 {
		t.Fatalf("count = %d, want 4", stat.Count)
	}
	if stat.Message != "first" {
		t.Fatalf("message = %q, want the first captured message", stat.Message)
	}
	if strings.Count(stat.Sample, "sample-") != 3 {
		t.Fatalf("sample = %q, want three distinct samples", stat.Sample)
	}
	if !stat.FirstSeen.Equal(now) {
		t.Fatalf("first seen = %v, want %v", stat.FirstSeen, now)
	}
}

// TestErrorAggregateSkipsEmptyMessage keeps an empty message from being latched.
func TestErrorAggregateSkipsEmptyMessage(t *testing.T) {
	aggregate := newErrorAggregate("boom", "generator")
	aggregate.record(time.Unix(1700000000, 0), "", "")
	if message := aggregate.stat().Message; message != "" {
		t.Fatalf("message = %q, want empty", message)
	}
}

// TestNormalizeErrorLabel covers trimming, truncation and fallbacks.
func TestNormalizeErrorLabel(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		limit    int
		fallback string
		want     string
	}{
		{"empty falls back", "   ", 8, "unknown", "unknown"},
		{"trimmed", "  boom  ", 8, "unknown", "boom"},
		{"truncated", "abcdefghij", 4, "unknown", "abcd"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := normalizeErrorLabel(testCase.value, testCase.limit, testCase.fallback); got != testCase.want {
				t.Fatalf("normalizeErrorLabel = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestProtocolLocalSocketHistory(t *testing.T) {
	c, start := newTestCollector(t)
	for range 17761 {
		c.RecordError("ws_dial_local_socket", "generator", "port", "")
	}
	for range 975 {
		c.RecordError("local_socket", "generator", "port", "")
	}
	c.RecordError("ws_dial_timeout", "target", "timeout", "")
	p := c.Tick(start.Add(time.Second), model.GeneratorSnapshot{})
	if c.LocalSocketErrors() != 18736 || p.LocalSocketErrors != 18736 {
		t.Fatalf("total=%d interval=%d", c.LocalSocketErrors(), p.LocalSocketErrors)
	}
	want := map[string]int64{"generator/ws_dial_local_socket": 17761, "generator/local_socket": 975, "target/ws_dial_timeout": 1}
	details := c.Snapshot(start.Add(time.Second), false).Errors
	if len(details) != len(want) {
		t.Fatalf("error classes = %+v", details)
	}
	for _, detail := range details {
		if detail.Count != want[detail.Side+"/"+detail.Class] {
			t.Fatalf("error detail = %+v", detail)
		}
	}

}
