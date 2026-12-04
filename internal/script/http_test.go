package script

import (
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
)

func TestHTTPArgumentMapping(t *testing.T) {
	src := `
def call(ctx):
    http.request(ctx, "post", "api/login?x=1",
                 name="login",
                 headers={"Content-Type": "application/json", "X-N": "7"},
                 body="payload",
                 expect_status=[200, 201],
                 timeout_ms=1500)
add_task("call", call)
`
	prog := compileOK(t, src, Options{Filename: "http.star", BaseURL: "http://example.test/base/"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	got := host.requestAt(0)
	if got.method != "POST" {
		t.Errorf("method = %q, want POST", got.method)
	}
	if want := "http://example.test/base/api/login?x=1"; got.url != want {
		t.Errorf("url = %q, want %q", got.url, want)
	}
	if got.name != "login" {
		t.Errorf("name = %q, want login", got.name)
	}
	if got.headers["Content-Type"] != "application/json" || got.headers["X-N"] != "7" {
		t.Errorf("headers = %+v", got.headers)
	}
	if got.body != "payload" {
		t.Errorf("body = %q", got.body)
	}
	if got.timeout != 1500*time.Millisecond {
		t.Errorf("timeout = %v", got.timeout)
	}
	if len(got.expect) != 2 || got.expect[0] != 200 || got.expect[1] != 201 {
		t.Errorf("expect_status = %v", got.expect)
	}
}

func TestHTTPDefaultNameAndURLJoin(t *testing.T) {
	src := `
def call(ctx):
    http.get("/a")
    http.request(ctx, "put", "b")
    http.get("https://other.test/abs")
    http.get("?q=1")
add_task("call", call)
`
	prog := compileOK(t, src, Options{Filename: "http.star", BaseURL: "http://example.test/base"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	wantURLs := []string{
		"http://example.test/base/a",
		"http://example.test/base/b",
		"https://other.test/abs",
		"http://example.test/base?q=1",
	}
	wantNames := []string{"GET /a", "PUT b", "GET https://other.test/abs", "GET ?q=1"}
	urls := host.urls()
	if len(urls) != len(wantURLs) {
		t.Fatalf("got %d requests, want %d: %v", len(urls), len(wantURLs), urls)
	}
	for i := range wantURLs {
		if urls[i] != wantURLs[i] {
			t.Errorf("request[%d].url = %q, want %q", i, urls[i], wantURLs[i])
		}
		if got := host.requestAt(i).name; got != wantNames[i] {
			t.Errorf("request[%d].name = %q, want %q", i, got, wantNames[i])
		}
	}
}

func TestHTTPArgumentValidation(t *testing.T) {
	cases := []struct {
		name string
		call string
		want string
	}{
		{"empty-path", `http.get("")`, "path must not be empty"},
		{"expect-type", `http.get("/x", expect_status="200")`, "expect_status"},
		{"headers-type", `http.get("/x", headers=[1])`, "headers must be a dict"},
		{"header-value", `http.get("/x", headers={"X": 1})`, "header"},
		{"body-type", `http.get("/x", body=[1])`, "body must be a string"},
		{"timeout-range", `http.get("/x", timeout_ms=400000)`, "timeout_ms must be between"},
		{"timeout-negative", `http.get("/x", timeout_ms=-1)`, "timeout_ms must be between"},
		{"request-method", `http.request(ctx, "", "/x")`, "method must not be empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `def call(ctx):
    ` + tc.call + `
add_task("call", call)
`
			prog := compileOK(t, src, Options{Filename: "http.star", BaseURL: "http://example.test"})
			host := newFakeHost(1)
			vu := newStartedVU(t, prog, host)
			err := vu.Iterate(t.Context())
			if err == nil {
				t.Fatalf("expected error for %s", tc.call)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
			if host.requestCount() != 0 {
				t.Errorf("invalid call still reached the host")
			}
			if len(host.errors()) == 0 {
				t.Errorf("script error was not recorded through the host")
			}
		})
	}
}

func TestResponseAccessors(t *testing.T) {
	body := `{"data":{"token":"tok-1","n":3,"ratio":1.5,"ok":true,"nil":null,"arr":[{"id":10},{"id":20}]},"meta":{"page":2}}`
	src := `
def check(ctx):
    r = http.get("/profile")
    if r.status != 201:
        fail("status = " + str(r.status))
    if not r.ok:
        fail("expected ok, error=" + r.error)
    if r.error != "":
        fail("error = " + r.error)
    if r.elapsed_ms != 12:
        fail("elapsed_ms = " + str(r.elapsed_ms))
    if r.text() == "":
        fail("text is empty")
    if r.header("X-Request-Id") != "req-42":
        fail("header = " + r.header("X-Request-Id"))
    if r.header("missing") != "":
        fail("missing header should be empty")
    if r.json("data.token") != "tok-1":
        fail("token")
    if r.json("data.n") != 3:
        fail("n")
    if r.json("data.ratio") != 1.5:
        fail("ratio")
    if r.json("data.ok") != True:
        fail("ok json")
    if r.json("data.nil") != None:
        fail("nil json")
    if r.json("data.arr[1].id") != 20:
        fail("arr")
    if r.json("data.missing") != None:
        fail("missing path should be None")
    if r.json("meta.page") != 2:
        fail("page")
    ctx.set("text", r.text())
add_task("check", check)
`
	prog := compileOK(t, src, Options{Filename: "resp.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	host.handler = func(req *exec.HTTPRequest) *exec.HTTPResponse {
		return jsonResponse(201, body)
	}
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if got := host.varSnapshot()["text"]; got != body {
		t.Fatalf("recorded text = %q, want %q", got, body)
	}
}

func TestResponseFailureFields(t *testing.T) {
	src := `
def check(ctx):
    r = http.get("/fail")
    if r.ok:
        fail("expected failure")
    if r.status != 500:
        fail("status")
    if r.error == "":
        fail("error message should be present")
    if r.text() != "nope":
        fail("text")
add_task("check", check)
`
	prog := compileOK(t, src, Options{Filename: "resp.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	host.handler = func(*exec.HTTPRequest) *exec.HTTPResponse { return failedResponse(500) }
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
}

func TestResponseJSONError(t *testing.T) {
	src := `
def check(ctx):
    r = http.get("/text")
    r.json()
add_task("check", check)
`
	prog := compileOK(t, src, Options{Filename: "resp.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	host.handler = func(*exec.HTTPRequest) *exec.HTTPResponse {
		return jsonResponse(200, "not-json")
	}
	vu := newStartedVU(t, prog, host)
	err := vu.Iterate(t.Context())
	if err == nil {
		t.Fatal("expected invalid JSON error")
	}
	if !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("unexpected error: %v", err)
	}
}
