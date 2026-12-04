package script

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"go.starlark.net/starlark"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestNewResponseValueBranches(t *testing.T) {
	rv := newResponseValue(nil)
	if rv.ok || rv.errMsg != "no response returned by host" {
		t.Fatalf("nil response = %+v", rv)
	}
	withClass := newResponseValue(&exec.HTTPResponse{Status: 500, Outcome: model.OutcomeTargetError, ErrorClass: "status"})
	if withClass.ok || withClass.errMsg != "request failed (status, status 500)" {
		t.Fatalf("classed failure = %+v", withClass)
	}
	noClass := newResponseValue(&exec.HTTPResponse{Status: 502, Outcome: model.OutcomeTargetError})
	if noClass.ok || noClass.errMsg != "request failed (status 502)" {
		t.Fatalf("unclassed failure = %+v", noClass)
	}
	withErr := newResponseValue(&exec.HTTPResponse{Outcome: model.OutcomeTargetError, Err: errSentinel})
	if withErr.ok || withErr.errMsg != errSentinel.Error() {
		t.Fatalf("errored response = %+v", withErr)
	}
	ok := newResponseValue(&exec.HTTPResponse{Status: 200, Outcome: model.OutcomeSuccess, Body: []byte("hi")})
	if !ok.ok || ok.errMsg != "" || ok.status != 200 {
		t.Fatalf("success response = %+v", ok)
	}
}

var errSentinel = &scriptErrSentinel{}

type scriptErrSentinel struct{}

func (*scriptErrSentinel) Error() string { return "sentinel failure" }

func TestResponseValueStarlarkInterface(t *testing.T) {
	rv := &responseValue{status: 201, ok: true, elapsed: 12 * 1000000}
	if got := rv.String(); !strings.Contains(got, "status=201") {
		t.Fatalf("String = %q", got)
	}
	if rv.Type() != "response" {
		t.Fatalf("Type = %q", rv.Type())
	}
	rv.Freeze()
	if rv.Truth() != starlark.True {
		t.Fatalf("Truth = %v", rv.Truth())
	}
	if _, err := rv.Hash(); err == nil || !strings.Contains(err.Error(), "unhashable") {
		t.Fatalf("Hash error = %v", err)
	}
	if names := rv.AttrNames(); len(names) != 7 {
		t.Fatalf("AttrNames = %v", names)
	}
	if v, err := rv.Attr("unknown"); err != nil || v != nil {
		t.Fatalf("unknown Attr = %v/%v", v, err)
	}
}

func TestTextAndHeaderMethods(t *testing.T) {
	rv := &responseValue{body: []byte("payload"), header: http.Header{"X-Token": []string{"tok"}}}
	if _, err := rv.textMethod(nil, nil, starlark.Tuple{starlark.String("extra")}, nil); err == nil {
		t.Fatal("text with argument accepted")
	}
	text, err := rv.textMethod(nil, nil, nil, nil)
	if err != nil || text != starlark.String("payload") {
		t.Fatalf("text = %v/%v", text, err)
	}
	if _, err := rv.headerMethod(nil, nil, nil, nil); err == nil {
		t.Fatal("header without name accepted")
	}
	if _, err := rv.headerMethod(nil, nil, starlark.Tuple{starlark.MakeInt(1)}, nil); err == nil || !strings.Contains(err.Error(), "want string") {
		t.Fatalf("header type error = %v", err)
	}
	val, err := rv.headerMethod(nil, nil, starlark.Tuple{starlark.String("X-Token")}, nil)
	if err != nil || val != starlark.String("tok") {
		t.Fatalf("header = %v/%v", val, err)
	}
	empty := &responseValue{}
	val, err = empty.headerMethod(nil, nil, starlark.Tuple{starlark.String("X-Token")}, nil)
	if err != nil || val != starlark.String("") {
		t.Fatalf("nil header map = %v/%v", val, err)
	}
}

