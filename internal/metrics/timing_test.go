package metrics

import (
	"testing"
	"time"
)

func TestRecordTiming(t *testing.T) {
	collector := New(Options{RunID: "timing", RunName: "timing"})
	if breakdown := collector.timingBreakdown(); breakdown != nil {
		t.Fatalf("empty breakdown = %+v", breakdown)
	}
	collector.RecordTiming(0, 0, 0, 10*time.Millisecond, 5*time.Millisecond)
	full := collector.timingBreakdown()
	if full == nil || full.DNS.Count != 0 || full.Connect.Count != 0 {
		t.Fatalf("partial breakdown = %+v", full)
	}
	collector.RecordTiming(500*time.Nanosecond, 0, 0, 0, 0)
	collector.RecordTiming(time.Millisecond, 2*time.Millisecond, 3*time.Millisecond, 20*time.Millisecond, 0)
	breakdown := collector.timingBreakdown()
	if breakdown == nil {
		t.Fatal("missing breakdown")
	}
	if breakdown.TTFB.Count != 2 || breakdown.TTFB.AvgMS < 10 || breakdown.TTFB.P95MS < 10 {
		t.Fatalf("ttfb = %+v", breakdown.TTFB)
	}
	if breakdown.DNS.Count != 1 || breakdown.Connect.Count != 1 || breakdown.TLS.Count != 1 {
		t.Fatalf("phases = %+v", breakdown)
	}
	if breakdown.Transfer.Count != 1 || breakdown.Transfer.AvgMS < 5 {
		t.Fatalf("transfer = %+v", breakdown.Transfer)
	}
	snap := collector.Snapshot(time.Now(), false)
	if snap.Latency.Breakdown == nil {
		t.Fatal("snapshot breakdown missing")
	}
	clamped := New(Options{RunID: "clamp", RunName: "clamp"})
	clamped.RecordTiming(200*time.Second, 0, 0, time.Millisecond, 0)
	if breakdown := clamped.timingBreakdown(); breakdown == nil || breakdown.DNS.Count != 1 {
		t.Fatalf("clamped breakdown = %+v", breakdown)
	}
}
