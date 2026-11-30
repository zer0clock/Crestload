package main

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

// TestLogPprofStatus covers both exposure messages.
func TestLogPprofStatus(t *testing.T) {
	var buffer bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buffer, nil))

	logPprofStatus(log, nil, "127.0.0.1:0")
	if buffer.Len() != 0 {
		t.Fatalf("disabled listener logged %q", buffer.String())
	}

	server, err := startPprof("127.0.0.1:0")
	if err != nil {
		t.Fatalf("startPprof = %v", err)
	}
	defer func() { _ = server.Close() }()

	logPprofStatus(log, server, server.Addr())
	if !strings.Contains(buffer.String(), "pprof enabled") {
		t.Fatalf("loopback log = %q, want the enabled message", buffer.String())
	}

	buffer.Reset()
	logPprofStatus(log, server, "0.0.0.0:6060")
	if !strings.Contains(buffer.String(), "no authentication") {
		t.Fatalf("exposed log = %q, want the unauthenticated warning", buffer.String())
	}
}

// TestCmdRunFailsWhenPprofCannotListen covers the early return when the
// profiling port is already taken.
func TestCmdRunFailsWhenPprofCannotListen(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML("http://127.0.0.1:1"))
	capture(t)

	err = cmdRun(context.Background(), []string{
		"-f", scenario,
		"-data-dir", filepath.Join(dir, "data"),
		"-users", "1", "-spawn-rate", "100", "-duration", "1s",
		"-log-level", "error",
		"-pprof", listener.Addr().String(),
	})
	if err == nil || !strings.Contains(err.Error(), "pprof listen") {
		t.Fatalf("cmdRun = %v, want a pprof listen error", err)
	}
}
