package metrics

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"crestload/internal/model"
)

func TestSnapshotBeforeStartClampsElapsed(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordRequest("a", model.OutcomeSuccess, time.Millisecond, 0, 0, "")
	snapshot := collector.Snapshot(base.Add(-time.Second), false)
	if snapshot.ElapsedSeconds != 0 {
		t.Fatalf("ElapsedSeconds = %v, want 0 for a snapshot before start", snapshot.ElapsedSeconds)
	}
	if snapshot.QPS.Avg != 0 || snapshot.QPS.SuccessAvg != 0 || snapshot.QPS.Current != 0 {
		t.Fatalf("rates should be zero, got %+v", snapshot.QPS)
	}
	if snapshot.Requests[0].QPS != 0 || snapshot.Requests[0].Count != 1 {
		t.Fatalf("request stats = %+v", snapshot.Requests[0])
	}
}

func TestMetricNameNormalization(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordRequest("", model.OutcomeSuccess, time.Millisecond, 0, 0, "")
	collector.RecordRequest("   ", model.OutcomeSuccess, time.Millisecond, 0, 0, "")

	longName := strings.Repeat("n", maxMetricNameBytes+64)
	collector.RecordRequest(longName, model.OutcomeGeneratorError, 0, 0, 0, "")

	invalid := string([]byte{0xff, 0xfe, 'a'})
	collector.RecordRequest(invalid, model.OutcomeGeneratorError, 0, 0, 0, "")

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	unnamed := requestByName(snapshot.Requests, "unnamed")
	if unnamed == nil || unnamed.Total != 2 {
		t.Fatalf("empty names should merge into unnamed: %+v", snapshot.Requests)
	}

	var truncated *model.RequestStats
	var sanitized *model.RequestStats
	for index := range snapshot.Requests {
		stats := &snapshot.Requests[index]
		if len(stats.Name) == maxMetricNameBytes && strings.HasPrefix(stats.Name, "nnn") {
			truncated = stats
		}
		if strings.Contains(stats.Name, "\uFFFD") {
			sanitized = stats
		}
	}
	if truncated == nil || truncated.Total != 1 {
		t.Fatalf("long name was not truncated to %d bytes: %+v", maxMetricNameBytes, snapshot.Requests)
	}
	if sanitized == nil || sanitized.Total != 1 {
		t.Fatalf("invalid UTF-8 name was not sanitized: %+v", snapshot.Requests)
	}
	if !utf8.ValidString(sanitized.Name) {
		t.Fatalf("sanitized name is not valid UTF-8: %q", sanitized.Name)
	}
}

func TestUnknownOutcomeCountsAsGeneratorError(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordRequest("x", model.Outcome("bogus"), 10*time.Millisecond, 0, 0, "")
	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if snapshot.QPS.Total != 1 || snapshot.QPS.GeneratorErrors != 1 {
		t.Fatalf("QPS = %+v, want one generator error", snapshot.QPS)
	}
	if snapshot.QPS.Avg != 0 || snapshot.QPS.FailureRate != 1 {
		t.Fatalf("unknown outcome must not count as target throughput: %+v", snapshot.QPS)
	}
	stats := requestByName(snapshot.Requests, "x")
	if stats == nil || stats.Count != 0 || stats.GeneratorErrors != 1 {
		t.Fatalf("request stats = %+v", stats)
	}
}

func TestEmptyHistogramQuantilesAreZero(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.RecordTransaction("tx", model.OutcomeGeneratorError, 5*time.Millisecond)
	snapshot := collector.Snapshot(base.Add(time.Second), false)
	transaction := transactionByName(snapshot.Transactions, "tx")
	if transaction == nil {
		t.Fatal("transaction missing")
	}
	if transaction.Count != 0 || transaction.P95MS != 0 || transaction.AvgMS != 0 || transaction.MaxMS != 0 {
		t.Fatalf("generator-error transaction should have empty latencies: %+v", transaction)
	}
}
