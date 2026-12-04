// Command crestload is a single-binary HTTP load-testing tool with a web UI.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"crestload/internal/version"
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
	case "compare":
		return cmdCompare(args[1:])
	case "import":
		return cmdImport(args[1:])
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
