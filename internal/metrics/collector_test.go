package metrics

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"gostress/internal/model"
)

func newTestCollector(t *testing.T) (*Collector, time.Time) {
	t.Helper()
	base := time.Unix(1700000000, 0)
	collector := New(Options{
		RunID:       "run-1",
		RunName:     "demo",
		StartedAt:   base,
		Config:      model.DefaultRunConfig(),
		Script:      model.ScriptInfo{ID: "script-1", Name: "login", Type: model.ScriptTypeYAML, Hash: "deadbeef"},
		SeriesLimit: 100,
	})
	return collector, base
}

func nearlyEqual(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

func requestByName(stats []model.RequestStats, name string) *model.RequestStats {
	for index := range stats {
		if stats[index].Name == name {
			return &stats[index]
		}
	}
	return nil
}

func transactionByName(stats []model.TransactionStats, name string) *model.TransactionStats {
	for index := range stats {
		if stats[index].Name == name {
			return &stats[index]
		}
	}
	return nil
}

func errorByClass(stats []model.ErrorStat, class string) *model.ErrorStat {
	for index := range stats {
		if stats[index].Class == class {
			return &stats[index]
		}
	}
	return nil
}

func TestSnapshotCoreFormulas(t *testing.T) {
	collector, base := newTestCollector(t)

	for index := 0; index < 10; index++ {
		collector.RecordRequest("/a", model.OutcomeSuccess, 10*time.Millisecond, 100, 50, "")
	}
	for index := 0; index < 5; index++ {
		collector.RecordRequest("/a", model.OutcomeTargetError, 20*time.Millisecond, 10, 5, "http_500")
	}
	for index := 0; index < 3; index++ {
		collector.RecordRequest("/b", model.OutcomeGeneratorError, 5*time.Millisecond, 0, 0, "dial")
	}
	collector.RecordTransaction("login", model.OutcomeSuccess, 30*time.Millisecond)
	collector.RecordTransaction("login", model.OutcomeTargetError, 40*time.Millisecond)
	collector.RecordTransaction("checkout", model.OutcomeSuccess, 50*time.Millisecond)

	snapshot := collector.Snapshot(base.Add(2*time.Second), true)

	if snapshot.RunID != "run-1" || snapshot.Name != "demo" {
		t.Fatalf("run identity = %q/%q", snapshot.RunID, snapshot.Name)
	}
	if !snapshot.StartedAt.Equal(base) {
		t.Fatalf("StartedAt = %v, want %v", snapshot.StartedAt, base)
	}
	if snapshot.ElapsedSeconds != 2 {
		t.Fatalf("ElapsedSeconds = %v, want 2", snapshot.ElapsedSeconds)
	}
	if snapshot.Status != model.RunStatusRunning {
		t.Fatalf("Status = %q, want running", snapshot.Status)
	}
	if snapshot.Script.ID != "script-1" || snapshot.Config.Users != model.DefaultRunConfig().Users {
		t.Fatalf("config/script not preserved: %+v %+v", snapshot.Config, snapshot.Script)
	}

	// QPS counts target-facing requests: success+target_error, generator errors
	// are excluded from throughput but included in totals and failure rate.
	if snapshot.QPS.Total != 18 || snapshot.QPS.Success != 10 ||
		snapshot.QPS.TargetErrors != 5 || snapshot.QPS.GeneratorErrors != 3 {
		t.Fatalf("QPS counts = %+v", snapshot.QPS)
	}
	if !nearlyEqual(snapshot.QPS.Avg, 7.5, 1e-9) {
		t.Fatalf("QPS.Avg = %v, want 7.5", snapshot.QPS.Avg)
	}
	if !nearlyEqual(snapshot.QPS.SuccessAvg, 5, 1e-9) {
		t.Fatalf("QPS.SuccessAvg = %v, want 5", snapshot.QPS.SuccessAvg)
	}
	if snapshot.QPS.Current != 0 || snapshot.QPS.SuccessCurrent != 0 {
		t.Fatalf("current rates before any Tick = %+v", snapshot.QPS)
	}
	if !nearlyEqual(snapshot.QPS.FailureRate, 8.0/18.0, 1e-9) {
		t.Fatalf("FailureRate = %v, want %v", snapshot.QPS.FailureRate, 8.0/18.0)
	}

	if snapshot.TPS.Total != 3 || snapshot.TPS.Success != 2 || snapshot.TPS.TargetErrors != 1 {
		t.Fatalf("TPS counts = %+v", snapshot.TPS)
	}
	if !nearlyEqual(snapshot.TPS.Avg, 1.5, 1e-9) {
		t.Fatalf("TPS.Avg = %v, want 1.5", snapshot.TPS.Avg)
	}
	if !nearlyEqual(snapshot.TPS.FailureRate, 1.0/3.0, 1e-9) {
		t.Fatalf("TPS.FailureRate = %v", snapshot.TPS.FailureRate)
	}

	// Requests are aggregated per name and sorted.
	if len(snapshot.Requests) != 2 || snapshot.Requests[0].Name != "/a" || snapshot.Requests[1].Name != "/b" {
		t.Fatalf("requests = %+v, want sorted /a,/b", snapshot.Requests)
	}
	statsA := requestByName(snapshot.Requests, "/a")
	if statsA.Total != 15 || statsA.Success != 10 || statsA.TargetErrors != 5 || statsA.GeneratorErrors != 0 {
		t.Fatalf("/a counts = %+v", statsA)
	}
	if !nearlyEqual(statsA.QPS, 7.5, 1e-9) || !nearlyEqual(statsA.QPSSuccess, 5, 1e-9) {
		t.Fatalf("/a qps = %v/%v", statsA.QPS, statsA.QPSSuccess)
	}
	if statsA.BytesIn != 1050 || statsA.BytesOut != 525 {
		t.Fatalf("/a bytes = %d/%d, want 1050/525", statsA.BytesIn, statsA.BytesOut)
	}
	if statsA.Count != 15 {
		t.Fatalf("/a latency count = %d, want 15 (generator errors excluded)", statsA.Count)
	}
	if !nearlyEqual(statsA.AvgMS, (10*10.0+5*20.0)/15.0, 1e-6) {
		t.Fatalf("/a AvgMS = %v", statsA.AvgMS)
	}
	if statsA.MaxMS != 20 {
		t.Fatalf("/a MaxMS = %v, want 20", statsA.MaxMS)
	}
	if !nearlyEqual(statsA.P50MS, 10, 0.1) || !nearlyEqual(statsA.P95MS, 20, 0.1) {
		t.Fatalf("/a p50/p95 = %v/%v, want 10/20", statsA.P50MS, statsA.P95MS)
	}

	statsB := requestByName(snapshot.Requests, "/b")
	if statsB.Total != 3 || statsB.GeneratorErrors != 3 || statsB.Count != 0 || statsB.QPS != 0 {
		t.Fatalf("/b stats = %+v", statsB)
	}

	// Overall latency aggregates every request name.
	if snapshot.Latency.Request.Count != 15 {
		t.Fatalf("overall latency count = %d, want 15", snapshot.Latency.Request.Count)
	}
	if !nearlyEqual(snapshot.Latency.Request.P50MS, 10, 0.1) ||
		!nearlyEqual(snapshot.Latency.Request.P95MS, 20, 0.1) ||
		snapshot.Latency.Request.MaxMS != 20 {
		t.Fatalf("overall latency = %+v", snapshot.Latency.Request)
	}

	login := transactionByName(snapshot.Transactions, "login")
	if login == nil || login.Total != 2 || login.Success != 1 || login.TargetErrors != 1 {
		t.Fatalf("login stats = %+v", login)
	}
	if !nearlyEqual(login.TPS, 1, 1e-9) || !nearlyEqual(login.AvgMS, 35, 1e-6) || login.MaxMS != 40 {
		t.Fatalf("login tps/latency = %+v", login)
	}
	if len(snapshot.Transactions) != 2 || snapshot.Transactions[0].Name != "checkout" {
		t.Fatalf("transactions not sorted: %+v", snapshot.Transactions)
	}
	if snapshot.Latency.Transaction.Count != 3 {
		t.Fatalf("transaction latency count = %d, want 3", snapshot.Latency.Transaction.Count)
	}
}

func TestTickSeriesAndCurrentRates(t *testing.T) {
	collector, base := newTestCollector(t)
	collector.SetUsers(model.UsersSnapshot{Target: 100, Spawned: 50, Active: 42, Stopped: 8})

	counts := []int{10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120}
	transactionsPerSecond := make([]int, len(counts))
	for second, count := range counts {
		transactions := 0
		for index := 0; index < count; index++ {
			latency := time.Duration(5+index) * time.Millisecond
			collector.RecordRequest("req", model.OutcomeSuccess, latency, 10, 5, "")
			if index%2 == 0 {
				collector.RecordTransaction("tx", model.OutcomeSuccess, latency)
				transactions++
			}
		}
		transactionsPerSecond[second] = transactions
		generator := model.GeneratorSnapshot{State: model.HealthOK, CPU: float64(second) / 100, GCCPU: 0.01, SchedP99MS: 1.5}
		point := collector.Tick(base.Add(time.Duration(second+1)*time.Second), generator)
		if !nearlyEqual(point.QPS, float64(count), 1e-9) {
			t.Fatalf("second %d QPS = %v, want %d", second, point.QPS, count)
		}
		if !nearlyEqual(point.QPSuccess, float64(count), 1e-9) {
			t.Fatalf("second %d QPSuccess = %v", second, point.QPSuccess)
		}
		if !nearlyEqual(point.TPS, float64(transactions), 1e-9) {
			t.Fatalf("second %d TPS = %v, want %d", second, point.TPS, transactions)
		}
		if point.Users != 42 {
			t.Fatalf("second %d Users = %d, want 42", second, point.Users)
		}
		if point.CPU != generator.CPU || point.GCCPU != generator.GCCPU || point.SchedP99MS != generator.SchedP99MS {
			t.Fatalf("second %d generator fields not copied: %+v", second, point)
		}
		if point.T != second+1 {
			t.Fatalf("second %d T = %d, want %d", second, point.T, second+1)
		}
		expectedP95 := 5 + 0.95*float64(count)
		if math.Abs(point.P95RequestMS-expectedP95) > 2 {
			t.Fatalf("second %d interval p95 = %v, want about %v", second, point.P95RequestMS, expectedP95)
		}
		if point.P95TransactionMS <= 0 {
			t.Fatalf("second %d transaction p95 = %v", second, point.P95TransactionMS)
		}
	}

	snapshot := collector.Snapshot(base.Add(12*time.Second), false)
	if len(snapshot.Series) != 12 {
		t.Fatalf("series = %d, want 12", len(snapshot.Series))
	}
	// Current uses the last 10 complete 1s buckets; average uses full elapsed.
	wantCurrent := (30 + 40 + 50 + 60 + 70 + 80 + 90 + 100 + 110 + 120) / 10.0
	if !nearlyEqual(snapshot.QPS.Current, wantCurrent, 1e-9) {
		t.Fatalf("QPS.Current = %v, want %v", snapshot.QPS.Current, wantCurrent)
	}
	wantAvg := (10 + 20 + 30 + 40 + 50 + 60 + 70 + 80 + 90 + 100 + 110 + 120) / 12.0
	if !nearlyEqual(snapshot.QPS.Avg, wantAvg, 1e-9) {
		t.Fatalf("QPS.Avg = %v, want %v", snapshot.QPS.Avg, wantAvg)
	}
	var wantTxTotal float64
	for index := 2; index < 12; index++ {
		wantTxTotal += float64(transactionsPerSecond[index])
	}
	if !nearlyEqual(snapshot.TPS.Current, wantTxTotal/10.0, 1e-9) {
		t.Fatalf("TPS.Current = %v, want %v", snapshot.TPS.Current, wantTxTotal/10.0)
	}
}

func TestSnapshotSeriesWindowAndLimits(t *testing.T) {
	base := time.Unix(1700000000, 0)
	collector := New(Options{RunID: "series", StartedAt: base})
	for second := 0; second < 650; second++ {
		collector.Tick(base.Add(time.Duration(second+1)*time.Second), model.GeneratorSnapshot{})
	}
	if got := len(collector.Series()); got != 650 {
		t.Fatalf("Series() = %d, want 650", got)
	}
	live := collector.Snapshot(base.Add(650*time.Second), false)
	if len(live.Series) != snapshotSeriesWindow {
		t.Fatalf("live snapshot series = %d, want %d", len(live.Series), snapshotSeriesWindow)
	}
	if live.Series[len(live.Series)-1].T != 650 {
		t.Fatalf("last live series T = %d, want 650", live.Series[len(live.Series)-1].T)
	}
	final := collector.Snapshot(base.Add(650*time.Second), true)
	if len(final.Series) != 650 {
		t.Fatalf("includeSeries=true series = %d, want 650", len(final.Series))
	}

	limited := New(Options{StartedAt: base, SeriesLimit: 5})
	for second := 0; second < 7; second++ {
		limited.Tick(base.Add(time.Duration(second+1)*time.Second), model.GeneratorSnapshot{})
	}
	if got := len(limited.Series()); got != 5 {
		t.Fatalf("trimmed Series() = %d, want 5", got)
	}
	if points := limited.Series(); points[len(points)-1].T != 7 {
		t.Fatalf("last trimmed T = %d, want 7", points[len(points)-1].T)
	}

	copied := limited.Series()
	copied[0].QPS = 999
	if limited.Series()[0].QPS == 999 {
		t.Fatal("Series() leaked internal slice")
	}
}

func TestQuantileAccuracy(t *testing.T) {
	collector, base := newTestCollector(t)
	for micros := int64(1); micros <= 1000; micros++ {
		collector.RecordRequest("q", model.OutcomeSuccess, time.Duration(micros)*time.Microsecond, 0, 0, "")
	}
	snapshot := collector.Snapshot(base.Add(time.Second), false)
	quantiles := snapshot.Requests[0].Quantiles
	if quantiles.Count != 1000 {
		t.Fatalf("count = %d, want 1000", quantiles.Count)
	}
	if !nearlyEqual(quantiles.P50MS, 0.500, 1e-3) ||
		!nearlyEqual(quantiles.P90MS, 0.900, 1e-3) ||
		!nearlyEqual(quantiles.P95MS, 0.950, 1e-3) ||
		!nearlyEqual(quantiles.P99MS, 0.990, 1e-3) {
		t.Fatalf("quantiles = %+v", quantiles)
	}
	if quantiles.MaxMS != 1.0 {
		t.Fatalf("MaxMS = %v, want 1.0", quantiles.MaxMS)
	}
	if !nearlyEqual(quantiles.AvgMS, 0.5005, 1e-9) {
		t.Fatalf("AvgMS = %v, want 0.5005", quantiles.AvgMS)
	}
}

func TestErrorSamplingAndTruncation(t *testing.T) {
	collector, base := newTestCollector(t)
	for index := 0; index < 5; index++ {
		collector.RecordError("dial_timeout", "request", "connection timed out", fmt.Sprintf("sample-%d", index))
	}
	collector.RecordError("dial_timeout", "request", "second message", "sample-0") // duplicate sample
	long := strings.Repeat("x", 5000)
	collector.RecordError("huge_message", "generator", long, "")
	collector.RecordError("", "", "", "") // defaults: unknown/generator

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Errors) != 3 {
		t.Fatalf("errors = %d, want 3: %+v", len(snapshot.Errors), snapshot.Errors)
	}
	dial := errorByClass(snapshot.Errors, "dial_timeout")
	if dial == nil {
		t.Fatal("dial_timeout missing")
	}
	if dial.Count != 6 || dial.Side != "request" {
		t.Fatalf("dial_timeout = %+v", dial)
	}
	if dial.Message != "connection timed out" {
		t.Fatalf("message = %q", dial.Message)
	}
	if strings.Count(dial.Sample, "\n") != 2 || !strings.Contains(dial.Sample, "sample-2") {
		t.Fatalf("samples = %q, want 3 lines", dial.Sample)
	}
	if dial.FirstSeen.IsZero() || dial.LastSeen.Before(dial.FirstSeen) {
		t.Fatalf("timestamps = %v/%v", dial.FirstSeen, dial.LastSeen)
	}
	huge := errorByClass(snapshot.Errors, "huge_message")
	if huge == nil || len(huge.Message) != maxErrorMessageBytes {
		t.Fatalf("truncated message length = %d, want %d", len(huge.Message), maxErrorMessageBytes)
	}
	unknown := errorByClass(snapshot.Errors, "unknown")
	if unknown == nil || unknown.Side != "generator" {
		t.Fatalf("default class = %+v", unknown)
	}
}

