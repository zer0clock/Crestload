package main

import "os"

// main is the composition root: all behavior lives in testable functions.
func main() {
	osExit(realMain(os.Args[1:], stdout, stderr))
}
