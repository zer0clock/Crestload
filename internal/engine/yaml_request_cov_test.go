package engine

import (
	"context"
	"errors"
	"math/rand"
	"net/http"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestYAMLExecStepDispatch(t *testing.T) {
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{Name: "f", Weight: 1}}}
	host := newStubHost()
	ex := newCovExecutor(t, scn, host)
	ctx := context.Background()

	outcome, err := ex.execStep(ctx, &scenario.RequestStep{Name: "r", Method: http.MethodGet, URL: mustTpl(t, "/x")})
	if outcome != model.OutcomeSuccess || err != nil {
		t.Fatalf("request step = %s/%v", outcome, err)
	}
	outcome, err = ex.execStep(ctx, &scenario.SleepStep{})
	if outcome != model.OutcomeSuccess || err != nil {
		t.Fatalf("sleep step = %s/%v", outcome, err)
	}
	outcome, err = ex.execStep(ctx, &scenario.SetStep{Name: "k", Value: mustTpl(t, "v")})
	if outcome != model.OutcomeSuccess || err != nil || host.vars["k"] != "v" {
		t.Fatalf("set step = %s/%v vars=%+v", outcome, err, host.vars)
	}
	outcome, err = ex.execStep(ctx, nil)
	if outcome != model.OutcomeTargetError || err == nil || !strings.Contains(err.Error(), "unknown scenario step") {
		t.Fatalf("nil step = %s/%v", outcome, err)
	}
}

func TestYAMLExecSetStepRenderError(t *testing.T) {
	ex := newCovExecutor(t, &scenario.Scenario{}, newStubHost())
	host := ex.host.(*stubHost)
	outcome, err := ex.execStep(context.Background(), &scenario.SetStep{Name: "bad", Value: mustTpl(t, "{{missing}}")})
	if outcome != model.OutcomeTargetError || err == nil {
		t.Fatalf("set step = %s/%v", outcome, err)
	}
	if _, _, _, scriptErrs := host.snapshot(); len(scriptErrs) != 1 {
		t.Fatalf("script errors = %+v", scriptErrs)
	}
}

func TestYAMLExecRequestRenderErrors(t *testing.T) {
	ctx := context.Background()
	plain := &scenario.Scenario{}
	ex := newCovExecutor(t, plain, newStubHost())
	host := ex.host.(*stubHost)
	if outcome, err := ex.execRequest(ctx, &scenario.RequestStep{
		Name: "u", Method: http.MethodGet, URL: mustTpl(t, "{{missing}}"),
	}); outcome != model.OutcomeTargetError || err == nil {
		t.Fatalf("url render = %s/%v", outcome, err)
	}
	if outcome, err := ex.execRequest(ctx, &scenario.RequestStep{
		Name: "h", Method: http.MethodGet, URL: mustTpl(t, "/x"),
		Headers: map[string]*scenario.Template{"X-Step": mustTpl(t, "{{missing}}")},
	}); outcome != model.OutcomeTargetError || err == nil {
		t.Fatalf("header render = %s/%v", outcome, err)
	}
	if outcome, err := ex.execRequest(ctx, &scenario.RequestStep{
		Name: "b", Method: http.MethodGet, URL: mustTpl(t, "/x"), Body: mustTpl(t, "{{missing}}"),
	}); outcome != model.OutcomeTargetError || err == nil {
		t.Fatalf("body render = %s/%v", outcome, err)
	}
	if _, _, _, scriptErrs := host.snapshot(); len(scriptErrs) != 3 {
		t.Fatalf("script errors = %d, want 3", len(scriptErrs))
	}

	badDefault := &scenario.Scenario{Headers: map[string]*scenario.Template{"X-Default": mustTpl(t, "{{missing}}")}}
	exDefault := newCovExecutor(t, badDefault, newStubHost())
	if outcome, err := exDefault.execRequest(ctx, &scenario.RequestStep{
		Name: "d", Method: http.MethodGet, URL: mustTpl(t, "/x"),
	}); outcome != model.OutcomeTargetError || err == nil {
		t.Fatalf("default header render = %s/%v", outcome, err)
	}
}

