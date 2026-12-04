package metrics

import (
	"testing"
	"time"

	"crestload/internal/model"
)

func TestRequestMetricLatencyClamps(t *testing.T) {
	metric := newRequestMetric("req")
	metric.recordLatency(-5 * time.Millisecond)
	stats := metric.stats(1)
	if stats.Count != 1 {
		t.Fatalf("Count = %d, want 1", stats.Count)
	}
	if stats.MaxMS != 0 || stats.AvgMS != 0 {
		t.Fatalf("negative latency stats = %+v, want zero max/avg", stats.Quantiles)
	}

	metric.recordLatency(200 * time.Second)
	stats = metric.stats(1)
	if stats.Count != 2 {
		t.Fatalf("Count = %d, want 2", stats.Count)
	}
	if stats.MaxMS != 200000 {
		t.Fatalf("MaxMS = %v, want the exact raw 200000ms", stats.MaxMS)
	}
	// HdrHistogram bucket resolution rounds slightly above the 120s ceiling.
	if stats.P99MS < 120000 || stats.P99MS >= 121000 {
		t.Fatalf("P99MS = %v, want a value clamped near the 120s histogram ceiling", stats.P99MS)
	}
}

func TestTransactionMetricLatencyClamps(t *testing.T) {
	metric := newTransactionMetric("tx")
	metric.recordLatency(-time.Millisecond)
	stats := metric.stats(1)
	if stats.Count != 1 {
		t.Fatalf("Count = %d, want 1", stats.Count)
	}
	if stats.MaxMS != 0 || stats.AvgMS != 0 {
		t.Fatalf("negative latency stats = %+v, want zero max/avg", stats.Quantiles)
	}

	metric.recordLatency(150 * time.Second)
	stats = metric.stats(1)
	if stats.Count != 2 {
		t.Fatalf("Count = %d, want 2", stats.Count)
	}
	if stats.MaxMS != 150000 {
		t.Fatalf("MaxMS = %v, want the exact raw 150000ms", stats.MaxMS)
	}
	if stats.P99MS < 120000 || stats.P99MS >= 121000 {
		t.Fatalf("P99MS = %v, want a value clamped near the 120s histogram ceiling", stats.P99MS)
	}
}

func TestNewFillsDefaults(t *testing.T) {
	before := time.Now()
	collector := New(Options{})
	after := time.Now()
	if collector.startedAt.Before(before) || collector.startedAt.After(after) {
		t.Fatalf("startedAt = %v, want within [%v, %v]", collector.startedAt, before, after)
	}
	if collector.seriesLimit != defaultSeriesLimit {
		t.Fatalf("seriesLimit = %d, want %d", collector.seriesLimit, defaultSeriesLimit)
	}
	if collector.status != model.RunStatusRunning {
		t.Fatalf("status = %q, want running", collector.status)
	}
}

func TestCardinalityOtherNameIsExempt(t *testing.T) {
	base := time.Unix(1700000000, 0)
	collector := New(Options{StartedAt: base})
	metric := collector.requestMetric(otherMetricName)
	if metric.name != otherMetricName {
		t.Fatalf("request metric name = %q, want %q", metric.name, otherMetricName)
	}
	if collector.requests[otherMetricName] != metric {
		t.Fatal("the other request metric is not stored under its own name")
	}
	if len(collector.warnings) != 0 {
		t.Fatalf("warnings = %v, want none for the overflow bucket itself", collector.warnings)
	}

	transaction := collector.transactionMetric(otherMetricName)
	if transaction.name != otherMetricName {
		t.Fatalf("transaction metric name = %q, want %q", transaction.name, otherMetricName)
	}
	if collector.transactions[otherMetricName] != transaction {
		t.Fatal("the other transaction metric is not stored under its own name")
	}
}

func TestAddWarningLockedStopsAtCap(t *testing.T) {
	base := time.Unix(1700000000, 0)
	collector := New(Options{StartedAt: base})
	collector.mu.Lock()
	for index := 0; index < maxWarningNotes; index++ {
		collector.warnings = append(collector.warnings, "note")
	}
	collector.addWarningLocked("new note")
	length := len(collector.warnings)
	collector.mu.Unlock()
	if length != maxWarningNotes {
		t.Fatalf("warnings = %d, want capped at %d", length, maxWarningNotes)
	}
}

func TestTruncateUTF8(t *testing.T) {
	cases := []struct {
		in       string
		maxBytes int
		want     string
	}{
		{"abc", 5, "abc"},
		{"abc", 0, ""},
		{"abc", 2, "ab"},
		{"héllo", 3, "hé"},
	}
	for _, testCase := range cases {
		if got := truncateUTF8(testCase.in, testCase.maxBytes); got != testCase.want {
			t.Fatalf("truncateUTF8(%q, %d) = %q, want %q", testCase.in, testCase.maxBytes, got, testCase.want)
		}
	}
}

func TestItoa(t *testing.T) {
	cases := map[int]string{0: "0", 7: "7", 1234: "1234"}
	for value, want := range cases {
		if got := itoa(value); got != want {
			t.Fatalf("itoa(%d) = %q, want %q", value, got, want)
		}
	}
}
