package main

import (
	"errors"
	"fmt"

	"crestload/internal/model"
)

// Process exit codes. Threshold codes mirror the k6 convention so CI configs
// can be reused: 99 means a gate assertion failed, 108 means a gate assertion
// stopped the run early.
const (
	exitCodeOK              = 0
	exitCodeFailure         = 1
	exitCodeUsage           = 2
	exitCodeThresholdFailed = 99
	exitCodeThresholdAbort  = 108
)

// exitError carries an explicit process exit code through the normal error path.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit code %d", e.code)
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

func withExitCode(code int, err error) error { return &exitError{code: code, err: err} }

// exitCodeOf maps a returned error to a process exit code.
func exitCodeOf(err error) int {
	if err == nil {
		return exitCodeOK
	}
	var target *exitError
	if errors.As(err, &target) {
		return target.code
	}
	return exitCodeFailure
}

func exitOnErr(err error) int {
	if err == nil {
		return exitCodeOK
	}
	fmt.Fprintln(stderr, "error:", err)
	return exitCodeOf(err)
}

// thresholdExit converts evaluated gate results into a process error.
func thresholdExit(r model.Report) error {
	if r.ThresholdAborted {
		return withExitCode(exitCodeThresholdAbort, errors.New("run was aborted by a failing threshold"))
	}
	for _, result := range r.Thresholds {
		if result.Passed {
			continue
		}
		return withExitCode(exitCodeThresholdFailed, fmt.Errorf("threshold failed: %s: %s", result.Metric(), result.Reason))
	}
	return nil
}
