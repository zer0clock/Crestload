package script

import (
	"strings"
	"testing"

	"crestload/internal/exec"
)

func TestHostBaseURLWinsOverOption(t *testing.T) {
	src := `
def call(ctx):
    http.get("/x")
add_task("call", call)
`
	prog := compileOK(t, src, Options{Filename: "base.star", BaseURL: "http://compile-time.test"})
	host := newFakeHost(1)
	host.baseURL = "http://runtime.test/api"
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if got := host.requestAt(0).url; got != "http://runtime.test/api/x" {
		t.Fatalf("url = %q, want runtime base URL", got)
	}
}

func TestHTTPExplicitCtxPositional(t *testing.T) {
	src := `
def call(ctx):
    http.get(ctx, "/a")
    http.post(ctx, "/b", body="x")
add_task("call", call)
`
	prog := compileOK(t, src, Options{Filename: "ctxarg.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if host.requestCount() != 2 {
		t.Fatalf("requests = %d, want 2", host.requestCount())
	}
	if got := host.requestAt(0).url; got != "http://example.test/a" {
		t.Errorf("url = %q", got)
	}
}

func TestHTTPWithoutHostReturnsFailureResponse(t *testing.T) {
	src := `
def call(ctx):
    r = http.get("/x")
    if r.ok:
        fail("expected not ok without a host")
    if r.error == "":
        fail("expected an error message")
add_task("call", call)
`
	prog := compileOK(t, src, Options{Filename: "nohost.star", BaseURL: "http://example.test"})
	vu := prog.NewVU(nil)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer vu.Stop(t.Context())
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
}

func TestValidateReturnsAllResolverErrors(t *testing.T) {
	src := "a = missing_one\nb = missing_two\n\ndef f(ctx):\n    pass\n\nadd_task(\"f\", f)\n"
	res := Validate(src, Options{Filename: "multi.star"})
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	if len(res.Errors) < 2 {
		t.Fatalf("errors = %+v, want at least 2 resolver errors", res.Errors)
	}
	if res.Errors[0].Line != 1 || res.Errors[1].Line != 2 {
		t.Fatalf("line numbers = %+v", res.Errors)
	}
}

func TestResponseJSONWholeDocument(t *testing.T) {
	src := `
def check(ctx):
    r = http.get("/list")
    doc = r.json()
    if type(doc) != "list":
        fail("type = " + type(doc))
    if len(doc) != 2:
        fail("len")
    if doc[0]["id"] != 1 or doc[1]["id"] != 2:
        fail("items")
    if r.json("$[1].id") != 2:
        fail("path")
add_task("check", check)
`
	prog := compileOK(t, src, Options{Filename: "json.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	host.handler = func(*exec.HTTPRequest) *exec.HTTPResponse {
		return jsonResponse(200, `[{"id":1},{"id":2}]`)
	}
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
}

func TestHTTPExpectStatusSingleInt(t *testing.T) {
	src := `
def call(ctx):
    http.get("/x", expect_status=204)
add_task("call", call)
`
	prog := compileOK(t, src, Options{Filename: "expect.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	got := host.requestAt(0).expect
	if len(got) != 1 || got[0] != 204 {
		t.Fatalf("expect_status = %v, want [204]", got)
	}
}

func TestValidateEmptySource(t *testing.T) {
	res := Validate("", Options{Filename: "empty.star"})
	if res.Valid {
		t.Fatal("empty source must be invalid")
	}
	if len(res.Errors) == 0 || !strings.Contains(res.Errors[0].Message, "no tasks registered") {
		t.Fatalf("errors = %+v", res.Errors)
	}
}
