package threshold

import (
	"testing"
	"time"

	"crestload/internal/model"
)

func testSnapshot() model.Snapshot {
	return model.Snapshot{
		DroppedIterations: 3,
		QPS: model.Rate{
			Avg: 1000, SuccessAvg: 900, Total: 1100, FailureRate: 0.1,
		},
		TPS: model.Rate{Avg: 400, SuccessAvg: 380},
		Latency: model.LatencySnapshot{
			Request: model.Quantiles{
				P50MS: 10, P90MS: 20, P95MS: 30, P99MS: 40, P999MS: 50,
				AvgMS: 15, MaxMS: 60, Count: 1100,
			},
			Transaction: model.Quantiles{
				P50MS: 100, P90MS: 110, P95MS: 120, P99MS: 130, P999MS: 140,
				AvgMS: 105, MaxMS: 150, Count: 400,
			},
		},
		Requests: []model.RequestStats{
			{Name: "GET /login", QPS: 500, Quantiles: model.Quantiles{
				P50MS: 1, P90MS: 2, P95MS: 3, P99MS: 4, P999MS: 5, AvgMS: 2, MaxMS: 6, Count: 500,
			}},
		},
		Transactions: []model.TransactionStats{
			{Name: "checkout", TPS: 42, Quantiles: model.Quantiles{
				P50MS: 7, P90MS: 8, P95MS: 9, P99MS: 10, P999MS: 11, AvgMS: 8, MaxMS: 12, Count: 42,
			}},
		},
	}
}

func TestEvaluatePassFailAndStamping(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	results := Evaluate(testSnapshot(), []model.Threshold{
		{Stat: "qps", Op: "gte", Value: 1000},
		{Stat: "tps", Op: "lt", Value: 400},
		{Stat: "failure_rate", Op: "lte", Value: 0.2},
	}, now)
	if len(results) != 3 {
		t.Fatalf("results = %d", len(results))
	}
	if !results[0].Passed || results[0].Reason != "" {
		t.Fatalf("qps result = %+v", results[0])
	}
	if results[1].Passed || results[1].Reason == "" {
		t.Fatalf("tps result = %+v", results[1])
	}
	if results[0].EvaluatedAt != now.Format(time.RFC3339) {
		t.Fatalf("evaluated_at = %q", results[0].EvaluatedAt)
	}
}

func TestEvaluateMissingMetricFailsWithReason(t *testing.T) {
	results := Evaluate(testSnapshot(), []model.Threshold{
		{Scope: "request", Name: "GET /missing", Stat: "p95", Op: "lt", Value: 1},
		{Scope: "group", Name: "api", Stat: "p95", Op: "lt", Value: 1},
	}, time.Now())
	for i, result := range results {
		if result.Passed || result.Actual != 0 || result.Reason == "" {
			t.Fatalf("result[%d] = %+v", i, result)
		}
	}
	if Evaluate(testSnapshot(), nil, time.Now()) != nil {
		t.Fatal("empty threshold list should return nil")
	}
}

func TestLookupGlobalStats(t *testing.T) {
	snap := testSnapshot()
	cases := map[string]float64{
		"qps": 1000, "qps_success": 900, "tps": 400, "tps_success": 380,
		"failure_rate": 0.1, "dropped_iterations": 3,
		"latency_request_p50": 10, "latency_request_p95": 30, "latency_request_p99": 40,
		"latency_transaction_p50": 100, "latency_transaction_p95": 120, "latency_transaction_p99": 130,
	}
	for stat, want := range cases {
		got, ok := Lookup(snap, model.Threshold{Stat: stat})
		if !ok || got != want {
			t.Fatalf("Lookup(%s) = %v,%v want %v,true", stat, got, ok, want)
		}
	}
	if _, ok := Lookup(snap, model.Threshold{Stat: "bogus"}); ok {
		t.Fatal("unknown global stat resolved")
	}
}

func TestLookupScopedStats(t *testing.T) {
	snap := testSnapshot()
	requestStats := map[string]float64{
		"p50": 1, "p90": 2, "p95": 3, "p99": 4, "p999": 5,
		"avg": 2, "max": 6, "count": 500, "rate": 500,
	}
	for stat, want := range requestStats {
		got, ok := Lookup(snap, model.Threshold{Scope: "request", Name: "GET /login", Stat: stat})
		if !ok || got != want {
			t.Fatalf("request Lookup(%s) = %v,%v want %v,true", stat, got, ok, want)
		}
	}
	transactionStats := map[string]float64{
		"p50": 7, "p90": 8, "p95": 9, "p99": 10, "p999": 11,
		"avg": 8, "max": 12, "count": 42, "rate": 42,
	}
	for stat, want := range transactionStats {
		got, ok := Lookup(snap, model.Threshold{Scope: "transaction", Name: "checkout", Stat: stat})
		if !ok || got != want {
			t.Fatalf("transaction Lookup(%s) = %v,%v want %v,true", stat, got, ok, want)
		}
	}
	if _, ok := Lookup(snap, model.Threshold{Scope: "transaction", Name: "nope", Stat: "p95"}); ok {
		t.Fatal("missing transaction resolved")
	}
	if _, ok := Lookup(snap, model.Threshold{Scope: "request", Name: "GET /login", Stat: "bogus"}); ok {
		t.Fatal("unknown scoped stat resolved")
	}
}

func TestAbortCandidatesHonorsDelayAndFlags(t *testing.T) {
	snap := testSnapshot()
	now := time.Now()
	failing := model.Threshold{Stat: "qps", Op: "gte", Value: 9999, AbortOnFail: true, DelayAbortEvalSeconds: 10}
	if got := AbortCandidates(snap, []model.Threshold{failing}, now, 5*time.Second); len(got) != 0 {
		t.Fatalf("before delay got %d candidates", len(got))
	}
	got := AbortCandidates(snap, []model.Threshold{failing}, now, 10*time.Second)
	if len(got) != 1 || got[0].Passed {
		t.Fatalf("after delay got %+v", got)
	}
	passing := model.Threshold{Stat: "qps", Op: "gte", Value: 1, AbortOnFail: true}
	if got := AbortCandidates(snap, []model.Threshold{passing}, now, time.Hour); len(got) != 0 {
		t.Fatalf("passing threshold aborted: %+v", got)
	}
	noAbort := model.Threshold{Stat: "qps", Op: "gte", Value: 9999}
	if got := AbortCandidates(snap, []model.Threshold{noAbort}, now, time.Hour); len(got) != 0 {
		t.Fatalf("non-abort threshold aborted: %+v", got)
	}
	if got := AbortCandidates(snap, nil, now, time.Hour); got != nil {
		t.Fatalf("nil list = %+v", got)
	}
}

func TestCompareAndOpText(t *testing.T) {
	cases := []struct {
		actual, want float64
		op           string
		ok           bool
	}{
		{1, 2, "lt", true}, {2, 2, "lt", false},
		{2, 2, "lte", true}, {3, 2, "lte", false},
		{3, 2, "gt", true}, {2, 2, "gt", false},
		{2, 2, "gte", true}, {1, 2, "gte", false},
		{1, 2, "eq", false},
	}
	for _, tc := range cases {
		if got := compare(tc.actual, tc.op, tc.want); got != tc.ok {
			t.Fatalf("compare(%v,%s,%v) = %v", tc.actual, tc.op, tc.want, got)
		}
	}
	texts := map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">=", "eq": "eq"}
	for op, want := range texts {
		if got := opText(op); got != want {
			t.Fatalf("opText(%q) = %q want %q", op, got, want)
		}
	}
}
