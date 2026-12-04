package engine

import (
	"context"
	"errors"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type stubHost struct {
	mu         sync.Mutex
	vars       map[string]string
	vuID       int
	iter       int64
	base       string
	doFn       func(*exec.HTTPRequest) *exec.HTTPResponse
	beginErr   error
	started    int
	activeTx   int
	ended      []model.Outcome
	autos      []model.Outcome
	scriptErrs []error
	logs       []string
	reqs       []*exec.HTTPRequest
}

func newStubHost() *stubHost {
	return &stubHost{vars: map[string]string{}, base: "http://stub.test"}
}

func (h *stubHost) VUID() int               { return h.vuID }
func (h *stubHost) Iteration() int64        { return h.iter }
func (h *stubHost) Vars() map[string]string { return h.vars }
func (h *stubHost) BaseURL() string         { return h.base }

func (h *stubHost) Do(_ context.Context, req *exec.HTTPRequest) *exec.HTTPResponse {
	h.mu.Lock()
	h.reqs = append(h.reqs, req)
	fn := h.doFn
	h.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return &exec.HTTPResponse{Status: http.StatusOK, Header: http.Header{}, Body: []byte("{}"), Outcome: model.OutcomeSuccess}
}

func (h *stubHost) BeginTransaction(context.Context, string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.beginErr != nil {
		return h.beginErr
	}
	h.activeTx++
	h.started++
	return nil
}

func (h *stubHost) EndTransaction(_ context.Context, outcome model.Outcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.activeTx > 0 {
		h.activeTx--
	}
	h.ended = append(h.ended, outcome)
}

func (h *stubHost) RecordAutoTransaction(_ context.Context, _ string, _ time.Time, outcome model.Outcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.autos = append(h.autos, outcome)
}

func (h *stubHost) TransactionsStarted() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.started
}

func (h *stubHost) RecordScriptError(_ context.Context, _ string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scriptErrs = append(h.scriptErrs, err)
}

func (h *stubHost) Logf(_ context.Context, format string, args ...any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, format)
}

func (h *stubHost) snapshot() (reqs []*exec.HTTPRequest, ended []model.Outcome, autos []model.Outcome, scriptErrs []error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]*exec.HTTPRequest(nil), h.reqs...), append([]model.Outcome(nil), h.ended...), append([]model.Outcome(nil), h.autos...), append([]error(nil), h.scriptErrs...)
}

func mustTpl(t *testing.T, raw string) *scenario.Template {
	t.Helper()
	tpl, err := scenario.CompileTemplate(raw)
	if err != nil {
		t.Fatalf("CompileTemplate(%q): %v", raw, err)
	}
	return tpl
}

func newCovExecutor(t *testing.T, scn *scenario.Scenario, host exec.Host) *yamlExecutor {
	t.Helper()
	if len(scn.Flows) == 0 {
		scn.Flows = []*scenario.Flow{{Name: "cov", Weight: 1}}
	}
	for _, flow := range scn.Flows {
		if flow.Weight <= 0 {
			flow.Weight = 1
		}
	}
	cfg := loadCfg(t)
	f := NewYAMLFactory(scn, cfg, func(string) string { return "" }, "run-cov", "http://base.test")
	ex, err := f.NewVU(1, host)
	if err != nil {
		t.Fatalf("NewVU: %v", err)
	}
	return ex.(*yamlExecutor)
}

func TestNewYAMLFactoryDefaultsEnv(t *testing.T) {
	scn := &scenario.Scenario{
		Variables: []scenario.VarDef{{Name: "greet", Value: mustTpl(t, "{{env.CRESTLOAD_NO_SUCH_ENV}}")}},
		Flows:     []*scenario.Flow{{Name: "f", Weight: 1}},
	}
	cfg := loadCfg(t)
	f := NewYAMLFactory(scn, cfg, nil, "run", "http://base.test")
	if f.env == nil {
		t.Fatal("nil env was not defaulted")
	}
	ex, err := f.NewVU(1, newStubHost())
	if err != nil {
		t.Fatalf("NewVU: %v", err)
	}
	err = ex.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "variable \"greet\"") {
		t.Fatalf("Start error = %v, want variable render failure", err)
	}
}

func TestYAMLExecutorStartVariables(t *testing.T) {
	scn := &scenario.Scenario{
		Variables: []scenario.VarDef{
			{Name: "static", Value: mustTpl(t, "hi")},
			{Name: "pre", Value: mustTpl(t, "default")},
			{Name: "fromenv", Value: mustTpl(t, "{{env.HOME}}")},
		},
		Flows: []*scenario.Flow{{Name: "f", Weight: 1}},
	}
	host := newStubHost()
	host.vars["pre"] = "preset"
	cfg := loadCfg(t)
	f := NewYAMLFactory(scn, cfg, func(key string) string { return "env-" + key }, "run", "http://base.test")
	ex, err := f.NewVU(3, host)
	if err != nil {
		t.Fatalf("NewVU: %v", err)
	}
	if err := ex.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if host.vars["static"] != "hi" || host.vars["pre"] != "preset" || host.vars["fromenv"] != "env-HOME" {
		t.Fatalf("vars = %+v", host.vars)
	}
}