func TestYAMLExecRequestSuccess(t *testing.T) {
	cfg := loadCfg(t)
	cfg.HTTP.Headers = map[string]string{"X-Cfg": "cfg"}
	scn := &scenario.Scenario{
		Headers: map[string]*scenario.Template{"X-Default": mustTpl(t, "{{vu.id}}")},
		Flows:   []*scenario.Flow{{Name: "f", Weight: 1}},
	}
	host := newStubHost()
	host.vuID = 4
	host.iter = 2
	f := NewYAMLFactory(scn, cfg, func(string) string { return "env" }, "run-x", "http://base.test")
	raw, err := f.NewVU(1, host)
	if err != nil {
		t.Fatalf("NewVU: %v", err)
	}
	ex := raw.(*yamlExecutor)
	step := &scenario.RequestStep{
		Name:           "named",
		Method:         http.MethodPost,
		URL:            mustTpl(t, "/orders"),
		Headers:        map[string]*scenario.Template{"X-Step": mustTpl(t, "{{vu.iteration}}")},
		Body:           mustTpl(t, "body-{{vu.id}}"),
		Timeout:        3 * time.Second,
		ExpectedStatus: []int{200},
		Extractors:     []scenario.Extractor{{Name: "tok", Kind: scenario.ExtractJSON, Expr: "tok", Required: true}},
	}
	outcome, err := ex.execRequest(context.Background(), step)
	if outcome != model.OutcomeSuccess || err != nil {
		t.Fatalf("execRequest = %s/%v", outcome, err)
	}
	reqs := host.reqs
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	req := reqs[0]
	if req.URL != "http://stub.test/orders" || req.Method != http.MethodPost {
		t.Fatalf("request = %+v", req)
	}
	if req.Headers["X-Cfg"] != "cfg" || req.Headers["X-Default"] != "4" || req.Headers["X-Step"] != "2" {
		t.Fatalf("headers = %+v", req.Headers)
	}
	if string(req.Body) != "body-4" || req.Timeout != 3*time.Second || !req.CaptureBody || req.Check == nil {
		t.Fatalf("request fields = %+v", req)
	}
	if len(req.ExpectedStatus) != 1 || req.ExpectedStatus[0] != 200 {
		t.Fatalf("expected status = %v", req.ExpectedStatus)
	}
	if err := req.Check(&exec.HTTPResponse{Status: 200, Body: []byte("{\"tok\":\"v\"}")}); err != nil {
		t.Fatalf("check: %v", err)
	}
	if host.vars["tok"] != "v" {
		t.Fatalf("extracted vars = %+v", host.vars)
	}

	noCapture := &scenario.RequestStep{Name: "plain", Method: http.MethodGet, URL: mustTpl(t, "https://absolute.test/x")}
	if outcome, err := ex.execRequest(context.Background(), noCapture); outcome != model.OutcomeSuccess || err != nil {
		t.Fatalf("plain request = %s/%v", outcome, err)
	}
	if last := host.reqs[len(host.reqs)-1]; last.CaptureBody || last.Check != nil || last.URL != "https://absolute.test/x" {
		t.Fatalf("plain request = %+v", last)
	}
}

func TestYAMLExecRequestOutcomes(t *testing.T) {
	scn := &scenario.Scenario{}
	host := newStubHost()
	ex := newCovExecutor(t, scn, host)
	step := &scenario.RequestStep{Name: "r", Method: http.MethodGet, URL: mustTpl(t, "/missing")}

	host.doFn = func(*exec.HTTPRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Status: 0, Outcome: model.OutcomeTargetError}
	}
	outcome, err := ex.execRequest(context.Background(), step)
	if outcome != model.OutcomeTargetError || err == nil || !strings.Contains(err.Error(), "GET /missing failed") {
		t.Fatalf("status-only failure = %s/%v", outcome, err)
	}

	host.doFn = func(*exec.HTTPRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Err: errors.New("boom"), Outcome: model.OutcomeTargetError}
	}
	outcome, err = ex.execRequest(context.Background(), step)
	if outcome != model.OutcomeTargetError || err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error failure = %s/%v", outcome, err)
	}

	host.doFn = nil
	if outcome, err := ex.execRequest(context.Background(), step); outcome != model.OutcomeSuccess || err != nil {
		t.Fatalf("success = %s/%v", outcome, err)
	}
}

func TestYAMLExecTransaction(t *testing.T) {
	child := &scenario.RequestStep{Name: "inner", Method: http.MethodGet, URL: mustTpl(t, "/inner")}
	tx := &scenario.TransactionStep{Name: "checkout", Steps: []scenario.Step{child}}
	ctx := context.Background()

	badHost := newStubHost()
	badHost.beginErr = errors.New("tx busy")
	badEx := newCovExecutor(t, &scenario.Scenario{}, badHost)
	outcome, err := badEx.execStep(ctx, tx)
	if outcome != model.OutcomeTargetError || err == nil || !strings.Contains(err.Error(), "tx busy") {
		t.Fatalf("begin error = %s/%v", outcome, err)
	}
	if _, ended, _, scriptErrs := badHost.snapshot(); len(ended) != 0 || len(scriptErrs) != 1 {
		t.Fatalf("ended=%+v scriptErrs=%+v", ended, scriptErrs)
	}

	goodHost := newStubHost()
	goodEx := newCovExecutor(t, &scenario.Scenario{}, goodHost)
	outcome, err = goodEx.execStep(ctx, tx)
	if outcome != model.OutcomeSuccess || err != nil {
		t.Fatalf("transaction = %s/%v", outcome, err)
	}
	reqs, ended, _, _ := goodHost.snapshot()
	if len(reqs) != 1 || len(ended) != 1 || ended[0] != model.OutcomeSuccess {
		t.Fatalf("requests=%d ended=%+v", len(reqs), ended)
	}
}

