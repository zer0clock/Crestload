package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

// waitRunsIdle blocks until the single active-run slot is free so a follow-up
// DELETE cannot race the manager's asynchronous run teardown.
func waitRunsIdle(t *testing.T, env *testEnv) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if body := env.doJSON(t, http.MethodGet, "/api/v1/runs/active", nil, http.StatusOK); body == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("manager still reports an active run")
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