func TestYAMLFactoryNoPositiveWeights(t *testing.T) {
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{Name: "zero", Weight: 0}}}
	f := NewYAMLFactory(scn, loadCfg(t), nil, "run", "http://base.test")
	if _, err := f.NewVU(1, newStubHost()); err == nil || !strings.Contains(err.Error(), "no positive flow weights") {
		t.Fatalf("NewVU error = %v", err)
	}
}

func TestYAMLFactoryNewVUWeights(t *testing.T) {
	scn := &scenario.Scenario{Flows: []*scenario.Flow{
		{Name: "a", Weight: 2},
		{Name: "b", Weight: 3},
	}}
	cfg := loadCfg(t)
	cfg.Seed = 42
	f := NewYAMLFactory(scn, cfg, nil, "run", "http://base.test")
	host := newStubHost()
	ex, err := f.NewVU(2, host)
	if err != nil {
		t.Fatalf("NewVU: %v", err)
	}
	ye := ex.(*yamlExecutor)
	if ye.totalWeight != 5 || len(ye.cumulative) != 2 || ye.cumulative[0] != 2 || ye.cumulative[1] != 5 {
		t.Fatalf("weight bookkeeping = %+v", ye)
	}
	if ye.host != host || ye.factory != f {
		t.Fatalf("executor wiring = %+v", ye)
	}
}

func TestYAMLPickFlowFallback(t *testing.T) {
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{Name: "only"}}}
	ex := &yamlExecutor{
		factory:     &YAMLFactory{scn: scn},
		rnd:         rand.New(rand.NewSource(1)),
		cumulative:  []int{0},
		totalWeight: 1,
	}
	if got := ex.pickFlow(); got != scn.Flows[0] {
		t.Fatalf("pickFlow = %+v, want fallback last flow", got)
	}
}

func TestYAMLExecutorIterateCanceledBeforeSteps(t *testing.T) {
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{Name: "f", Steps: []scenario.Step{&scenario.SleepStep{}}}}}
	host := newStubHost()
	ex := newCovExecutor(t, scn, host)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ex.Iterate(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Iterate error = %v, want context.Canceled", err)
	}
	_, _, autos, _ := host.snapshot()
	if len(autos) != 0 {
		t.Fatalf("auto transaction recorded on canceled iteration: %+v", autos)
	}
}

func TestYAMLExecutorIterateWaitDeadline(t *testing.T) {
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{
		Name: "f", Wait: scenario.Wait{Min: time.Minute, Max: time.Minute},
	}}}
	host := newStubHost()
	ex := newCovExecutor(t, scn, host)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := ex.Iterate(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Iterate error = %v, want deadline", err)
	}
	_, _, autos, _ := host.snapshot()
	if len(autos) != 1 || autos[0] != model.OutcomeSuccess {
		t.Fatalf("auto transactions = %+v", autos)
	}
}

func TestYAMLExecutorWaitBranches(t *testing.T) {
	ex := &yamlExecutor{rnd: rand.New(rand.NewSource(1))}
	ctx := context.Background()
	if err := ex.wait(ctx, scenario.Wait{}); err != nil {
		t.Fatalf("zero wait: %v", err)
	}
	began := time.Now()
	if err := ex.wait(ctx, scenario.Wait{Min: 15 * time.Millisecond, Max: 5 * time.Millisecond}); err != nil {
		t.Fatalf("clamped wait: %v", err)
	}
	if elapsed := time.Since(began); elapsed < 10*time.Millisecond {
		t.Fatalf("clamped wait slept %v, want >= 10ms", elapsed)
	}
	if err := ex.wait(ctx, scenario.Wait{Min: 0, Max: time.Millisecond}); err != nil {
		t.Fatalf("ranged wait: %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ex.wait(canceled, scenario.Wait{Min: time.Minute, Max: time.Minute}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled wait error = %v", err)
	}
}

func TestYAMLExecutorSleepBranches(t *testing.T) {
	ex := &yamlExecutor{rnd: rand.New(rand.NewSource(2))}
	ctx := context.Background()
	began := time.Now()
	if err := ex.sleep(ctx, 15*time.Millisecond, time.Millisecond); err != nil {
		t.Fatalf("clamped sleep: %v", err)
	}
	if elapsed := time.Since(began); elapsed < 10*time.Millisecond {
		t.Fatalf("clamped sleep slept %v, want >= 10ms", elapsed)
	}
	if err := ex.sleep(ctx, 0, time.Millisecond); err != nil {
		t.Fatalf("ranged sleep: %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ex.sleep(canceled, time.Minute, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sleep error = %v", err)
	}
}

func (h *stubHost) RecordCustom(name, kind string, value float64) {}
