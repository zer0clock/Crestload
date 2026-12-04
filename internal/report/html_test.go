package report

import (
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func richReport() model.Report {
	report := compareReport()
	report.RunID = "run_html"
	report.Name = "shop"
	report.Status = model.RunStatusCompleted
	report.Script = model.ScriptInfo{Name: "shop.yaml", Hash: "sha256:x"}
	report.ElapsedSeconds = 30
	report.StartedAt = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	report.ScheduledIterations = 120
	report.DroppedIterations = 3
	report.Validity = &model.Validity{OK: false, Reasons: []string{"generator health critical"}}
	report.Thresholds = []model.ThresholdResult{
		{Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 10}, Actual: 100, Passed: true},
		{Threshold: model.Threshold{Scope: "request", Name: "GET /x", Stat: "p95", Op: "lt", Value: 100}, Actual: 500, Passed: false},
	}
	report.ThresholdAborted = true
	report.Quality.Notes = []string{"note one"}
	report.Series = []model.SeriesPoint{{T: 0, QPS: 10, P95RequestMS: 5, TargetErrors: 1}, {T: 1, QPS: 20, P95RequestMS: 6}}
	report.Requests = []model.RequestStats{{Name: "GET /x", Total: 10, TargetErrors: 1, QPS: 5, Quantiles: model.Quantiles{P95MS: 5, P99MS: 6, P999MS: 7}}}
	report.Transactions = []model.TransactionStats{{Name: "checkout", Total: 3, TPS: 1, Quantiles: model.Quantiles{P95MS: 9, P99MS: 10}}}
	report.Errors = []model.ErrorStat{{Class: "http", Side: "target", Message: "boom", Count: 2}}
	report.StatusCodes = []model.StatusCodeStat{{Code: 200, Count: 9}, {Code: 500, Count: 1}}
	report.Latency.Breakdown = &model.TimingBreakdown{TTFB: model.TimingPhase{P95MS: 3, AvgMS: 2, Count: 2}}
	report.Capacity = &model.CapacityEstimate{SLO: model.CapacitySLO{P95MS: 100, MaxFailureRate: 0.01, WindowSeconds: 10}, QPS: 42.5, Users: 5, SustainedSeconds: 10}
	report.Generator = model.GeneratorSnapshot{State: model.HealthWarn, CPU: 0.5, GCCPU: 0.1, SchedP99MS: 2,
		System: &model.SystemSnapshot{CPU: model.SystemCPU{Total: 0.4}, Memory: model.SystemMemory{UsedPercent: 0.5}}}
	report.Environment = model.Environment{Hostname: "host", OS: "windows", Arch: "amd64", CPUs: 8, GoVersion: "go1.27", CrestloadVersion: "dev"}
	return report
}

func TestHTMLRichReport(t *testing.T) {
	data := string(HTML(richReport()))
	for _, want := range []string{
		"<!doctype html>", "<title>Crestload report run_html</title>", "shop", "结论",
		"结果不可用于容量判断", "generator health critical", "门禁失败", "已因阈值提前中止",
		"note one", "关键指标", "趋势", "阈值", "SLO 容量点", "42.5 QPS",
		"请求", "事务", "错误", "状态码", "延迟分解", "生成端", "环境", "</html>",
	} {
		if !strings.Contains(data, want) {
			t.Fatalf("html missing %q", want)
		}
	}
	if strings.Contains(data, "<script") {
		t.Fatal("report must not contain scripts")
	}
}

func TestHTMLMinimalReport(t *testing.T) {
	data := string(HTML(model.Report{Snapshot: model.Snapshot{RunID: "run_min"}}))
	for _, want := range []string{"run_min", "schema v0", "<footer>"} {
		if !strings.Contains(data, want) {
			t.Fatalf("minimal html missing %q", want)
		}
	}
	if strings.Contains(data, "趋势") || strings.Contains(data, "阈值") {
		t.Fatalf("minimal html rendered empty sections: %s", data)
	}
}

