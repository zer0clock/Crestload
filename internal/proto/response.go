package proto

import (
	"context"
	"errors"
	"strings"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func failed(class string, err error) *exec.HTTPResponse {
	res := &exec.HTTPResponse{Err: err, ErrorClass: class, Outcome: model.OutcomeTargetError}
	if err == nil {
		res.Err = errors.New(class)
	}
	return res
}

func generatorFailed(class string, err error) *exec.HTTPResponse {
	res := failed(class, err)
	res.Outcome = model.OutcomeGeneratorError
	return res
}

// classifyExecError maps a driver error to a class and outcome. Native network
// classifications are preserved (timeout/dns/reset/...) under the protocol
// prefix, everything else becomes a protocol-level target error.
func classifyExecError(ctx context.Context, err error, prefix string) (string, model.Outcome) {
	if err == nil {
		return "", model.OutcomeSuccess
	}
	if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return "", model.OutcomeSuccess
	}
	if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return prefix + "_timeout", model.OutcomeTargetError
	}
	class, outcome := exec.ClassifyNetworkError(err)
	if class == "network" {
		return prefix, outcome
	}
	return prefix + "_" + class, outcome
}

func canceled(ctx context.Context) bool {
	return ctx != nil && errors.Is(ctx.Err(), context.Canceled)
}

func containsFold(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}
