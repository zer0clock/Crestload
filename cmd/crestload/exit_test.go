package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestExitCodeOf(t *testing.T) {
	if got := exitCodeOf(nil); got != exitCodeOK {
		t.Fatalf("nil = %d", got)
	}
	if got := exitCodeOf(errors.New("boom")); got != exitCodeFailure {
		t.Fatalf("plain = %d", got)
	}
	if got := exitCodeOf(&exitError{code: exitCodeThresholdFailed}); got != exitCodeThresholdFailed {
		t.Fatalf("typed = %d", got)
	}
	wrapped := fmt.Errorf("wrapped: %w", &exitError{code: exitCodeThresholdAbort})
	if got := exitCodeOf(wrapped); got != exitCodeThresholdAbort {
		t.Fatalf("wrapped = %d", got)
	}
}

func TestExitErrorFormatting(t *testing.T) {
	bare := &exitError{code: exitCodeThresholdFailed}
	if bare.Error() != "exit code 99" {
		t.Fatalf("bare error = %q", bare.Error())
	}
	if bare.Unwrap() != nil {
		t.Fatal("bare unwrap non-nil")
	}
	inner := errors.New("gate failed")
	withInner := &exitError{code: exitCodeThresholdAbort, err: inner}
	if withInner.Error() != "gate failed" || !errors.Is(withInner, inner) {
		t.Fatalf("withInner = %q", withInner.Error())
	}
}

func TestExitOnErrCodes(t *testing.T) {
	_, errOut := capture(t)
	if got := exitOnErr(nil); got != exitCodeOK {
		t.Fatalf("nil = %d", got)
	}
	if got := exitOnErr(errors.New("boom")); got != exitCodeFailure {
		t.Fatalf("plain = %d", got)
	}
	if !strings.Contains(errOut.String(), "error: boom") {
		t.Fatalf("stderr = %q", errOut.String())
	}
	if got := exitOnErr(withExitCode(exitCodeThresholdFailed, nil)); got != exitCodeThresholdFailed {
		t.Fatalf("typed = %d", got)
	}
}

func TestThresholdExit(t *testing.T) {
	passed := model.Report{Snapshot: model.Snapshot{Thresholds: []model.ThresholdResult{{Passed: true}}}}
	if err := thresholdExit(passed); err != nil {
		t.Fatalf("passed report = %v", err)
	}
	aborted := model.Report{Snapshot: model.Snapshot{ThresholdAborted: true}}
	if code := exitCodeOf(thresholdExit(aborted)); code != exitCodeThresholdAbort {
		t.Fatalf("aborted code = %d", code)
	}
	failed := model.Report{Snapshot: model.Snapshot{Thresholds: []model.ThresholdResult{
		{Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 10}, Passed: false, Reason: "low"},
	}}}
	err := thresholdExit(failed)
	if code := exitCodeOf(err); code != exitCodeThresholdFailed {
		t.Fatalf("failed code = %d", code)
	}
	if !strings.Contains(err.Error(), "qps") || !strings.Contains(err.Error(), "low") {
		t.Fatalf("failed error = %v", err)
	}
}