func TestHTMLCapacityReasonAndBadges(t *testing.T) {
	report := richReport()
	report.Capacity = &model.CapacityEstimate{Reason: "no window met the SLO", SLO: model.CapacitySLO{P95MS: 50}}
	report.Validity = &model.Validity{OK: true}
	report.Thresholds = nil
	report.ThresholdAborted = false
	data := string(HTML(report))
	if !strings.Contains(data, "no window met the SLO") || !strings.Contains(data, "有效结果") {
		t.Fatalf("capacity reason missing: %s", data)
	}
	for _, status := range []model.RunStatus{model.RunStatusFailed, model.RunStatusAborted, model.RunStatusRunning} {
		report.Status = status
		if out := string(HTML(report)); !strings.Contains(out, "badge") {
			t.Fatalf("status %s badge missing", status)
		}
	}
}

func TestHTMLErrorLimit(t *testing.T) {
	report := richReport()
	report.Errors = nil
	for i := 0; i < 25; i++ {
		report.Errors = append(report.Errors, model.ErrorStat{Class: "c", Side: "target", Count: int64(i)})
	}
	data := string(HTML(report))
	if strings.Count(data, "<tr><td>c</td>") != 20 {
		t.Fatalf("error rows = %d, want 20", strings.Count(data, "<tr><td>c</td>"))
	}
}

func TestHTMLFooterTimestamp(t *testing.T) {
	stamp := time.Date(2026, 11, 26, 1, 2, 3, 0, time.UTC)
	report := model.Report{Snapshot: model.Snapshot{RunID: "run_ts", StartedAt: stamp, FinishedAt: &stamp}}
	if out := string(HTML(report)); !strings.Contains(out, "run 2026-11-26T01:02:03Z") {
		t.Fatalf("footer timestamp missing: %s", out)
	}
	report.FinishedAt = nil
	if out := string(HTML(report)); !strings.Contains(out, "run 2026-11-26T01:02:03Z") {
		t.Fatalf("started timestamp missing: %s", out)
	}
}

func TestHTMLNamesAndLimits(t *testing.T) {
	if displayName(model.Report{Snapshot: model.Snapshot{Name: "n"}}) != "n" {
		t.Fatal("name fallback")
	}
	if displayName(model.Report{Snapshot: model.Snapshot{RunID: "r", Script: model.ScriptInfo{Name: "s"}}}) != "s" {
		t.Fatal("script fallback")
	}
	if displayName(model.Report{Snapshot: model.Snapshot{RunID: "r"}}) != "r" {
		t.Fatal("run id fallback")
	}
	requests := make([]model.RequestStats, 0, 25)
	transactions := make([]model.TransactionStats, 0, 25)
	for i := 0; i < 25; i++ {
		requests = append(requests, model.RequestStats{Name: "r", Total: int64(i)})
		transactions = append(transactions, model.TransactionStats{Name: "t", Total: int64(i)})
	}
	if len(topRequests(requests, 20)) != 20 || len(topTransactions(transactions, 20)) != 20 {
		t.Fatal("topN limits not applied")
	}
	if topRequests(requests, 20)[0].Total != 24 {
		t.Fatal("topRequests not sorted descending")
	}
}

func TestHTMLTargetMetrics(t *testing.T) {
	report := model.Report{Snapshot: model.Snapshot{
		RunID: "run_target", Status: model.RunStatusCompleted,
		Quality: model.Quality{HealthState: model.HealthOK},
		Target: &model.TargetMetricsReport{
			URL: "http://prom", IntervalSeconds: 5, Errors: 2, LastError: "prom down",
			Samples: []model.TargetSample{{Values: map[string]float64{"cpu": 1}}},
			Summary: []model.TargetSeriesStat{{Name: "cpu", Min: 0.5, Mean: 0.75, Max: 1, Last: 1, Samples: 4}},
		},
	}}
	out := string(HTML(report))
	for _, want := range []string{"目标侧指标", "http://prom", "cpu", "0.75", "prom down"} {
		if !strings.Contains(out, want) {
			t.Fatalf("html missing %q", want)
		}
	}
	if strings.Contains(string(HTML(model.Report{})), "目标侧指标") {
		t.Fatal("empty report rendered target section")
	}
}
