package engine

import (
	"context"
	"fmt"

	"crestload/internal/exec"
	"crestload/internal/scenario"
)

type cachedWSRequest struct {
	url     string
	request *exec.WebSocketRequest
}

func (x *yamlExecutor) buildWebSocket(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	ws := step.WebSocket
	if ws == nil {
		return fmt.Errorf("endpoint %q: missing websocket definition", step.Name)
	}
	rawURL, err := ws.URL.Render(x.renderCtx())
	if err != nil {
		return x.scriptError(ctx, step.Name, "url", err)
	}
	if cached := x.wsRequests[step]; cached.request != nil && cached.url == rawURL {
		req.WebSocket = cached.request
		return nil
	}
	resolvedURL, err := resolveWSURL(x.factory.wsBaseURL, rawURL)
	if err != nil {
		return x.scriptError(ctx, step.Name, "url", err)
	}
	headers := make(map[string]string, len(ws.Headers))
	if err := x.renderHeaders(headers, ws.Headers); err != nil {
		return x.scriptError(ctx, step.Name, "headers", err)
	}
	op := &exec.WebSocketRequest{
		URL: resolvedURL, Headers: headers, SendType: ws.SendType,
		OmitTypeHeader: !usesResponseHeaders(step),
		ExpectReply:    ws.ExpectReply, Reuse: ws.Reuse,
	}
	if ws.Send != nil {
		payload, err := ws.Send.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "send", err)
		}
		op.Send = true
		op.Payload = []byte(payload)
	}
	for _, assertion := range step.Assertions {
		if assertion.Kind == scenario.AssertBodyContains {
			op.ExpectContains = assertion.Value
			break
		}
	}
	staticPayload := true
	if ws.Send != nil {
		_, staticPayload = ws.Send.Static()
	}
	if staticPayload && staticHeaders(ws.Headers) {
		if x.wsRequests == nil {
			x.wsRequests = make(map[*scenario.ProtocolStep]cachedWSRequest)
		}
		x.wsRequests[step] = cachedWSRequest{url: rawURL, request: op}
	}
	req.WebSocket = op
	return nil
}

func usesResponseHeaders(step *scenario.ProtocolStep) bool {
	for _, ex := range step.Extractors {
		if ex.Kind == scenario.ExtractHeader {
			return true
		}
	}
	for _, a := range step.Assertions {
		if a.Kind == scenario.AssertHeaderEquals {
			return true
		}
	}
	return false
}
