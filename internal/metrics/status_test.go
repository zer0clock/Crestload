package metrics

import (
	"testing"
	"time"
)

func TestRecordStatus(t *testing.T) {
	collector := New(Options{RunID: "status", RunName: "status"})
	collector.RecordStatus(99)
	collector.RecordStatus(600)
	collector.RecordStatus(200)
	collector.RecordStatus(200)
	collector.RecordStatus(404)
	collector.RecordStatus(599)
	snap := collector.Snapshot(time.Now(), false)
	if len(snap.StatusCodes) != 3 {
		t.Fatalf("status codes = %+v", snap.StatusCodes)
	}
	want := []struct {
		code  int
		count int64
	}{{200, 2}, {404, 1}, {599, 1}}
	for i, item := range snap.StatusCodes {
		if item.Code != want[i].code || item.Count != want[i].count {
			t.Fatalf("codes = %+v", snap.StatusCodes)
		}
	}
}
