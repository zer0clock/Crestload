package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"crestload/internal/api"
	"crestload/internal/hostmon"
	"crestload/internal/model"
	"crestload/internal/version"
)

func cmdServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:8089", "HTTP listen address")
	dataDir := fs.String("data-dir", "./data", "data directory")
	allowRemote := fs.Bool("allow-remote", false, "allow binding to a non-loopback interface (no auth)")
	level := fs.String("log-level", "info", "debug|info|warn|error")
	pprofAddr := fs.String("pprof", "", "pprof listen address (loopback only, e.g. 127.0.0.1:6060)")
	pprofContention := fs.Bool("pprof-contention", false, "also sample mutex/block contention (costs per-request CPU; requires --pprof)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := checkListen(*listen, *allowRemote); err != nil {
		return err
	}
	log := logger(*level)
	profiler, err := startPprofWithContention(*pprofAddr, *pprofContention)
	if err != nil {
		return err
	}
	defer func() { _ = profiler.Close() }()
	logPprofStatus(log, profiler, *pprofAddr)
	st, err := storeNew(*dataDir)
	if err != nil {
		return err
	}
	if ids, err := recoverInterrupted(st, time.Now().UTC()); err == nil && len(ids) > 0 {
		log.Warn("marked interrupted runs", "runs", ids)
	}
	host := hostNew(hostmon.Options{DataDir: *dataDir, Logger: log})
	host.Start(context.Background())
	defer host.Close()
	mgr, err := managerNew(st, log, host)
	if err != nil {
		return err
	}
	srv, err := apiNew(api.Options{
		Manager: mgr, Store: st, Validate: validateScript,
		Compile: compile, System: func() api.SystemInfo {
			info := systemInfo(host)
			info.Preflight = preflight(model.DefaultRunConfig(), *dataDir)
			return info
		},
		Environment: func() model.Environment { return hostEnvironment(host) },
		Host:        host,
		Logger:      log, MaxScriptBytes: 2 << 20,
	})
	if err != nil {
		return err
	}
	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpServer.ListenAndServe() }()
	schemeHost := *listen
	if strings.HasPrefix(schemeHost, ":") {
		schemeHost = "127.0.0.1" + schemeHost
	}
	fmt.Fprintf(stdout, "crestload %s\nweb UI: http://%s\n", version.Version, schemeHost)

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := managerShutdown(mgr, shutdownCtx); err != nil {
		log.Warn("manager shutdown", "error", err)
	}
	if err := serverShutdown(httpServer, shutdownCtx); err != nil && err != context.DeadlineExceeded {
		return err
	}
	return nil
}

func checkListen(addr string, allowRemote bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address: %w", err)
	}
	if allowRemote {
		return nil
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		return fmt.Errorf("refusing to bind %q without --allow-remote", addr)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing to bind non-loopback address %q without --allow-remote", addr)
}
