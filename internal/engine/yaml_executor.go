package engine

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"gostress/internal/exec"
	"gostress/internal/model"
	"gostress/internal/scenario"
)

// NewVU creates a YAML executor for one VU.
func (f *YAMLFactory) NewVU(vuID int, host exec.Host) (Executor, error) {
	rng := rand.New(rand.NewSource(f.cfg.Seed + int64(vuID)*2654435761))
	total := 0
	cum := make([]int, len(f.scn.Flows))
	for i, flow := range f.scn.Flows {
		total += flow.Weight
		cum[i] = total
	}
	if total <= 0 {
		return nil, fmt.Errorf("scenario has no positive flow weights")
	}
	return &yamlExecutor{
		factory:     f,
		host:        host,
		rnd:         rng,
		cumulative:  cum,
		totalWeight: total,
	}, nil
}

type yamlExecutor struct {
	factory     *YAMLFactory
	host        exec.Host
	rnd         *rand.Rand
	cumulative  []int
	totalWeight int
}

func (x *yamlExecutor) Start(context.Context) error {
	vars := x.host.Vars()
	for _, def := range x.factory.scn.Variables {
		if _, exists := vars[def.Name]; exists {
			continue
		}
		v, err := def.Value.Render(x.renderCtx())
		if err != nil {
			return fmt.Errorf("variable %q: %w", def.Name, err)
		}
		vars[def.Name] = v
	}
	return nil
}

func (x *yamlExecutor) Iterate(ctx context.Context) error {
	if err := x.loadDatasetVars(ctx); err != nil {
		return err
	}
	flow := x.pickFlow()
	started := time.Now()
	txBefore := x.host.TransactionsStarted()
	outcome, err := x.runSteps(ctx, flow.Steps, flow.ContinueOnError)
	if x.host.TransactionsStarted() == txBefore && ctx.Err() == nil {
		x.host.RecordAutoTransaction(ctx, "flow:"+flow.Name, started, outcome)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := x.wait(ctx, flow.Wait); err != nil {
		return err
	}
	return err
}

// loadDatasetVars advances every data set once per iteration and exposes the
// row as {{data.<set>.<column>}} variables.
func (x *yamlExecutor) loadDatasetVars(ctx context.Context) error {
	pools := x.factory.datasets
	if len(pools) == 0 {
		return nil
	}
	vars := x.host.Vars()
	for _, pool := range pools {
		row, err := pool.Next(x.host.VUID())
		if err != nil {
			x.host.RecordScriptError(ctx, "dataset", err)
			return err
		}
		prefix := "data." + pool.Name() + "."
		for column, value := range row {
			vars[prefix+column] = value
		}
	}
	return nil
}

// Stop is a no-op: a YAML executor owns no resources; the engine closes the
// shared HTTP client.
func (x *yamlExecutor) Stop(context.Context) { _ = x }

func (x *yamlExecutor) pickFlow() *scenario.Flow {
	n := x.rnd.Intn(x.totalWeight)
	for i, w := range x.cumulative {
		if n < w {
			return x.factory.scn.Flows[i]
		}
	}
	return x.factory.scn.Flows[len(x.factory.scn.Flows)-1]
}

func (x *yamlExecutor) runSteps(ctx context.Context, steps []scenario.Step, continueOnError bool) (model.Outcome, error) {
	outcome := model.OutcomeSuccess
	for _, st := range steps {
		if ctx.Err() != nil {
			return outcome, ctx.Err()
		}
		stepOutcome, err := x.execStep(ctx, st)
		outcome = worseOutcome(outcome, stepOutcome)
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return outcome, err
		}
		if stepAllowsContinue(st) || continueOnError {
			continue
		}
		return outcome, err
	}
	return outcome, nil
}

