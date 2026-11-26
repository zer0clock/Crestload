package api_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gostress/internal/api"
	"gostress/internal/control"
	"gostress/internal/health"
	"gostress/internal/metrics"
	"gostress/internal/model"
	gostressruntime "gostress/internal/runtime"
	"gostress/internal/store"
)

type testEnv struct {
	api    *httptest.Server
	target *httptest.Server
	mgr    *control.Manager
	store  *store.Store
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"path":"/health"}`)
	}))
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Now().UTC()
	host := &fakeHostMonitor{
		current: model.SystemSnapshot{
			SampledAt: now,
			Health:    model.HealthOK,
			CPU:       model.SystemCPU{Total: 0.25, Available: true, PerCore: []float64{0.2, 0.3}},
			Memory:    model.SystemMemory{TotalMB: 16384, UsedMB: 8192, AvailableMB: 8192, UsedPercent: 0.5, Available: true},
			DataDisk:  model.DiskUsage{Mount: "C:", TotalMB: 100000, UsedMB: 50000, FreeMB: 50000, UsedPercent: 0.5},
			DiskIO:    model.DiskIOStats{Available: true, ReadMBps: 2.5, WriteMBps: 1.5},
			NetIO:     model.NetIOStats{Available: true, RecvMBps: 1.2, SendMBps: 2.3},
			Process:   model.ProcessStats{RSSMB: 200, HeapMB: 80, Goroutines: 500},
		},
		series: []model.SystemPoint{{T: now.Unix(), SystemCPU: 0.25, MemoryUsedPercent: 0.5}},
		ch:     make(chan model.SystemSnapshot, 1),
	}
	mgr, err := control.New(control.Deps{
		Store: st,
		NewCollector: func(o control.CollectorOptions) control.Collector {
			return metrics.New(metrics.Options{
				RunID: o.RunID, RunName: o.RunName, StartedAt: o.StartedAt,
				Config: o.Config, Script: o.Script,
			})
		},
		NewHealth: func(o control.HealthOptions) control.HealthMonitor {
			return health.New(health.Config{Thresholds: o.Thresholds})
		},
		Preflight:    health.Preflight,
		Environment:  health.Environment,
		Host:         host.Current,
		Logger:       log,
		TickInterval: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	compiler := func(src model.Script, cfg model.RunConfig) (control.Runtime, error) {
		return gostressruntime.Compile(src, cfg, os.Getenv)
	}
	server, err := api.New(api.Options{
		Manager: mgr, Store: st, Validate: gostressruntime.Validate, Compile: compiler,
		System: func() api.SystemInfo {
			env := health.Environment()
			return api.SystemInfo{Hostname: env.Hostname, OS: env.OS, Arch: env.Arch, CPUs: env.CPUs, GoVersion: env.GoVersion, Defaults: model.DefaultRunConfig(), CPUModel: "Test CPU"}
		},
		Environment: health.Environment,
		Host:        host,
		Logger:      log, MaxScriptBytes: 2 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = mgr.Shutdown(ctx)
		httpServer.Close()
		target.Close()
	})
	return &testEnv{api: httpServer, target: target, mgr: mgr, store: st}
}

func (e *testEnv) doJSON(t *testing.T, method, path string, body any, want int) map[string]any {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.api.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s %s: status %d want %d body=%s", method, path, resp.StatusCode, want, data)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s: decode: %v", method, path, err)
	}
	return out
}

func TestAPIEndToEnd(t *testing.T) {
	env := newTestEnv(t)
	about := env.doJSON(t, http.MethodGet, "/api/v1/about", nil, http.StatusOK)
	if about["version"] == "" {
		t.Fatalf("about: %+v", about)
	}
	env.doJSON(t, http.MethodGet, "/api/v1/healthz", nil, http.StatusOK)
	system := env.doJSON(t, http.MethodGet, "/api/v1/system", nil, http.StatusOK)
	if system["defaults"] == nil {
		t.Fatalf("system: %+v", system)
	}

	yamlSource := fmt.Sprintf(`
version: 1
name: api-test
defaults:
  base_url: %s
  timeout_ms: 2000
flows:
  - name: smoke
    wait_ms: {min_ms: 5, max_ms: 10}
    steps:
      - request:
          name: health
          method: GET
          path: /health
          expect: {status: 200, body_contains: "ok"}