func TestErrorClassCap(t *testing.T) {
	collector, base := newTestCollector(t)
	for index := 0; index < 60; index++ {
		collector.RecordError(fmt.Sprintf("class-%02d", index), "request", "boom", "")
	}
	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Errors) > maxErrorClasses {
		t.Fatalf("errors = %d, want <= %d", len(snapshot.Errors), maxErrorClasses)
	}
	var total int64
	for _, stat := range snapshot.Errors {
		total += stat.Count
	}
	if total != 60 {
		t.Fatalf("error occurrences = %d, want 60", total)
	}
	overflow := errorByClass(snapshot.Errors, otherMetricName)
	if overflow == nil || overflow.Count != int64(60-(maxErrorClasses-1)) {
		t.Fatalf("overflow = %+v, want count %d", overflow, 60-(maxErrorClasses-1))
	}
}

func TestMetricCardinalityCap(t *testing.T) {
	collector := New(Options{RunID: "cardinality", StartedAt: time.Unix(1700000000, 0)})
	base := time.Unix(1700000000, 0)
	const extra = 200
	for index := 0; index < maxMetricNames+extra; index++ {
		collector.RecordRequest(fmt.Sprintf("req-%04d", index), model.OutcomeGeneratorError, 0, 0, 0, "")
	}
	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if len(snapshot.Requests) > maxMetricNames {
		t.Fatalf("requests = %d, want <= %d", len(snapshot.Requests), maxMetricNames)
	}
	var total int64
	for _, stats := range snapshot.Requests {
		total += stats.Total
	}
	if total != int64(maxMetricNames+extra) {
		t.Fatalf("request total = %d, want %d", total, maxMetricNames+extra)
	}
	overflow := requestByName(snapshot.Requests, otherMetricName)
	if overflow == nil {
		t.Fatalf("missing %q metric", otherMetricName)
	}
	if overflow.Total != int64(extra+1) {
		t.Fatalf("other total = %d, want %d", overflow.Total, extra+1)
	}
	notes := strings.Join(snapshot.Quality.Notes, "\n")
	if !strings.Contains(notes, "cardinality") {
		t.Fatalf("quality notes missing cardinality warning: %v", snapshot.Quality.Notes)
	}

	// Transaction names have their own cardinality budget.
	transactionCollector := New(Options{StartedAt: base})
	for index := 0; index < maxMetricNames+50; index++ {
		transactionCollector.RecordTransaction(fmt.Sprintf("tx-%04d", index), model.OutcomeGeneratorError, 0)
	}
	transactionSnapshot := transactionCollector.Snapshot(base.Add(time.Second), false)
	if len(transactionSnapshot.Transactions) > maxMetricNames {
		t.Fatalf("transactions = %d, want <= %d", len(transactionSnapshot.Transactions), maxMetricNames)
	}
	if requestByName(snapshot.Requests, "req-0000") == nil {
		t.Fatal("first request name should be tracked")
	}
}

