package script

import (
	"errors"
	"strings"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestExplicitTransactionOutcomes(t *testing.T) {
	src := `
def t(ctx):
    def flow():
        http.get("/x")
    transaction(ctx, "buy", flow)
add_task("t", t)
`
	cases := []struct {
		name    string
		handler func(*exec.HTTPRequest) *exec.HTTPResponse
		want    model.Outcome
	}{
		{"success", func(*exec.HTTPRequest) *exec.HTTPResponse { return jsonResponse(200, "{}") }, model.OutcomeSuccess},
		{"target-error", func(*exec.HTTPRequest) *exec.HTTPResponse { return failedResponse(500) }, model.OutcomeTargetError},
		{"generator-error", func(*exec.HTTPRequest) *exec.HTTPResponse { return generatorErrResponse() }, model.OutcomeGeneratorError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prog := compileOK(t, src, Options{Filename: "txn.star", BaseURL: "http://example.test"})
			host := newFakeHost(1)
			host.handler = tc.handler
			vu := newStartedVU(t, prog, host)
			if err := vu.Iterate(t.Context()); err != nil {
				// HTTP failures are not Go errors; only assertion helpers would
				// surface here.
				t.Fatalf("Iterate: %v", err)
			}
			if got := host.begunTxns(); len(got) != 1 || got[0] != "buy" {
				t.Errorf("begun = %v, want [buy]", got)
			}
			if got := host.endedTxns(); len(got) != 1 || got[0] != tc.want {
				t.Errorf("ended = %v, want [%s]", got, tc.want)
			}
			if got := host.autoTxns(); len(got) != 0 {
				t.Errorf("explicit transaction must suppress auto transaction, got %+v", got)
			}
			if len(host.errors()) != 0 {
				t.Errorf("script errors recorded: %+v", host.errors())
			}
		})
	}
}

func TestNestedTransactionRejected(t *testing.T) {
	src := `
def t(ctx):
    def outer_flow():
        http.get("/outer")
        def inner_flow():
            http.get("/inner")
        transaction(ctx, "inner", inner_flow)
    transaction(ctx, "outer", outer_flow)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "nested.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := vu.Iterate(t.Context())
	if err == nil {
		t.Fatal("expected nested transaction error")
	}
	if !strings.Contains(err.Error(), "nested transactions are not allowed") {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := host.begunTxns(); len(got) != 1 || got[0] != "outer" {
		t.Errorf("begun = %v, want [outer]", got)
	}
	if got := host.endedTxns(); len(got) != 1 || got[0] != model.OutcomeGeneratorError {
		t.Errorf("ended = %v, want generator_error", got)
	}
	if got := host.errors(); len(got) != 1 || got[0].class != "script" {
		t.Errorf("script errors = %+v", got)
	}
}

func TestTransactionContinueOnError(t *testing.T) {
	src := `
def t(ctx):
    def flow():
        http.get("/x")
        fail("business failure")
    transaction(ctx, "flow", flow, continue_on_error=True)
    ctx.set("after", "ran")
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "cont.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("continue_on_error should swallow the script error, got %v", err)
	}
	if got := host.endedTxns(); len(got) != 1 || got[0] != model.OutcomeGeneratorError {
		t.Errorf("ended = %v, want generator_error", got)
	}
	if len(host.errors()) != 1 {
		t.Errorf("script error should still be recorded, got %+v", host.errors())
	}
	if got := host.varSnapshot()["after"]; got != "ran" {
		t.Errorf("script did not continue after transaction, after=%q", got)
	}
}

func TestTransactionContinueOnErrorDoesNotHideFailedResponses(t *testing.T) {
	// continue_on_error only covers script errors; HTTP failures are already
	// expressed through r.ok and just mark the transaction outcome.
	src := `
def t(ctx):
    def flow():
        r = http.get("/fail")
        if r.ok:
            fail("expected failure")
    transaction(ctx, "flow", flow, continue_on_error=True)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "cont.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	host.handler = func(*exec.HTTPRequest) *exec.HTTPResponse { return failedResponse(503) }
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if got := host.endedTxns(); len(got) != 1 || got[0] != model.OutcomeTargetError {
		t.Errorf("ended = %v, want target_error", got)
	}
	if len(host.errors()) != 0 {
		t.Errorf("no script error expected, got %+v", host.errors())
	}
}

func TestTransactionPropagatesScriptError(t *testing.T) {
	src := `
def t(ctx):
    def flow():
        fail("kaboom")
    transaction(ctx, "flow", flow)
    ctx.set("after", "ran")
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "prop.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := vu.Iterate(t.Context())
	if err == nil {
		t.Fatal("expected script error to propagate")
	}
	if !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "prop.star:") {
		t.Fatalf("error lacks position: %v", err)
	}
	if got := host.endedTxns(); len(got) != 1 || got[0] != model.OutcomeGeneratorError {
		t.Errorf("ended = %v, want generator_error", got)
	}
	if got := host.varSnapshot()["after"]; got != "" {
		t.Errorf("script should not continue after propagated error, after=%q", got)
	}
}

func TestTransactionBeginError(t *testing.T) {
	src := `
def t(ctx):
    transaction(ctx, "flow", lambda: None)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "begin.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	host.beginErr = errors.New("engine unavailable")
	vu := newStartedVU(t, prog, host)
	err := vu.Iterate(t.Context())
	if err == nil || !strings.Contains(err.Error(), "engine unavailable") {
		t.Fatalf("Iterate error = %v, want begin failure", err)
	}
	if len(host.endedTxns()) != 0 {
		t.Errorf("EndTransaction must not run when BeginTransaction fails")
	}
}

func TestTransactionArgumentValidation(t *testing.T) {
	cases := []struct {
		name string
		call string
		want string
	}{
		{"empty-name", `transaction(ctx, "", lambda: None)`, "must not be empty"},
		{"not-callable", `transaction(ctx, "x", 42)`, "fn must be a function"},
		{"name-type", `transaction(ctx, 1, lambda: None)`, "name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `def t(ctx):
    ` + tc.call + `
add_task("t", t)
`
			prog := compileOK(t, src, Options{Filename: "args.star", BaseURL: "http://example.test"})
			host := newFakeHost(1)
			vu := newStartedVU(t, prog, host)
			err := vu.Iterate(t.Context())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Iterate error = %v, want %q", err, tc.want)
			}
			if len(host.begunTxns()) != 0 {
				t.Errorf("invalid transaction must not begin")
			}
		})
	}
}
