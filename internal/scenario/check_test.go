package scenario

import (
	"net/http"
	"regexp"
	"testing"
	"time"

	"crestload/internal/exec"
)

func TestTemplateRenderBasics(t *testing.T) {
	plain, err := CompileTemplate("hello")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := plain.Static(); !ok || got != "hello" {
		t.Fatalf("static = %q %v", got, ok)
	}
	if got, _ := plain.Render(nil); got != "hello" {
		t.Fatalf("render = %q", got)
	}
	t.Setenv("CRESTLOAD_UNIT_ENV", "from-env")
	cases := []struct {
		tpl  string
		ctx  *RenderContext
		want string
	}{
		{"{{env.CRESTLOAD_UNIT_ENV}}", nil, "from-env"},
		{"{{env.CRESTLOAD_UNIT_MISSING|fallback}}", nil, "fallback"},
		{"vu={{vu.id}} it={{vu.iteration}}", &RenderContext{VUID: 7, Iteration: 3}, "vu=7 it=3"},
		{"run={{run.id}}", &RenderContext{RunID: "r1"}, "run=r1"},
		{"x={{x}} y={{vars.y}}", &RenderContext{Vars: map[string]string{"x": "1", "y": "2"}}, "x=1 y=2"},
		{"{{missing|d}}", &RenderContext{}, "d"},
	}
	for _, tc := range cases {
		tpl, err := CompileTemplate(tc.tpl)
		if err != nil {
			t.Fatalf("%s: %v", tc.tpl, err)
		}
		got, err := tpl.Render(tc.ctx)
		if err != nil {
			t.Fatalf("%s: %v", tc.tpl, err)
		}
		if got != tc.want {
			t.Fatalf("%s = %q want %q", tc.tpl, got, tc.want)
		}
	}
	if tpl, err := CompileTemplate("{{missing}}"); err == nil {
		if _, renderErr := tpl.Render(nil); renderErr == nil {
			t.Fatal("expected missing variable render error")
		}
	}
	if _, err := CompileTemplate("{{bad name}}"); err == nil {
		t.Fatal("expected invalid placeholder error")
	}
	if _, err := CompileTemplate("{{unclosed"); err == nil {
		t.Fatal("expected unclosed error")
	}
	if _, err := CompileTemplate("{{}}"); err == nil {
		t.Fatal("expected empty expression error")
	}
	tpl, _ := CompileTemplate("{{uuid}}")
	got, err := tpl.Render(nil)
	if err != nil || !regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(got) {
		t.Fatalf("uuid = %q err=%v", got, err)
	}
	tpl, _ = CompileTemplate("{{now_ms}}")
	got, err = tpl.Render(nil)
	if err != nil || len(got) < 13 {
		t.Fatalf("now_ms = %q err=%v", got, err)
	}
	if _, err := (&Template{raw: "{{x}}", parts: []templatePart{{name: "x"}}}).Render(nil); err == nil {
		t.Fatal("expected missing variable error")
	}
}

func TestRequestStepCheck(t *testing.T) {
	step := &RequestStep{
		Name: "req",
		Extractors: []Extractor{
			{Name: "id", Kind: ExtractJSON, Expr: "items.0.id", Required: true},
			{Name: "etag", Kind: ExtractHeader, Expr: "ETag", Required: true},
			{Name: "csrf", Kind: ExtractRegex, Expr: "csrf=([a-z]+)", Group: 1, Required: true, Regex: regexp.MustCompile("csrf=([a-z]+)")},
		},
		Assertions: []Assertion{
			{Kind: AssertBodyContains, Value: "ok"},
			{Kind: AssertJSONEquals, Path: "items.0.id", Value: "p1"},
			{Kind: AssertHeaderEquals, Header: "X-Test", Value: "yes"},
		},
	}
	resp := &exec.HTTPResponse{
		Status: 200,
		Header: http.Header{"Etag": []string{"abc"}, "X-Test": []string{"yes"}},
		Body:   []byte(`{"ok":true,"items":[{"id":"p1"}]}` + " csrf=token"),
	}
	vars := map[string]string{}
	if err := step.Check(resp, vars); err != nil {
		t.Fatal(err)
	}
	if vars["id"] != "p1" || vars["etag"] != "abc" || vars["csrf"] != "token" {
		t.Fatalf("extracted vars = %+v", vars)
	}

	if err := (&RequestStep{}).Check(&exec.HTTPResponse{Status: 400}, nil); err == nil {
		t.Fatal("expected status failure")
	}
	if err := (&RequestStep{ExpectedStatus: []int{201}}).Check(&exec.HTTPResponse{Status: 200}, nil); err == nil {
		t.Fatal("expected expected-status failure")
	}
	if err := (&RequestStep{ExpectedStatus: []int{201}}).Check(&exec.HTTPResponse{Status: 201}, nil); err != nil {
		t.Fatal(err)
	}
	if err := (&RequestStep{}).Check(nil, nil); err == nil {
		t.Fatal("expected nil response failure")
	}
	missing := &RequestStep{Extractors: []Extractor{{Name: "x", Kind: ExtractJSON, Expr: "nope", Required: true}}}
	if err := missing.Check(&exec.HTTPResponse{Status: 200, Body: []byte(`{}`)}, map[string]string{}); err == nil {
		t.Fatal("expected required extraction failure")
	}
	optional := &RequestStep{Extractors: []Extractor{{Name: "x", Kind: ExtractHeader, Expr: "X-Missing", Required: false}}}
	if err := optional.Check(&exec.HTTPResponse{Status: 200}, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	badAssert := &RequestStep{Assertions: []Assertion{{Kind: AssertBodyContains, Value: "absent"}}}
	if err := badAssert.Check(&exec.HTTPResponse{Status: 200, Body: []byte("hello")}, nil); err == nil {
		t.Fatal("expected assertion failure")
	}
	badJSON := &RequestStep{Assertions: []Assertion{{Kind: AssertJSONEquals, Path: "x", Value: "1"}}}
	if err := badJSON.Check(&exec.HTTPResponse{Status: 200, Body: []byte(`{"x":2}`)}, nil); err == nil {
		t.Fatal("expected json assertion failure")
	}
	badHeader := &RequestStep{Assertions: []Assertion{{Kind: AssertHeaderEquals, Header: "X-Test", Value: "no"}}}
	if err := badHeader.Check(&exec.HTTPResponse{Status: 200, Header: http.Header{"X-Test": []string{"yes"}}}, nil); err == nil {
		t.Fatal("expected header assertion failure")
	}
}

func TestNameOrDerived(t *testing.T) {
	cases := [][4]string{
		{"custom", "GET", "/x", "custom"},
		{"", "GET", "/items?x=1", "GET /items"},
		{"", "POST", "/items#frag", "POST /items"},
		{"", "GET", "", "GET /"},
	}
	for _, tc := range cases {
		if got := NameOrDerived(tc[0], tc[1], tc[2]); got != tc[3] {
			t.Fatalf("%v = %q", tc, got)
		}
	}
	_ = time.Now
}