func TestFinalSnapshot(t *testing.T) {
	collector, base := newTestCollector(t)
	for index := 0; index < 10; index++ {
		collector.RecordRequest("a", model.OutcomeSuccess, time.Millisecond, 0, 0, "")
	}
	collector.Tick(base.Add(time.Second), model.GeneratorSnapshot{State: model.HealthCritical, CPU: 0.99})
	finishedAt := base.Add(1500 * time.Millisecond)
	snapshot := collector.FinalSnapshot(finishedAt)

	if snapshot.FinishedAt == nil || !snapshot.FinishedAt.Equal(finishedAt) {
		t.Fatalf("FinishedAt = %v, want %v", snapshot.FinishedAt, finishedAt)
	}
	if snapshot.Status != model.RunStatusCompleted {
		t.Fatalf("Status = %q, want completed", snapshot.Status)
	}
	if snapshot.ElapsedSeconds != 1.5 {
		t.Fatalf("ElapsedSeconds = %v, want 1.5", snapshot.ElapsedSeconds)
	}
	if !nearlyEqual(snapshot.QPS.Avg, 10.0/1.5, 1e-9) {
		t.Fatalf("QPS.Avg = %v, want %v", snapshot.QPS.Avg, 10.0/1.5)
	}
	if !snapshot.Quality.GeneratorLimited || snapshot.Quality.HealthState != model.HealthCritical {
		t.Fatalf("quality = %+v", snapshot.Quality)
	}
	if len(snapshot.Quality.Notes) == 0 {
		t.Fatal("critical quality should add a note")
	}
	if len(snapshot.Series) != 1 {
		t.Fatalf("final series = %d, want 1", len(snapshot.Series))
	}
}

