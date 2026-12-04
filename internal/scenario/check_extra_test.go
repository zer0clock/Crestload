package scenario

import (
	"net/http"
	"regexp"
	"testing"

	"crestload/internal/exec"
)

func TestValidateValidScenarioResult(t *testing.T) {
	src := []byte("version: 1\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n")
	res := Validate(src)
	if !res.Valid || len(res.Errors) != 0 {
		t.Fatalf("Validate = %+v, want valid", res)
	}
	if res.Summary.Requests != 1 || res.Summary.Flows != 1 {
		t.Fatalf("summary = %+v", res.Summary)
	}
}

func TestCheckErrorImplementsError(t *testing.T) {
	err := &CheckError{Class: "assertion", Message: "bad response"}
	if err.Error() != "bad response" {
		t.Fatalf("Error = %q", err.Error())
	}
}

func TestExtractValueBranches(t *testing.T) {
	jsonResp := &exec.HTTPResponse{
		Status: 200,
		Header: http.Header{"X-Token": []string{"tok"}},
		Body:   []byte("{\"obj\":{\"a\":1},\"str\":\"x\"}"),
	}
	cases := []struct {
		name  string
		resp  *exec.HTTPResponse
		ex    Extractor
		want  string
		found bool
	}{
		{"json object raw", jsonResp, Extractor{Kind: ExtractJSON, Expr: "obj"}, "{\"a\":1}", true},
		{"json string", jsonResp, Extractor{Kind: ExtractJSON, Expr: "str"}, "x", true},
		{"json missing", jsonResp, Extractor{Kind: ExtractJSON, Expr: "nope"}, "", false},
		{"header missing map", &exec.HTTPResponse{Body: []byte("{}")}, Extractor{Kind: ExtractHeader, Expr: "X-Token"}, "", false},
		{"regex without pattern", jsonResp, Extractor{Kind: ExtractRegex}, "", false},
		{"regex no match", jsonResp, Extractor{Kind: ExtractRegex, Regex: regexp.MustCompile("zzz")}, "", false},
		{"regex group out of range", jsonResp, Extractor{Kind: ExtractRegex, Regex: regexp.MustCompile("(obj)"), Group: 5}, "", false},
		{"unknown kind", jsonResp, Extractor{Kind: ExtractKind("bogus")}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, found := extractValue(tc.resp, tc.ex)
			if got != tc.want || found != tc.found {
				t.Fatalf("extractValue = %q/%v, want %q/%v", got, found, tc.want, tc.found)
			}
		})
	}
}

func TestCheckAssertionBranches(t *testing.T) {
	resp := &exec.HTTPResponse{
		Status: 200,
		Header: http.Header{"X-Test": []string{"yes"}},
		Body:   []byte("{\"obj\":{\"a\":1},\"n\":2}"),
	}
	if err := checkAssertion(resp, Assertion{Kind: AssertBodyContains, Value: "obj"}); err != nil {
		t.Fatalf("body contains: %v", err)
	}
	if err := checkAssertion(resp, Assertion{Kind: AssertJSONEquals, Path: "obj", Value: "{\"a\":1}"}); err != nil {
		t.Fatalf("json object raw: %v", err)
	}
	if err := checkAssertion(resp, Assertion{Kind: AssertJSONEquals, Path: "absent", Value: "1"}); err == nil {
		t.Fatal("expected missing json path error")
	}
	if err := checkAssertion(resp, Assertion{Kind: AssertJSONEquals, Path: "n", Value: "3"}); err == nil {
		t.Fatal("expected json mismatch error")
	}
	if err := checkAssertion(&exec.HTTPResponse{Status: 200}, Assertion{Kind: AssertHeaderEquals, Header: "X-Test", Value: "yes"}); err == nil {
		t.Fatal("expected nil header map error")
	}
	if err := checkAssertion(resp, Assertion{Kind: AssertKind("bogus")}); err == nil {
		t.Fatal("expected unknown assertion error")
	}
	if err := checkAssertion(resp, Assertion{Kind: AssertHeaderEquals, Header: "X-Test", Value: "yes"}); err != nil {
		t.Fatalf("header equals: %v", err)
	}
}

func TestRequestStepCheckWithoutVarMap(t *testing.T) {
	step := &RequestStep{
		Extractors: []Extractor{{Name: "tok", Kind: ExtractJSON, Expr: "tok", Required: true}},
	}
	if err := step.Check(jsonHTTPResponse(), nil); err != nil {
		t.Fatalf("Check: %v", err)
	}
}

func jsonHTTPResponse() *exec.HTTPResponse {
	return &exec.HTTPResponse{Status: 200, Body: []byte("{\"tok\":\"abc\"}")}
}
