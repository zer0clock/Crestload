package main

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestServeFailsWhenPprofCannotListen covers the early return when the
// profiling port is already taken; pprof must fail fast, not half-start.
func TestServeFailsWhenPprofCannotListen(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	capture(t)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := startServe(t, ctx, []string{
		"--listen", freeAddr(t),
		"--data-dir", filepath.Join(dir, "data"),
		"--log-level", "error",
		"--pprof", listener.Addr().String(),
	})

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "pprof listen") {
			t.Fatalf("cmdServe = %v, want a pprof listen error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cmdServe did not return after a pprof listen failure")
	}
}

// TestServeRunsWithLoopbackPprof starts the profiler and shuts it down with
// the server, proving the listener is released.
func TestServeRunsWithLoopbackPprof(t *testing.T) {
	capture(t)
	dir := t.TempDir()
	listen := freeAddr(t)
	pprofAddr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := startServe(t, ctx, []string{
		"--listen", listen,
		"--data-dir", filepath.Join(dir, "data"),
		"--log-level", "error",
		"--pprof", pprofAddr,
	})

	waitHealthy(t, "http://"+listen+"/api/v1/healthz")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cmdServe = %v, want nil", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("cmdServe did not stop")
	}

	// The profiling port must be free again after shutdown.
	listener, err := net.Listen("tcp", pprofAddr)
	if err != nil {
		t.Fatalf("pprof listener leaked: %v", err)
	}
	_ = listener.Close()
}
