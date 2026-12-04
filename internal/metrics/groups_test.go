package metrics

import (
	"testing"
	"time"

	"crestload/internal/model"
)

func TestRecordGroups(t *testing.T) {
	collector := New(Options{RunID: "groups", RunName: "groups", StartedAt: time.Now().Add(-time.Second)})
	collector.RecordRequestGroup("", "ignored", model.OutcomeSuccess, time.Millisecond)
	collector.RecordTransactionGroup("", "ignored", model.OutcomeSuccess, time.Millisecond)
	collector.RecordRequestGroup("checkout", "order", model.OutcomeSuccess, 10*time.Millisecond)
	collector.RecordRequestGroup("checkout", "order", model.OutcomeTargetError, 20*time.Millisecond)
	collector.RecordRequestGroup("browse", "list", model.OutcomeGeneratorError, 5*time.Millisecond)
	collector.RecordTransactionGroup("checkout", "tx", model.OutcomeSuccess, 30*time.Millisecond)
	collector.RecordTransactionGroup("checkout", "tx", model.OutcomeTargetError, 30*time.Millisecond)
	collector.RecordTransactionGroup("browse", "tx", model.OutcomeGeneratorError, 30*time.Millisecond)
	collector.RecordRequestGroup("tiny", "req", model.OutcomeSuccess, time.Nanosecond)
	collector.RecordRequestGroup("huge", "req", model.OutcomeSuccess, 200*time.Second)

	snap := collector.Snapshot(time.Now(), false)
	if len(snap.Groups) != 4 {
		t.Fatalf("groups = %+v", snap.Groups)
	}
	if snap.Groups[0].Name != "browse" || snap.Groups[1].Name != "checkout" {
		t.Fatalf("group order = %+v", snap.Groups)
	}
	checkout := snap.Groups[1]
	if checkout.Requests != 2 || checkout.Transactions != 2 {
		t.Fatalf("checkout counts = %+v", checkout)
	}
	if checkout.QPS <= 0 || checkout.TPS <= 0 {
		t.Fatalf("checkout rates = %+v", checkout)
	}
	if checkout.FailureRate <= 0 || checkout.P95MS <= 0 {
		t.Fatalf("checkout stats = %+v", checkout)
	}
	if browse := snap.Groups[0]; browse.FailureRate != 1 {
		t.Fatalf("browse failure rate = %+v", browse)
	}
}

func TestGroupCardinalityOverflow(t *testing.T) {
	collector := New(Options{RunID: "groups-overflow", RunName: "groups-overflow", StartedAt: time.Now().Add(-time.Second)})
	for i := 0; i < maxGroups+10; i++ {
		collector.RecordRequestGroup(groupName(i), "req", model.OutcomeSuccess, time.Millisecond)
	}
	snap := collector.Snapshot(time.Now(), false)
	if len(snap.Groups) != maxGroups {
		t.Fatalf("groups = %d, want %d", len(snap.Groups), maxGroups)
	}
	found := false
	for _, group := range snap.Groups {
		if group.Name == "other" {
			found = true
		}
	}
	if !found {
		t.Fatal("overflow group 'other' missing")
	}
}

func groupName(i int) string {
	return "g" + string(rune('A'+i%26)) + string(rune('a'+i/26%26)) + string(rune('0'+i%10))
}