func (x *yamlExecutor) execStep(ctx context.Context, st scenario.Step) (model.Outcome, error) {
	switch step := st.(type) {
	case *scenario.RequestStep:
		return x.execRequest(exec.WithGroup(ctx, step.Group), step)
	case *scenario.TransactionStep:
		return x.execTransaction(exec.WithGroup(ctx, step.Group), step)
	case *scenario.ProtocolStep:
		return x.execProtocol(exec.WithGroup(ctx, step.Group), step)
	case *scenario.SleepStep:
		if err := x.sleep(ctx, step.Min, step.Max); err != nil {
			return model.OutcomeSuccess, err
		}
		return model.OutcomeSuccess, nil
	case *scenario.SetStep:
		v, err := step.Value.Render(x.renderCtx())
		if err != nil {
			x.host.RecordScriptError(ctx, "scenario", fmt.Errorf("set %q: %w", step.Name, err))
			return model.OutcomeTargetError, err
		}
		x.host.Vars()[step.Name] = v
		return model.OutcomeSuccess, nil
	default:
		return model.OutcomeTargetError, fmt.Errorf("unknown scenario step %T", st)
	}
}

func (x *yamlExecutor) execRequest(ctx context.Context, step *scenario.RequestStep) (model.Outcome, error) {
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
	resp := x.host.Do(ctx, &exec.HTTPRequest{
		Method:         step.Method,
		URL:            resolveURL(baseURL, rawURL),
		Name:           step.Name,
		Headers:        headers,
		Body:           body,
		Timeout:        step.Timeout,
		CaptureBody:    capture,
		ExpectedStatus: step.ExpectedStatus,
		Check:          check,
	})
	if resp.Outcome == model.OutcomeSuccess {
		return model.OutcomeSuccess, nil
	}
	msg := fmt.Sprintf("%s %s failed", step.Method, rawURL)
	if resp.Err != nil {
		msg = fmt.Sprintf("%s: %v", step.Name, resp.Err)
	}
	return resp.Outcome, fmt.Errorf("%s", msg)
}

func (x *yamlExecutor) execTransaction(ctx context.Context, step *scenario.TransactionStep) (model.Outcome, error) {
	if err := x.host.BeginTransaction(ctx, step.Name); err != nil {
		x.host.RecordScriptError(ctx, "scenario", err)
		return model.OutcomeTargetError, err
	}
	outcome, err := x.runSteps(ctx, step.Steps, step.ContinueOnError)
	x.host.EndTransaction(ctx, outcome)
	return outcome, err
}

func (x *yamlExecutor) renderCtx() *scenario.RenderContext {
	return &scenario.RenderContext{
		Vars:      x.host.Vars(),
		VUID:      x.host.VUID(),
		Iteration: x.host.Iteration(),
		RunID:     x.factory.runID,
		Env:       x.factory.env,
	}
}

func (x *yamlExecutor) renderHeaders(dst map[string]string, src map[string]*scenario.Template) error {
	for k, t := range src {
		v, err := t.Render(x.renderCtx())
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		dst[k] = v
	}
	return nil
}

func (x *yamlExecutor) wait(ctx context.Context, w scenario.Wait) error {
	if w.Max <= 0 {
		return nil
	}
	min := w.Min
	max := w.Max
	if max < min {
		max = min
	}
	d := min
	if max > min {
		d += time.Duration(x.rnd.Int63n(int64(max - min + 1)))
	}
	return sleepCtx(ctx, d)
}

func (x *yamlExecutor) sleep(ctx context.Context, min, max time.Duration) error {
	if max < min {
		max = min
	}
	d := min
	if max > min {
		d += time.Duration(x.rnd.Int63n(int64(max - min + 1)))
	}
	return sleepCtx(ctx, d)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func stepAllowsContinue(st scenario.Step) bool {
	switch s := st.(type) {
	case *scenario.RequestStep:
		return s.ContinueOnError
	case *scenario.ProtocolStep:
		return s.ContinueOnError
	default:
		return false
	}
}

func worseOutcome(a, b model.Outcome) model.Outcome {
	if a == model.OutcomeGeneratorError || b == model.OutcomeGeneratorError {
		return model.OutcomeGeneratorError
	}
	if a == model.OutcomeTargetError || b == model.OutcomeTargetError {
		return model.OutcomeTargetError
	}
	return model.OutcomeSuccess
}

func resolveURL(base, path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if base == "" {
		return path
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}
