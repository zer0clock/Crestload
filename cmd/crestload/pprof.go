package main

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"runtime"
	"strings"
	"time"
)

// Runtime profiler rates are injectable so tests can assert that the opt-in
// contention path turns on mutex/block sampling (the data that explains
// mutex_wait_ms) and that Close restores the process-wide rates.
var (
	setMutexProfileFraction = runtime.SetMutexProfileFraction
	setBlockProfileRate     = runtime.SetBlockProfileRate
)

// pprofServer is the optional profiling listener. It is off by default: pprof
// is unauthenticated, so it must be opt-in and bound to a loopback address.
type pprofServer struct {
	server     *http.Server
	listener   net.Listener
	contention bool
}

// Contention profile settings. Sampling every event (rate 1) costs several
// microseconds per request and would change the very CPU numbers it measures;
// 1-in-5 mutex sampling and 1ms block sampling is enough to rank hot locks.
const (
	contentionMutexFraction = 5
	contentionBlockRateNS   = 1_000_000
)

// startPprof listens on addr when it is non-empty and returns nil otherwise.
// It does not sample mutex/block contention: that is opt-in via
// startPprofWithContention because it perturbs generator CPU measurements.
func startPprof(addr string) (*pprofServer, error) {
	return startPprofWithContention(addr, false)
}

// startPprofWithContention additionally enables mutex/block sampling, which is
// how mutex_wait_ms can be attributed to a specific lock.
func startPprofWithContention(addr string, contention bool) (*pprofServer, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("pprof listen %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = server.Serve(listener) }()
	if contention {
		// A CPU profile alone cannot explain mutex_wait_ms; these two profiles
		// can, but they add per-request sampling cost.
		_ = setMutexProfileFraction(contentionMutexFraction)
		setBlockProfileRate(contentionBlockRateNS)
	}
	return &pprofServer{server: server, listener: listener, contention: contention}, nil
}

// Addr returns the bound address (useful when the caller passed port 0).
func (p *pprofServer) Addr() string {
	if p == nil || p.listener == nil {
		return ""
	}
	return p.listener.Addr().String()
}

// Close stops the profiling listener.
func (p *pprofServer) Close() error {
	if p == nil {
		return nil
	}
	err := p.server.Close()
	if p.contention {
		_ = setMutexProfileFraction(0)
		setBlockProfileRate(0)
	}
	return err
}

// startRunPprof starts the profiling listener for one command invocation and
// warns when it is reachable beyond loopback.
func startRunPprof(addr string) error {
	return startRunPprofWithContention(addr, false)
}

// startRunPprofWithContention is startRunPprof plus contention sampling.
func startRunPprofWithContention(addr string, contention bool) error {
	server, err := startPprofWithContention(addr, contention)
	if err != nil {
		return err
	}
	if server == nil {
		return nil
	}
	if !loopbackAddr(addr) {
		fmt.Fprintf(stderr, "warning: pprof bound to %s is reachable from the network and has no authentication\n", addr)
	}
	profilerClose = server.Close
	return nil
}

// profilerClose stops the profiling listener started by startRunPprof. Tests
// replace it to observe the shutdown.
var profilerClose = func() error { return nil }

// logPprofStatus reports how the profiling listener is exposed. pprof has no
// authentication, so a non-loopback bind is a warning, not a feature.
func logPprofStatus(log *slog.Logger, server *pprofServer, addr string) {
	if server == nil {
		return
	}
	if !loopbackAddr(addr) {
		log.Warn("pprof is reachable from the network and has no authentication", "addr", addr)
		return
	}
	log.Info("pprof enabled", "addr", server.Addr())
}

// loopbackAddr reports whether addr binds only to loopback. pprof must not be
// exposed on a routable interface because it has no authentication.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
