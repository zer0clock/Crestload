package scenario

import (
	"net/http"
	"regexp"
	"testing"

	"crestload/internal/exec"
)

func TestProtocolStepCheck(t *testing.T) {
	vars := map[string]string{}
	step := &ProtocolStep{
		Name: "e",
		Extractors: []Extractor{
			{Name: "tok", Kind: ExtractJSON, Expr: "token", Required: true},
			{Name: "opt", Kind: ExtractJSON, Expr: "missing", Required: false},
			{Name: "hdr", Kind: ExtractHeader, Expr: "X-Test", Required: true},
			{Name: "re", Kind: ExtractRegex, Expr: "id=(\\d+)", Group: 1, Required: true, Regex: regexp.MustCompile("id=(\\d+)")},
		},
		Assertions: []Assertion{
			{Kind: AssertBodyContains, Value: "token"},
			{Kind: AssertJSONEquals, Path: "token", Value: "abc"},
			{Kind: AssertHeaderEquals, Header: "X-Test", Value: "v"},
		},
	}
	resp := &exec.HTTPResponse{Status: 200, Body: []byte(`{"token":"abc","id":"id=42"}`), Header: http.Header{"X-Test": []string{"v"}}}
	if err := step.Check(resp, vars); err != nil {
		t.Fatalf("check: %v", err)
	}
	if vars["tok"] != "abc" || vars["hdr"] != "v" || vars["re"] != "42" {
		t.Fatalf("vars = %v", vars)
	}
	if _, ok := vars["opt"]; ok {
		t.Fatalf("optional extract should not set: %v", vars)
	}
}

func TestProtocolStepCheckFailures(t *testing.T) {
	if err := (&ProtocolStep{Name: "e"}).Check(nil, nil); err == nil {
		t.Fatal("nil response")
	}
	if err := (&ProtocolStep{Name: "e", ExpectedStatus: []int{200}}).Check(&exec.HTTPResponse{Status: 500}, nil); err == nil {
		t.Fatal("status")
	}
	if err := (&ProtocolStep{Name: "e", Extractors: []Extractor{{Name: "x", Kind: ExtractJSON, Expr: "nope", Required: true}}}).Check(&exec.HTTPResponse{Body: []byte("{}")}, map[string]string{}); err == nil {
		t.Fatal("extract")
	}
	if err := (&ProtocolStep{Name: "e", Assertions: []Assertion{{Kind: AssertBodyContains, Value: "nope"}}}).Check(&exec.HTTPResponse{Body: []byte("body")}, nil); err == nil {
		t.Fatal("assert body")
	}
	if err := (&ProtocolStep{Name: "e", Assertions: []Assertion{{Kind: AssertJSONEquals, Path: "x", Value: "1"}}}).Check(&exec.HTTPResponse{Body: []byte("{}")}, nil); err == nil {
		t.Fatal("assert json")
	}
	if err := (&ProtocolStep{Name: "e", Assertions: []Assertion{{Kind: AssertJSONEquals, Path: "x", Value: "2"}}}).Check(&exec.HTTPResponse{Body: []byte(`{"x":1}`)}, nil); err == nil {
		t.Fatal("assert json value")
	}
	if err := (&ProtocolStep{Name: "e", Assertions: []Assertion{{Kind: AssertHeaderEquals, Header: "X", Value: "v"}}}).Check(&exec.HTTPResponse{Header: http.Header{}}, nil); err == nil {
		t.Fatal("assert header")
	}
	if err := (&ProtocolStep{Name: "e", Assertions: []Assertion{{Kind: "bogus"}}}).Check(&exec.HTTPResponse{}, nil); err == nil {
		t.Fatal("assert kind")
	}
}