`, env.target.URL)
	created := env.doJSON(t, http.MethodPost, "/api/v1/scripts", map[string]any{
		"name": "api-test", "type": "yaml", "content": yamlSource,
	}, http.StatusCreated)
	scriptID, _ := created["id"].(string)
	if scriptID == "" {
		t.Fatalf("script create: %+v", created)
	}

	result := env.doJSON(t, http.MethodPost, "/api/v1/scripts/validate", map[string]any{
		"name": "x", "type": "yaml", "content": "version: 1\nflows: []\n",
	}, http.StatusOK)
	if valid, _ := result["valid"].(bool); valid {
		t.Fatalf("expected invalid validation: %+v", result)
	}

	cfg := model.DefaultRunConfig()
	cfg.ScriptID = scriptID
	cfg.Users = 5
	cfg.SpawnRate = 50
	cfg.DurationSeconds = 1
	cfg.HTTP.MaxConnsPerHost = 5
	cfg.Normalize()
	cfgBody := map[string]any{
		"script_id": scriptID, "users": 5, "spawn_rate": 50, "duration_seconds": 1,
		"seed": 77, "http": map[string]any{"timeout_ms": 2000, "max_conns_per_host": 5},
	}
	started := env.doJSON(t, http.MethodPost, "/api/v1/runs", cfgBody, http.StatusAccepted)
	runID, _ := started["run_id"].(string)
	if runID == "" {
		t.Fatalf("run start: %+v", started)
	}

	// Snapshot with series.
	snap := env.doJSON(t, http.MethodGet, "/api/v1/runs/"+runID+"?series=10", nil, http.StatusOK)
	if snap["status"] != "running" {
		t.Logf("snapshot status: %v", snap["status"])
	}

	// SSE initial snapshot.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.api.URL+"/api/v1/runs/"+runID+"/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	foundSnapshot := false
	foundPoint := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: snapshot") {
			foundSnapshot = true
		}
		if strings.HasPrefix(line, "event: point") {
			foundPoint = true
		}
		if foundSnapshot && foundPoint {
			break
		}
	}
	if !foundSnapshot {
		t.Fatal("SSE did not send an initial snapshot")
	}
	if !foundPoint {
		t.Fatal("SSE did not send a realtime point event")
	}

	// Wait for completion.
	var final map[string]any
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		final = env.doJSON(t, http.MethodGet, "/api/v1/runs/"+runID, nil, http.StatusOK)
		if final["status"] == "completed" || final["status"] == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if final["status"] != "completed" {
		t.Fatalf("run did not complete: %+v", final)
	}
	report := env.doJSON(t, http.MethodGet, "/api/v1/runs/"+runID+"/report", nil, http.StatusOK)
	qps, _ := report["qps"].(map[string]any)
	if total, _ := qps["total"].(float64); total <= 0 {
		t.Fatalf("report has no requests: %+v", report["qps"])
	}
	tps, _ := report["tps"].(map[string]any)
	if total, _ := tps["total"].(float64); total <= 0 {
		t.Fatalf("report has no transactions: %+v", report["tps"])
	}
	if report["script_content"] == nil || report["environment"] == nil {
		t.Fatalf("report missing script/environment: keys=%v", report)
	}

	// Export zip.
	zipResp, err := http.Get(env.api.URL + "/api/v1/runs/" + runID + "/export.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer zipResp.Body.Close()
	if zipResp.StatusCode != http.StatusOK {
		t.Fatalf("export status %d", zipResp.StatusCode)
	}
	body, _ := io.ReadAll(zipResp.Body)
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"report.json", "requests.csv", "transactions.csv", "series.csv", "errors.csv"} {
		if !names[want] {
			t.Fatalf("zip missing %s: %v", want, names)
		}
	}

	history := env.doJSON(t, http.MethodGet, "/api/v1/runs", nil, http.StatusOK)
	if total, _ := history["total"].(float64); total < 1 {
		t.Fatalf("history empty: %+v", history)
	}
	env.doJSON(t, http.MethodDelete, "/api/v1/runs/"+runID, nil, http.StatusOK)
	env.doJSON(t, http.MethodGet, "/api/v1/runs/"+runID, nil, http.StatusNotFound)
}

func TestAPIRejectsInvalidScript(t *testing.T) {
	env := newTestEnv(t)
	resp, err := http.Post(env.api.URL+"/api/v1/scripts", "application/json",
		strings.NewReader(`{"name":"bad","type":"yaml","content":"version: 1\nflows: []\n"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, data)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	errObj, _ := body["error"].(map[string]any)
	if errObj["code"] != "invalid_script" {
		t.Fatalf("unexpected error: %+v", body)
	}
}

type fakeHostMonitor struct {
	current model.SystemSnapshot
	series  []model.SystemPoint
	ch      chan model.SystemSnapshot
}

func (f *fakeHostMonitor) Current() (model.SystemSnapshot, bool) {
	return f.current, f.current.SampledAt.Unix() > 0
}
func (f *fakeHostMonitor) Series(limit int) []model.SystemPoint {
	out := append([]model.SystemPoint(nil), f.series...)
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}
func (f *fakeHostMonitor) Subscribe() (<-chan model.SystemSnapshot, func()) {
	return f.ch, func() {}
}
func (f *fakeHostMonitor) StaticInfo() model.HostInfo {
	return model.HostInfo{Hostname: "test-host", OS: "windows", Arch: "amd64", CPUModel: "Test CPU", CPUCores: 8, MemoryTotalMB: 16384}
}

func TestAPIHostEndpoints(t *testing.T) {
	env := newTestEnv(t)
	body := env.doJSON(t, http.MethodGet, "/api/v1/host?window=60", nil, http.StatusOK)
	current, ok := body["current"].(map[string]any)
	if !ok || current["health"] != "ok" {
		t.Fatalf("host current: %+v", body["current"])
	}
	series, ok := body["series"].([]any)
	if !ok || len(series) == 0 {
		t.Fatalf("host series: %+v", body["series"])
	}
	envObj, ok := body["environment"].(map[string]any)
	if !ok || envObj["cpu_model"] != "Test CPU" {
		t.Fatalf("host environment: %+v", body["environment"])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.api.URL+"/api/v1/host/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	found := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: host") {
			found = true
		}
		if found && strings.HasPrefix(line, "data: ") {
			var payload map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
				t.Fatalf("host SSE payload: %v", err)
			}
			if payload["current"] == nil || payload["point"] == nil {
				t.Fatalf("host SSE missing fields: %+v", payload)
			}
			return
		}
	}
	t.Fatalf("host SSE did not send a host event (scanner err=%v)", scanner.Err())
}