func TestSetStatusAndPreflight(t *testing.T) {
	collector, base := newTestCollector(t)
	warnings := []model.PreflightWarning{{Level: "warn", Code: "dns_resolve_failed", Message: "nope"}}
	collector.SetPreflight(warnings)
	collector.SetStatus(model.RunStatusAborted)

	snapshot := collector.Snapshot(base.Add(time.Second), false)
	if snapshot.Status != model.RunStatusAborted {
		t.Fatalf("Status = %q, want aborted", snapshot.Status)
	}
	if len(snapshot.Preflight) != 1 || snapshot.Preflight[0].Code != "dns_resolve_failed" {
		t.Fatalf("Preflight = %+v", snapshot.Preflight)
	}
	final := collector.FinalSnapshot(base.Add(2 * time.Second))
	if final.Status != model.RunStatusAborted {
		t.Fatalf("final Status = %q, want aborted", final.Status)
	}
	warnings[0].Message = "mutated"
	if collector.Snapshot(base.Add(3*time.Second), false).Preflight[0].Message == "mutated" {
		t.Fatal("SetPreflight did not copy its input")
	}
}

func TestEmptySnapshot(t *testing.T) {
	collector, base := newTestCollector(t)
	snapshot := collector.Snapshot(base, false)
	if snapshot.ElapsedSeconds != 0 {
		t.Fatalf("ElapsedSeconds = %v, want 0", snapshot.ElapsedSeconds)
	}
	if snapshot.QPS.Avg != 0 || snapshot.QPS.Current != 0 || snapshot.QPS.FailureRate != 0 {
		t.Fatalf("empty QPS = %+v", snapshot.QPS)
	}
	if len(snapshot.Requests) != 0 || len(snapshot.Transactions) != 0 || len(snapshot.Errors) != 0 {
		t.Fatalf("empty snapshot has data: %+v", snapshot)
	}
	if snapshot.Quality.HealthState != model.HealthOK {
		t.Fatalf("health state = %q, want ok", snapshot.Quality.HealthState)
	}
	if snapshot.Latency.Request.Count != 0 || snapshot.Latency.Transaction.Count != 0 {
		t.Fatalf("empty latency = %+v", snapshot.Latency)
	}
}

