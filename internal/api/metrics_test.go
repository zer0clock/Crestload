package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"crestload/internal/model"
)

type failingResponseWriter struct {
	header http.Header
	wrote  bool
}

func (w *failingResponseWriter) Header() http.Header { return w.header }
func (w *failingResponseWriter) WriteHeader(int)     {}
func (w *failingResponseWriter) Write([]byte) (int, error) {
	w.wrote = true
	return 0, errors.New("write boom")
}

func TestMetricsNoActiveRun(t *testing.T) {
	server := testServer(t, Options{
		Manager: &fakeManager{},
		Host: &fakeHost{ok: true, current: model.SystemSnapshot{
			CPU:      model.SystemCPU{Total: 0.5},
			Memory:   model.SystemMemory{UsedPercent: 0.6},
			DataDisk: model.DiskUsage{UsedPercent: 0.7},
			DiskIO:   model.DiskIOStats{ReadMBps: 1, WriteMBps: 2},
			NetIO:    model.NetIOStats{RecvMBps: 3, SendMBps: 4},
		}},
	})
	rec := serve(server, http.MethodGet, "/metrics", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"crestload_build_info{", "crestload_run_active 0",
		"crestload_host_cpu_ratio 0.5", "crestload_host_memory_used_ratio 0.6",
		"crestload_host_disk_used_ratio 0.7", "crestload_host_net_recv_mbps 3",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "crestload_qps_avg") {
		t.Fatalf("run metrics without active run:\n%s", body)
	}
}

func TestMetricsActiveRun(t *testing.T) {
	active := model.Snapshot{
		RunID: "run_1", Name: "shop \"quoted\"\nnewline", Status: model.RunStatusRunning,
		Script:              model.ScriptInfo{Name: "shop.yaml"},
		QPS:                 model.Rate{Current: 10, Avg: 20, SuccessAvg: 19, Success: 100, TargetErrors: 2, GeneratorErrors: 1, FailureRate: 0.03},
		TPS:                 model.Rate{Current: 5, Avg: 8, Success: 20, TargetErrors: 1, GeneratorErrors: 1},
		Latency:             model.LatencySnapshot{Request: model.Quantiles{P50MS: 10, P95MS: 20, P99MS: 30}},
		Users:               model.UsersSnapshot{Target: 10, Active: 9, Spawned: 10, Stopped: 0},
		ScheduledIterations: 500, DroppedIterations: 7,
		Generator: model.GeneratorSnapshot{State: model.HealthWarn, CPU: 0.5, GCCPU: 0.1, SchedP99MS: 2},
		Quality:   model.Quality{GeneratorLimited: true},
		Errors: []model.ErrorStat{
			{Class: "http", Side: "target", Count: 5},
			{Class: "dns", Side: "generator", Count: 2},
			{Class: "extra", Side: "target", Count: 1},
			{Class: "e4", Side: "target"}, {Class: "e5", Side: "target"},
			{Class: "e6", Side: "target"}, {Class: "e7", Side: "target"},
			{Class: "e8", Side: "target"}, {Class: "e9", Side: "target"},
			{Class: "e10", Side: "target"}, {Class: "e11", Side: "target"},
			{Class: "e12", Side: "target"},
		},
	}
	server := testServer(t, Options{Manager: &fakeManager{active: &active}})
	rec := serve(server, http.MethodGet, "/metrics", nil)
	body := rec.Body.String()
	for _, want := range []string{
		"crestload_run_active 1", "crestload_run_info{", "crestload_qps_avg 20",
		"crestload_tps_avg 8", "crestload_failure_rate 0.03",
		"crestload_request_duration_seconds{quantile=\"0.95\"} 0.02",
		"crestload_requests_total{outcome=\"success\"} 100",
		"crestload_users{state=\"active\"} 9", "crestload_scheduled_iterations_total 500",
		"crestload_dropped_iterations_total 7", "crestload_generator_limited 1",
		"crestload_errors_total{side=\"target\",class=\"http\"} 5",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "crestload_host_cpu_ratio") {
		t.Fatal("host metrics rendered without a host monitor")
	}
}

func TestMetricsMethodNotAllowed(t *testing.T) {
	server := testServer(t, Options{Manager: &fakeManager{}})
	rec := serve(server, http.MethodPost, "/metrics", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestMetricsWriteError(t *testing.T) {
	server := testServer(t, Options{Manager: &fakeManager{}})
	rec := &failingResponseWriter{header: http.Header{}}
	server.handleMetrics(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !rec.wrote {
		t.Fatal("handler did not attempt to write metrics")
	}
}

func TestLabelValue(t *testing.T) {
	got := labelValue("a\\b\"c\nd")
	want := "a\\\\b\\\"c\\nd"
	if got != want {
		t.Fatalf("labelValue = %q, want %q", got, want)
	}
}
