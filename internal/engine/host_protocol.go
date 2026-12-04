package engine

import (
	"context"
	"errors"
	"fmt"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// protocolVU is the per-VU protocol driver surface used by vuHost. The engine
// tests inject a fake; production uses *proto.VU.
type protocolVU interface {
	Do(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse
	Close()
}

// DoProtocol executes one non-HTTP operation. It mirrors Host.Do: one request
// metric, one error record on failure, optional check, and neutral handling of
// parent-context cancellation.
func (h *vuHost) DoProtocol(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	if req == nil {
		err := errors.New("nil protocol request")
		h.recordRequest("protocol", model.OutcomeGeneratorError, 0, 0, 0, "protocol")
		h.recordError("protocol", model.OutcomeGeneratorError, err.Error(), "")
		return &exec.HTTPResponse{Err: err, ErrorClass: "protocol", Outcome: model.OutcomeGeneratorError}
	}
	name := req.Name
	if name == "" {
		name = string(req.Kind)
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = h.eng.cfg.RunConfig.Timeout()
	}
	opCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var res *exec.HTTPResponse
	if h.protocol == nil {
		err := errors.New("protocol runtime unavailable")
		res = &exec.HTTPResponse{Err: err, ErrorClass: "protocol", Outcome: model.OutcomeGeneratorError}
	} else {
		res = h.protocol.Do(opCtx, req)
	}
	if res == nil {
		res = &exec.HTTPResponse{Err: errors.New("empty protocol response"), ErrorClass: "protocol", Outcome: model.OutcomeGeneratorError}
	}
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
	}
	if res.Outcome == "" {
		res.Outcome = model.OutcomeSuccess
	}
	if res.Err != nil && res.ErrorClass == "" {
		class, outcome := exec.ClassifyNetworkError(res.Err)
		res.ErrorClass = class
		res.Outcome = outcome
	}
	if res.Outcome != model.OutcomeSuccess && res.ErrorClass == "" {
		res.ErrorClass = "protocol"
	}
	if res.Outcome == model.OutcomeSuccess && req.Check != nil {
		if err := req.Check(res); err != nil {
			res.Outcome = model.OutcomeTargetError
			res.ErrorClass = checkErrorClass(err)
			res.Err = err
		}
	}
	h.recordRequest(name, res.Outcome, res.Elapsed, res.BytesIn, res.BytesOut, res.ErrorClass)
	if res.Outcome != model.OutcomeSuccess {
		msg := fmt.Sprintf("%s: %v", name, res.Err)
		if res.Err == nil {
			msg = name + ": protocol error"
		}
		h.recordError(res.ErrorClass, res.Outcome, msg, exec.TruncateString(string(res.Body), 512))
	}
	return res
}