func TestCollectorConcurrentUse(t *testing.T) {
	collector, base := newTestCollector(t)
	const (
		goroutines = 8
		iterations = 300
	)
	outcomes := []model.Outcome{model.OutcomeSuccess, model.OutcomeTargetError, model.OutcomeGeneratorError}
	var wait sync.WaitGroup
	for goroutine := 0; goroutine < goroutines; goroutine++ {
		wait.Add(1)
		go func(id int) {
			defer wait.Done()
			for iteration := 0; iteration < iterations; iteration++ {
				outcome := outcomes[iteration%len(outcomes)]
				collector.RecordRequest(fmt.Sprintf("req-%d", iteration%10), outcome,
					time.Duration(iteration%100)*time.Microsecond, int64(iteration), int64(iteration), "")
				collector.RecordTransaction(fmt.Sprintf("tx-%d", iteration%5), outcome,
					time.Duration(iteration%50)*time.Microsecond)
				collector.RecordError(fmt.Sprintf("err-%d", iteration%20), "request", "boom", "")
				collector.SetUsers(model.UsersSnapshot{Target: 100, Active: id*10 + iteration%10})
			}
		}(goroutine)
	}
	wait.Add(1)
	go func() {
		defer wait.Done()
		for step := 1; step <= 50; step++ {
			now := base.Add(time.Duration(step) * time.Second)
			collector.Tick(now, model.GeneratorSnapshot{State: model.HealthOK})
			_ = collector.Snapshot(now, step%2 == 0)
			_ = collector.Series()
		}
	}()
	wait.Wait()

	const expectedTotal = goroutines * iterations
	snapshot := collector.FinalSnapshot(base.Add(100 * time.Second))
	if snapshot.QPS.Total != expectedTotal {
		t.Fatalf("QPS.Total = %d, want %d", snapshot.QPS.Total, expectedTotal)
	}
	var counted int64
	for _, stats := range snapshot.Requests {
		counted += stats.Total
		if stats.Total != stats.Success+stats.TargetErrors+stats.GeneratorErrors {
			t.Fatalf("inconsistent stats: %+v", stats)
		}
	}
	if counted != expectedTotal {
		t.Fatalf("sum of request totals = %d, want %d", counted, expectedTotal)
	}
	if snapshot.QPS.Success+snapshot.QPS.TargetErrors+snapshot.QPS.GeneratorErrors != expectedTotal {
		t.Fatalf("outcome counts do not add up: %+v", snapshot.QPS)
	}
}