func TestYAMLRunStepsContinueModes(t *testing.T) {
	ctx := context.Background()
	failing := func() *scenario.RequestStep {
		return &scenario.RequestStep{Name: "fail", Method: http.MethodGet, URL: mustTpl(t, "/fail")}
	}
	succeeding := func() *scenario.RequestStep {
		return &scenario.RequestStep{Name: "ok", Method: http.MethodGet, URL: mustTpl(t, "/ok")}
	}
	failDo := func(req *exec.HTTPRequest) *exec.HTTPResponse {
		if strings.Contains(req.URL, "/fail") {
			return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, Err: errors.New("nope")}
		}
		return &exec.HTTPResponse{Status: http.StatusOK, Outcome: model.OutcomeSuccess}
	}

	host := newStubHost()
	host.doFn = failDo
	ex := newCovExecutor(t, &scenario.Scenario{}, host)
	continueStep := failing()
	continueStep.ContinueOnError = true
	outcome, err := ex.runSteps(ctx, []scenario.Step{continueStep, succeeding()}, false)
	if err != nil || outcome != model.OutcomeTargetError {
		t.Fatalf("continue step = %s/%v", outcome, err)
	}
	if reqs, _, _, _ := host.snapshot(); len(reqs) != 2 {
		t.Fatalf("continue mode executed %d steps, want 2", len(reqs))
	}

	host2 := newStubHost()
	host2.doFn = failDo
	ex2 := newCovExecutor(t, &scenario.Scenario{}, host2)
	if outcome, err := ex2.runSteps(ctx, []scenario.Step{failing(), succeeding()}, false); err == nil || outcome != model.OutcomeTargetError {
		t.Fatalf("stop mode = %s/%v", outcome, err)
	}
	if reqs, _, _, _ := host2.snapshot(); len(reqs) != 1 {
		t.Fatalf("stop mode executed %d steps, want 1", len(reqs))
	}

	host3 := newStubHost()
	host3.doFn = failDo
	ex3 := newCovExecutor(t, &scenario.Scenario{}, host3)
	if outcome, err := ex3.runSteps(ctx, []scenario.Step{failing(), succeeding()}, true); err != nil || outcome != model.OutcomeTargetError {
		t.Fatalf("flow continue = %s/%v", outcome, err)
	}
	if reqs, _, _, _ := host3.snapshot(); len(reqs) != 2 {
		t.Fatalf("flow continue executed %d steps, want 2", len(reqs))
	}
}

func TestYAMLExecRenderContext(t *testing.T) {
	host := newStubHost()
	host.vuID = 9
	host.iter = 7
	host.vars["x"] = "1"
	cfg := loadCfg(t)
	ex := newCovExecutor(t, &scenario.Scenario{}, host)
	ex.factory.runID = "run-ctx"
	rc := ex.renderCtx()
	if rc.VUID != 9 || rc.Iteration != 7 || rc.RunID != "run-ctx" || rc.Vars["x"] != "1" || rc.Env == nil {
		t.Fatalf("render context = %+v", rc)
	}
	ex.Stop(context.Background())
	_ = cfg
}

func TestYAMLRunStepsErrorWithCanceledContext(t *testing.T) {
	host := newStubHost()
	ex := newCovExecutor(t, &scenario.Scenario{}, host)
	ctx, cancel := context.WithCancel(context.Background())
	host.doFn = func(*exec.HTTPRequest) *exec.HTTPResponse {
		cancel()
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, Err: errors.New("boom")}
	}
	step := &scenario.RequestStep{Name: "r", Method: http.MethodGet, URL: mustTpl(t, "/x")}
	outcome, err := ex.runSteps(ctx, []scenario.Step{step}, false)
	if err == nil || outcome != model.OutcomeTargetError {
		t.Fatalf("runSteps = %s/%v", outcome, err)
	}
	if ctx.Err() == nil {
		t.Fatal("test did not cancel the context")
	}
}

func TestYAMLExecSleepStepCanceled(t *testing.T) {
	ex := &yamlExecutor{rnd: rand.New(rand.NewSource(3))}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	outcome, err := ex.execStep(ctx, &scenario.SleepStep{Min: time.Minute, Max: time.Minute})
	if outcome != model.OutcomeSuccess || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sleep step = %s/%v", outcome, err)
	}
}
