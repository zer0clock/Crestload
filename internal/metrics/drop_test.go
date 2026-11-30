package metrics

import (
	"testing"
	"time"
)

func TestRecordScheduleCounters(t *testing.T) {
	collector := New(Options{RunID: "drop", RunName: "drop"})
	collector.RecordScheduled(0)
	collector.RecordScheduled(3)
	collector.RecordDropped(0)
	collector.RecordDropped(2)
	snap := collector.Snapshot(time.Now(), false)
	if snap.ScheduledIterations != 3 || snap.DroppedIterations != 2 {
		t.Fatalf("counters = %d/%d", snap.ScheduledIterations, snap.DroppedIterations)
	}
	if snap.IterationLag != nil {
		t.Fatalf("lag without samples = %+v", snap.IterationLag)
	}
}

func TestRecordIterationLag(t *testing.T) {
	collector := New(Options{RunID: "lag", RunName: "lag"})
	collector.RecordIterationLag(-5 * time.Millisecond)
	if lag := collector.iterationLag(); lag == nil || lag.Count != 1 || lag.MaxMS != 0 {
		t.Fatalf("negative lag = %+v", lag)
	}
	collector.RecordIterationLag(3 * time.Millisecond)
	collector.RecordIterationLag(200 * time.Second)
	lag := collector.iterationLag()
	if lag == nil || lag.Count != 3 || lag.P99MS <= 0 || lag.MaxMS < 3 {
		t.Fatalf("lag = %+v", lag)
	}
	snap := collector.Snapshot(time.Now(), false)
	if snap.IterationLag == nil || snap.IterationLag.Count != 3 {
		t.Fatalf("snapshot lag = %+v", snap.IterationLag)
	}
}