func TestSystemMetricsFlow(t *testing.T) {
	collector, base := newTestCollector(t)
	sys := model.SystemSnapshot{
		SampledAt: base,
		Health:    model.HealthOK,
		CPU:       model.SystemCPU{Total: 0.42, Available: true, PerCore: []float64{0.4, 0.44}},
		Memory:    model.SystemMemory{TotalMB: 16000, UsedMB: 8000, UsedPercent: 0.5, Available: true},
		DataDisk:  model.DiskUsage{Mount: "C:", TotalMB: 100000, UsedMB: 60000, UsedPercent: 0.6},
		DiskIO:    model.DiskIOStats{Available: true, ReadMBps: 2, WriteMBps: 1},
		NetIO:     model.NetIOStats{Available: true, RecvMBps: 3, SendMBps: 4},
		Process:   model.ProcessStats{RSSMB: 128, HeapMB: 40, Goroutines: 77},
	}
	gen := model.GeneratorSnapshot{State: model.HealthOK, CPU: 0.2, System: &sys}
	point := collector.Tick(base.Add(time.Second), gen)
	if point.System == nil {
		t.Fatal("tick point missing system metrics")
	}
	if !nearlyEqual(point.System.SystemCPU, 0.42, 1e-9) || !nearlyEqual(point.System.MemoryUsedPercent, 0.5, 1e-9) {
		t.Fatalf("system point = %+v", point.System)
	}
	snapshot := collector.Snapshot(base.Add(time.Second), true)
	if snapshot.Generator.System == nil || len(snapshot.Generator.System.CPU.PerCore) != 2 {
		t.Fatalf("snapshot generator system = %+v", snapshot.Generator.System)
	}
	if snapshot.Quality.GeneratorLimited {
		t.Fatal("healthy host must not limit the run")
	}

	sys.Health = model.HealthCritical
	sys.Warnings = []string{"内存使用 97%"}
	gen.System = &sys
	collector.Tick(base.Add(2*time.Second), gen)
	snapshot = collector.Snapshot(base.Add(2*time.Second), true)
	if !snapshot.Quality.GeneratorLimited {
		t.Fatal("critical host should mark generator limited")
	}
	found := false
	for _, note := range snapshot.Quality.Notes {
		if strings.Contains(note, "内存使用 97%") {
			found = true
		}
	}
	if !found {
		t.Fatalf("host warning note missing: %+v", snapshot.Quality.Notes)
	}
	if snapshot.Generator.System.Health != model.HealthCritical {
		t.Fatalf("generator system health = %s", snapshot.Generator.System.Health)
	}
}
