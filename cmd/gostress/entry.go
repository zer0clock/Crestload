package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// main is the composition root: it only wires the signal context to realMain
// and translates the exit code. All behavior lives in testable functions.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	osExit(realMain(ctx, os.Args[1:]))
}
