// Command gostress is a single-binary HTTP load-testing tool with a web UI.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"gostress/internal/version"
)

func realMain(ctx context.Context, args []string) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "serve":
		return exitOnErr(cmdServe(ctx, args[1:]))
	case "run":
		return exitOnErr(cmdRun(ctx, args[1:]))
	case "validate":
		return cmdValidate(args[1:])
	case "selftest":
		return exitOnErr(cmdSelftest(args[1:]))
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, version.String())
		return 0
	case "help", "--help", "-h":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func exitOnErr(err error) int {
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `gostress - Go HTTP load generator

Usage:
  gostress serve     [flags]   start the web UI and API
  gostress run       [flags]   run a scenario headless
  gostress validate  [flags]   validate a scenario/script file
  gostress selftest  [flags]   measure this machine's generator capacity
  gostress version

Common:
  Data is stored under --data-dir (default ./data).
  The web UI listens on 127.0.0.1:8089 by default and has no authentication.
`)
}

func logger(level string) *slog.Logger {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: l}))
}
