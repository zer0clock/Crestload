package engine

import (
	"context"
	"fmt"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type staticHTTPKey struct {
	step *scenario.RequestStep
	url  string
}

func (x *yamlExecutor) execRequest(ctx context.Context, step *scenario.RequestStep) (model.Outcome, error) {
	if req := x.staticRequests[step]; req != nil {
		return x.sendRequest(ctx, req, step.URL.Raw())
	}
	rawURL, err := step.URL.Render(x.renderCtx())
	if err != nil {
		x.host.RecordScriptError(ctx, "scenario", fmt.Errorf("request %q url: %w", step.Name, err))
		return model.OutcomeTargetError, err
	}
	headers := make(map[string]string, len(x.factory.cfg.HTTP.Headers)+len(x.factory.scn.Headers)+len(step.Headers))
	for k, v := range x.factory.cfg.HTTP.Headers {
		headers[k] = v
	}
	if err := x.renderHeaders(headers, x.factory.scn.Headers); err != nil {
		x.host.RecordScriptError(ctx, "scenario", fmt.Errorf("request %q default headers: %w", step.Name, err))
		return model.OutcomeTargetError, err
	}
	if err := x.renderHeaders(headers, step.Headers); err != nil {
		x.host.RecordScriptError(ctx, "scenario", fmt.Errorf("request %q headers: %w", step.Name, err))
		return model.OutcomeTargetError, err
	}
	var body []byte
	if step.Body != nil {
		s, err := step.Body.Render(x.renderCtx())
		if err != nil {
			x.host.RecordScriptError(ctx, "scenario", fmt.Errorf("request %q body: %w", step.Name, err))
			return model.OutcomeTargetError, err
		}
		body = []byte(s)
	}
	capture := len(step.Extractors) > 0 || len(step.Assertions) > 0
	var check func(*exec.HTTPResponse) error
	if capture {
		check = func(resp *exec.HTTPResponse) error {
			return step.Check(resp, x.host.Vars())
		}
	}
	baseURL := x.host.BaseURL()
	if baseURL == "" {
		baseURL = x.factory.baseURL
	}
	req := &exec.HTTPRequest{
		Method:         step.Method,
		URL:            resolveURL(baseURL, rawURL),
		Name:           step.Name,
		Headers:        headers,
		Body:           body,
		Timeout:        step.Timeout,
		CaptureBody:    capture,
		ExpectedStatus: step.ExpectedStatus,
		Check:          check,
	}
	if staticRequest(step, x.factory.scn.Headers) {
		if x.staticRequests == nil {
			x.staticRequests = make(map[*scenario.RequestStep]*exec.HTTPRequest)
		}
		key := staticHTTPKey{step, req.URL}
		shared, ok := x.factory.literalHTTP.Load(key)
		if !ok {
			literal := *req
			literal.Check = nil // assertions capture VU-local variables
			literal.Prepared, _ = wireRequest(context.Background(), &literal)
			shared, _ = x.factory.literalHTTP.LoadOrStore(key, &literal)
		}
		literal := shared.(*exec.HTTPRequest)
		req.Headers, req.Body, req.Prepared = literal.Headers, literal.Body, literal.Prepared
		x.staticRequests[step] = req
	}
	return x.sendRequest(ctx, req, rawURL)
}

// Each VU has a fixed base URL and owns the check closure and its variables.
// Only immutable compiled literals can be reused across iterations.
func staticRequest(step *scenario.RequestStep, defaults map[string]*scenario.Template) bool {
	if _, ok := step.URL.Static(); !ok {
		return false
	}
	if step.Body != nil {
		if _, ok := step.Body.Static(); !ok {
			return false
		}
	}
	return staticHeaders(defaults) && staticHeaders(step.Headers)
}

func staticHeaders(headers map[string]*scenario.Template) bool {
	for _, value := range headers {
		if _, ok := value.Static(); !ok {
			return false
		}
	}
	return true
}

func (x *yamlExecutor) sendRequest(ctx context.Context, req *exec.HTTPRequest, rawURL string) (model.Outcome, error) {
	resp := x.host.Do(ctx, req)
	if resp.Outcome == model.OutcomeSuccess {
		return model.OutcomeSuccess, nil
	}
	msg := fmt.Sprintf("%s %s failed", req.Method, rawURL)
	if resp.Err != nil {
		msg = fmt.Sprintf("%s: %v", req.Name, resp.Err)
	}
	return resp.Outcome, fmt.Errorf("%s", msg)
}
