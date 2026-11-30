package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBuildOptionsParsesDelay(t *testing.T) {
	opts, err := buildOptions([]string{"--listen", "127.0.0.1:0", "--delay-ms", "1500"}, io.Discard)
	if err != nil {
		t.Fatalf("buildOptions = %v", err)
	}
	if opts.delay != 1500*time.Millisecond {
		t.Fatalf("delay = %v, want 1.5s", opts.delay)
	}
}

func TestBuildOptionsClampsNegativeDelay(t *testing.T) {
	opts, err := buildOptions([]string{"--delay-ms", "-5"}, io.Discard)
	if err != nil {
		t.Fatalf("buildOptions = %v", err)
	}
	if opts.delay != 0 {
		t.Fatalf("delay = %v, want 0", opts.delay)
	}
}

func TestWithDelayReturnsNextWhenDisabled(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := withDelay(next, 0)
	recorder := httptest.NewRecorder()
	started := time.Now()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("disabled delay slept %v", elapsed)
	}
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
}

func TestWithDelayWaitsBeforeServing(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := withDelay(next, 40*time.Millisecond)
	recorder := httptest.NewRecorder()
	started := time.Now()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	if elapsed := time.Since(started); elapsed < 40*time.Millisecond {
		t.Fatalf("delay = %v, want at least 40ms", elapsed)
	}
}

func TestWithDelayAbortsWhenClientGoesAway(t *testing.T) {
	called := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })
	handler := withDelay(next, time.Hour)

	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/health", nil).WithContext(ctx)
	cancel()

	started := time.Now()
	handler.ServeHTTP(httptest.NewRecorder(), request)
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("canceled request waited %v", elapsed)
	}
	if !called {
		t.Fatalf("next handler was not called after the client canceled")
	}
}
