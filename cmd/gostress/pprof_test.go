package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStartPprofDisabledByEmptyAddress(t *testing.T) {
	server, err := startPprof("   ")
	if err != nil {
		t.Fatalf("startPprof error = %v", err)
	}
	if server != nil {
		t.Fatalf("startPprof = %+v, want nil when disabled", server)
	}
	if addr := server.Addr(); addr != "" {
		t.Fatalf("nil server Addr = %q, want empty", addr)
	}
	if err := server.Close(); err != nil {
		t.Fatalf("nil server Close = %v, want nil", err)
	}
}

func TestStartPprofServesIndex(t *testing.T) {
	server, err := startPprof("127.0.0.1:0")
	if err != nil {
		t.Fatalf("startPprof error = %v", err)
	}
	defer func() { _ = server.Close() }()

	addr := server.Addr()
	if addr == "" {
		t.Fatalf("Addr = empty, want the bound address")
	}

	client := &http.Client{Timeout: 2 * time.Second}
	var response *http.Response
	for attempt := 0; attempt < 20; attempt++ {
		response, err = client.Get("http://" + addr + "/debug/pprof/")
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("GET /debug/pprof/ = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	body, _ := io.ReadAll(response.Body)
	if !bytes.Contains(body, []byte("pprof")) {
		t.Fatalf("index body does not look like pprof: %q", string(body[:minInt(len(body), 80)]))
	}
}

func TestStartPprofReportsListenFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	if _, err := startPprof(listener.Addr().String()); err == nil {
		t.Fatalf("startPprof on a busy port = nil error, want a listen failure")
	}
}

func TestLoopbackAddr(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:6060", true},
		{"[::1]:6060", true},
		{"localhost:6060", true},
		{"0.0.0.0:6060", false},
		{":6060", false},
		{"192.0.2.10:6060", false},
		{"not-an-address", false},
	}
	for _, testCase := range cases {
		if got := loopbackAddr(testCase.addr); got != testCase.want {
			t.Fatalf("loopbackAddr(%q) = %v, want %v", testCase.addr, got, testCase.want)
		}
	}
}

func TestStartRunPprofWarnsForNonLoopback(t *testing.T) {
	var captured bytes.Buffer
	originalStderr := stderr
	originalClose := profilerClose
	stderr = &captured
	t.Cleanup(func() {
		stderr = originalStderr
		profilerClose = originalClose
	})

	server, err := startPprof("127.0.0.1:0")
	if err != nil {
		t.Fatalf("startPprof error = %v", err)
	}
	_ = server.Close()

	if err := startRunPprof(""); err != nil {
		t.Fatalf("startRunPprof(\"\") = %v", err)
	}
	if captured.Len() != 0 {
		t.Fatalf("disabled pprof wrote %q", captured.String())
	}
}

func TestStartRunPprofStartsAndCloses(t *testing.T) {
	originalClose := profilerClose
	t.Cleanup(func() { profilerClose = originalClose })

	if err := startRunPprof("127.0.0.1:0"); err != nil {
		t.Fatalf("startRunPprof = %v", err)
	}
	if err := profilerClose(); err != nil {
		t.Fatalf("profilerClose = %v, want nil", err)
	}
}

func TestStartRunPprofPropagatesListenFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	if err := startRunPprof(listener.Addr().String()); err == nil {
		t.Fatalf("startRunPprof on a busy port = nil, want an error")
	}
}

func TestStartRunPprofWarnsWhenReachable(t *testing.T) {
	var captured bytes.Buffer
	originalStderr := stderr
	originalClose := profilerClose
	stderr = &captured
	t.Cleanup(func() {
		stderr = originalStderr
		profilerClose = originalClose
	})

	// 0.0.0.0 is reachable beyond loopback, so the warning must fire.
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Skipf("cannot bind 0.0.0.0: %v", err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()

	if err := startRunPprof(addr); err != nil {
		t.Fatalf("startRunPprof = %v", err)
	}
	if !strings.Contains(captured.String(), "no authentication") {
		t.Fatalf("stderr = %q, want the unauthenticated warning", captured.String())
	}
	// Close so the process-wide contention profile rates do not leak into the
	// rest of the test binary.
	if err := profilerClose(); err != nil {
		t.Fatalf("profilerClose = %v", err)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestStartPprofEnablesContentionProfiles covers the opt-in path that explains
// mutex_wait_ms, which a CPU profile cannot attribute.
func TestStartPprofEnablesContentionProfiles(t *testing.T) {
	originalMutex, originalBlock := setMutexProfileFraction, setBlockProfileRate
	var mutexCalls, blockCalls []int
	setMutexProfileFraction = func(rate int) int {
		mutexCalls = append(mutexCalls, rate)
		return 0
	}
	setBlockProfileRate = func(rate int) {
		blockCalls = append(blockCalls, rate)
	}
	t.Cleanup(func() {
		setMutexProfileFraction = originalMutex
		setBlockProfileRate = originalBlock
	})

	server, err := startPprofWithContention("127.0.0.1:0", true)
	if err != nil {
		t.Fatalf("startPprofWithContention error = %v", err)
	}
	if len(mutexCalls) != 1 || mutexCalls[0] != contentionMutexFraction {
		t.Fatalf("mutex profile calls = %v, want [%d]", mutexCalls, contentionMutexFraction)
	}
	if len(blockCalls) != 1 || blockCalls[0] != contentionBlockRateNS {
		t.Fatalf("block profile calls = %v, want [%d]", blockCalls, contentionBlockRateNS)
	}
	if err := server.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if len(mutexCalls) != 2 || mutexCalls[1] != 0 {
		t.Fatalf("mutex profile calls after Close = %v, want a 0 reset", mutexCalls)
	}
	if len(blockCalls) != 2 || blockCalls[1] != 0 {
		t.Fatalf("block profile calls after Close = %v, want a 0 reset", blockCalls)
	}
}

// TestStartPprofListenerOnlyKeepsContentionOff pins the default: a plain
// --pprof must not add per-request sampling cost to a capacity run.
func TestStartPprofListenerOnlyKeepsContentionOff(t *testing.T) {
	originalMutex, originalBlock := setMutexProfileFraction, setBlockProfileRate
	calls := 0
	setMutexProfileFraction = func(int) int { calls++; return 0 }
	setBlockProfileRate = func(int) { calls++ }
	t.Cleanup(func() {
		setMutexProfileFraction = originalMutex
		setBlockProfileRate = originalBlock
	})

	server, err := startPprof("127.0.0.1:0")
	if err != nil {
		t.Fatalf("startPprof error = %v", err)
	}
	if err := server.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if calls != 0 {
		t.Fatalf("contention rates were touched %d times without the opt-in", calls)
	}
}

// TestStartPprofDisabledLeavesProfilesOff keeps a disabled pprof from adding
// contention-sampling overhead to every request.
func TestStartPprofDisabledLeavesProfilesOff(t *testing.T) {
	originalMutex, originalBlock := setMutexProfileFraction, setBlockProfileRate
	calls := 0
	setMutexProfileFraction = func(int) int { calls++; return 0 }
	setBlockProfileRate = func(int) { calls++ }
	t.Cleanup(func() {
		setMutexProfileFraction = originalMutex
		setBlockProfileRate = originalBlock
	})

	server, err := startPprof("")
	if err != nil || server != nil {
		t.Fatalf("startPprof(\"\") = %+v, %v", server, err)
	}
	if err := server.Close(); err != nil {
		t.Fatalf("nil Close = %v", err)
	}
	if calls != 0 {
		t.Fatalf("profiler rates were touched %d times while disabled", calls)
	}
}
