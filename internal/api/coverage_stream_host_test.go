package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func shortenHeartbeat(t *testing.T) {
	t.Helper()
	old := sseHeartbeat
	sseHeartbeat = 10 * time.Millisecond
	t.Cleanup(func() { sseHeartbeat = old })
}

func hostRequest() *http.Request {
	return httptest.NewRequest(http.MethodGet, "/api/v1/host/stream", nil)
}

func TestHandleHostUnavailable(t *testing.T) {
	s := testServer(t, Options{})
	if rec := serve(s, http.MethodGet, "/api/v1/host", nil); rec.Code != http.StatusServiceUnavailable || responseErrorCode(t, rec) != "host_unavailable" {
		t.Fatalf("host unavailable = %d %s", rec.Code, rec.Body.String())
	}
	rec := serve(s, http.MethodGet, "/api/v1/host/stream", nil)
	if rec.Code != http.StatusServiceUnavailable || responseErrorCode(t, rec) != "host_unavailable" {
		t.Fatalf("host stream unavailable = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleHostWindowAndEnvironment(t *testing.T) {
	now := time.Now().UTC()
	host := &fakeHost{
		current: model.SystemSnapshot{SampledAt: now, CPU: model.SystemCPU{Total: 0.5}},
		ok:      true,
		series:  []model.SystemPoint{{T: now.Unix(), SystemCPU: 0.5}},
		info: model.HostInfo{
			Hostname: "host-a", OS: "windows", Arch: "amd64", CPUCores: 8,
			CPUModel: "Test CPU", MemoryTotalMB: 16384, KernelVersion: "10.0", UptimeSeconds: 99,
		},
	}
	s := testServer(t, Options{Host: host})
	cases := map[string]int{"?window=1": 30, "?window=10000": 900, "?window=abc": 300, "?window=120": 120}
	for query, want := range cases {
		body := decodeResponse(t, serve(s, http.MethodGet, "/api/v1/host"+query, nil))
		if body["window_seconds"] != float64(want) {
			t.Fatalf("host%s window = %v want %d", query, body["window_seconds"], want)
		}
		current, _ := body["current"].(map[string]any)
		if cpu, _ := current["cpu"].(map[string]any); cpu["total"] != 0.5 {
			t.Fatalf("host current = %+v", body["current"])
		}
		env, _ := body["environment"].(map[string]any)
		if env["cpu_model"] != "Test CPU" || env["kernel_version"] != "10.0" || env["uptime_seconds"] != float64(99) || env["hostname"] != "host-a" {
			t.Fatalf("host environment = %+v", body["environment"])
		}
	}

	host.ok = false
	stale := decodeResponse(t, serve(s, http.MethodGet, "/api/v1/host", nil))
	if series, _ := stale["series"].([]any); len(series) != 1 {
		t.Fatalf("host series without live sample = %+v", stale["series"])
	}
}

func TestHostStreamUnsupported(t *testing.T) {
	s := testServer(t, Options{Host: &fakeHost{ch: make(chan model.SystemSnapshot)}})
	w := &noFlushWriter{}
	req := hostRequest()
	s.handleHostStream(w, req)
	if w.status != http.StatusInternalServerError {
		t.Fatalf("host stream unsupported status = %d", w.status)
	}
}

func TestHostStreamEventsAndClose(t *testing.T) {
	now := time.Now().UTC()
	ch := make(chan model.SystemSnapshot, 2)
	host := &fakeHost{
		current: model.SystemSnapshot{SampledAt: now, CPU: model.SystemCPU{Total: 0.1}},
		ok:      true,
		ch:      ch,
	}
	s := testServer(t, Options{Host: host})
	ch <- model.SystemSnapshot{CPU: model.SystemCPU{Total: 0.2}}
	ch <- model.SystemSnapshot{CPU: model.SystemCPU{Total: 0.3}}
	close(ch)
	rec := httptest.NewRecorder()
	runHandler(t, s.handleHostStream, rec, hostRequest())
	if !strings.Contains(rec.Body.String(), "event: host") || !strings.Contains(rec.Body.String(), `"current"`) {
		t.Fatalf("host stream body = %q", rec.Body.String())
	}
	if host.unsubCount != 1 {
		t.Fatalf("host unsubscribe calls = %d", host.unsubCount)
	}
}

func TestHostStreamZeroTimestamp(t *testing.T) {
	ch := make(chan model.SystemSnapshot, 1)
	host := &fakeHost{ch: ch, ok: false}
	s := testServer(t, Options{Host: host})
	ch <- model.SystemSnapshot{CPU: model.SystemCPU{Total: 0.4}}
	close(ch)
	rec := httptest.NewRecorder()
	runHandler(t, s.handleHostStream, rec, hostRequest())
	body := rec.Body.String()
	if !strings.Contains(body, "event: host") || strings.Contains(body, `"t":0`) {
		t.Fatalf("host stream zero timestamp body = %q", body)
	}
}

func TestHostStreamEventWriteError(t *testing.T) {
	ch := make(chan model.SystemSnapshot, 1)
	host := &fakeHost{ch: ch}
	s := testServer(t, Options{Host: host})
	ch <- model.SystemSnapshot{CPU: model.SystemCPU{Total: 0.1}}
	w := newFailWriter(-1)
	w.failOn = func(p []byte) bool { return strings.Contains(string(p), "event: host") }
	runHandler(t, s.handleHostStream, w, hostRequest())
	if !w.flushed {
		t.Fatal("host stream never flushed")
	}
}

func TestHostStreamHeartbeatError(t *testing.T) {
	shortenHeartbeat(t)
	host := &fakeHost{ch: make(chan model.SystemSnapshot)}
	s := testServer(t, Options{Host: host})
	w := newFailWriter(-1)
	w.failOn = func(p []byte) bool { return strings.Contains(string(p), ": ping") }
	runHandler(t, s.handleHostStream, w, hostRequest())
	if !w.flushed {
		t.Fatal("host stream never flushed")
	}
	if host.unsubCount != 1 {
		t.Fatalf("host unsubscribe calls = %d", host.unsubCount)
	}
}

func TestHostStreamHeartbeatFlush(t *testing.T) {
	shortenHeartbeat(t)
	host := &fakeHost{ch: make(chan model.SystemSnapshot)}
	s := testServer(t, Options{Host: host})
	ctx, cancel := context.WithCancel(context.Background())
	req := hostRequest().WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleHostStream(rec, req)
		close(done)
	}()
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("host stream did not return")
	}
	if !strings.Contains(rec.Body.String(), ": ping") {
		t.Fatalf("host heartbeat missing: %q", rec.Body.String())
	}
}

func TestHostStreamContextDone(t *testing.T) {
	host := &fakeHost{ch: make(chan model.SystemSnapshot)}
	s := testServer(t, Options{Host: host})
	ctx, cancel := context.WithCancel(context.Background())
	req := hostRequest().WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleHostStream(rec, req)
		close(done)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("host stream ignored context cancellation")
	}
	if host.unsubCount != 1 {
		t.Fatalf("host unsubscribe calls = %d", host.unsubCount)
	}
}