func TestJSONMethodErrorBranches(t *testing.T) {
	rv := &responseValue{body: []byte("{}")}
	if _, err := rv.jsonMethod(nil, nil, starlark.Tuple{starlark.String("a"), starlark.String("b")}, nil); err == nil {
		t.Fatal("too many json arguments accepted")
	}
	if _, err := rv.jsonMethod(nil, nil, starlark.Tuple{starlark.MakeInt(1)}, nil); err == nil || !strings.Contains(err.Error(), "want string") {
		t.Fatalf("json path type error = %v", err)
	}
	empty := &responseValue{}
	if _, err := empty.jsonMethod(nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "body is empty") {
		t.Fatalf("empty body error = %v", err)
	}
	huge := &responseValue{body: []byte("{\"n\": 1e999}")}
	if _, err := huge.jsonMethod(nil, nil, starlark.Tuple{starlark.String("n")}, nil); err == nil || !strings.Contains(err.Error(), "invalid JSON number") {
		t.Fatalf("bad number error = %v", err)
	}
}

func TestJSONLookupBranches(t *testing.T) {
	root := map[string]any{
		"a": map[string]any{"b": 2},
		"arr": []any{
			map[string]any{"id": 1},
			map[string]any{"id": 2},
		},
		"scalar": "text",
	}
	cases := []struct {
		path  string
		want  any
		found bool
	}{
		{"", root, true},
		{"$", root, true},
		{"$.", root, true},
		{"a.b", 2, true},
		{"a..b", 2, true},
		{"arr[1].id", 2, true},
		{"arr[0]", map[string]any{"id": 1}, true},
		{"scalar.sub", nil, false},
		{"scalar[0]", nil, false},
		{"miss", nil, false},
		{"scalar].x", nil, false},
		{"arr[", nil, false},
		{"arr[x]", nil, false},
		{"arr[-1]", nil, false},
		{"arr[9]", nil, false},
		{"arr[0]tail", nil, false},
		{"arr[0][1]", nil, false},
	}
	for _, tc := range cases {
		got, found := jsonLookup(root, tc.path)
		if found != tc.found {
			t.Fatalf("jsonLookup(%q) found = %v, want %v", tc.path, found, tc.found)
		}
		if tc.found && !deepEqualAny(got, tc.want) {
			t.Fatalf("jsonLookup(%q) = %#v, want %#v", tc.path, got, tc.want)
		}
	}
}

func deepEqualAny(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func TestJSONToStarlarkBranches(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, "None"},
		{true, "True"},
		{"s", "\"s\""},
		{json.Number("42"), "42"},
		{json.Number("18446744073709551615"), "18446744073709551615"},
		{json.Number("1.5"), "1.5"},
		{1.25, "1.25"},
		{[]any{json.Number("1"), "x"}, "[1, \"x\"]"},
		{map[string]any{"a": json.Number("1")}, "{\"a\": 1}"},
	}
	for _, tc := range cases {
		val, err := jsonToStarlark(tc.in)
		if err != nil {
			t.Fatalf("jsonToStarlark(%#v): %v", tc.in, err)
		}
		if got := val.String(); got != tc.want {
			t.Fatalf("jsonToStarlark(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := jsonToStarlark(json.Number("1e999")); err == nil || !strings.Contains(err.Error(), "invalid JSON number") {
		t.Fatalf("invalid number error = %v", err)
	}
	if _, err := jsonToStarlark(struct{}{}); err == nil || !strings.Contains(err.Error(), "unsupported JSON value") {
		t.Fatalf("unsupported value error = %v", err)
	}
	if _, err := jsonToStarlark([]any{struct{}{}}); err == nil || !strings.Contains(err.Error(), "unsupported JSON value") {
		t.Fatalf("array element error = %v", err)
	}
	if _, err := jsonToStarlark(map[string]any{"bad": struct{}{}}); err == nil || !strings.Contains(err.Error(), "unsupported JSON value") {
		t.Fatalf("map value error = %v", err)
	}
}
