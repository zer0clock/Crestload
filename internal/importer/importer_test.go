package importer

import (
	"strings"
	"testing"

	"crestload/internal/scenario"
)

func validateYAML(t *testing.T, data []byte) {
	t.Helper()
	if _, err := scenario.Parse(data); err != nil {
		t.Fatalf("generated scenario invalid: %v\n%s", err, data)
	}
}

func TestFromHAR(t *testing.T) {
	source := []byte(`{"log":{"entries":[
 {"request":{"method":"GET","url":"https://api.example.com/v1/items?page=1","headers":[{"name":"Host","value":"api.example.com"},{"name":"Accept","value":"application/json"}]}},
 {"request":{"method":"GET","url":"https://api.example.com/v1/items?page=1","headers":[]}},
 {"request":{"method":"POST","url":"https://api.example.com/v1/orders","headers":[{"name":"Content-Type","value":"application/json"}],"postData":{"text":"{\"sku\":\"a\"}"}}},
 {"request":{"method":"GET","url":"https://api.example.com/static/app.js","headers":[]}}
]}}`)
	out, err := FromHAR(source)
	if err != nil {
		t.Fatalf("FromHAR: %v", err)
	}
	validateYAML(t, out)
	text := string(out)
	for _, want := range []string{"imported-har", "https://api.example.com", "/v1/orders", "application/json", "sku"} {
		if !strings.Contains(text, want) {
			t.Fatalf("HAR yaml missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "app.js") {
		t.Fatalf("static asset imported:\n%s", text)
	}
}

func TestFromHARErrors(t *testing.T) {
	if _, err := FromHAR([]byte("not json")); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err := FromHAR([]byte(`{"log":{"entries":[]}}`)); err == nil {
		t.Fatal("empty HAR accepted")
	}
	static := []byte(`{"log":{"entries":[{"request":{"method":"GET","url":"https://x/app.css"}}]}}`)
	if _, err := FromHAR(static); err == nil {
		t.Fatal("static-only HAR accepted")
	}
}

func TestFromCurl(t *testing.T) {
	out, err := FromCurl(`curl -X POST 'https://api.example.com/v1/login?x=1' -H 'Content-Type: application/json' -H "Authorization: Bearer t" -d '{"user":"a"}' -s`)
	if err != nil {
		t.Fatalf("FromCurl: %v", err)
	}
	validateYAML(t, out)
	text := string(out)
	for _, want := range []string{"imported-curl", "https://api.example.com", "/v1/login?x=1", "Bearer t", "user"} {
		if !strings.Contains(text, want) {
			t.Fatalf("curl yaml missing %q:\n%s", want, text)
		}
	}
	out, err = FromCurl(`curl https://x/get`)
	if err != nil || !strings.Contains(string(out), "GET /get") {
		t.Fatalf("plain curl = %v %s", err, out)
	}
	out, err = FromCurl("curl --url https://x/a -d 'a=1' -d 'b=2' -k")
	if err != nil || !strings.Contains(string(out), "a=1&b=2") {
		t.Fatalf("joined body = %v %s", err, out)
	}
}

func TestFromCurlErrors(t *testing.T) {
	cases := []struct{ command, want string }{
		{"curl", "no URL"},
		{"curl -X", "needs a value"},
		{"curl -H", "needs a value"},
		{"curl -d", "needs a value"},
		{"curl --url", "needs a value"},
		{"curl -q https://x", "unsupported option"},
		{"curl 'https://x", "unterminated"},
		{"curl https://x -H 'badheader'", "invalid header"},
		{"curl ftp://x", "http or https"},
	}
	for _, tc := range cases {
		if _, err := FromCurl(tc.command); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%q err = %v, want %q", tc.command, err, tc.want)
		}
	}
}

func TestFromOpenAPI(t *testing.T) {
	source := []byte(`openapi: 3.0.0
servers:
  - url: https://api.example.com/base
paths:
  /users:
    get:
      operationId: listUsers
    post: {}
  /orders/{id}:
    delete:
      operationId: deleteOrder
`)
	out, err := FromOpenAPI(source)
	if err != nil {
		t.Fatalf("FromOpenAPI: %v", err)
	}
	validateYAML(t, out)
	text := string(out)
	for _, want := range []string{"version: 2", "listUsers", "listUsers", "deleteOrder", "https://api.example.com"} {
		if !strings.Contains(text, want) {
			t.Fatalf("openapi yaml missing %q:\n%s", want, text)
		}
	}
}

func TestFromOpenAPIErrors(t *testing.T) {
	if _, err := FromOpenAPI([]byte("not: [yaml")); err == nil {
		t.Fatal("invalid yaml accepted")
	}
	if _, err := FromOpenAPI([]byte("openapi: 3.0.0")); err == nil {
		t.Fatal("missing paths accepted")
	}
	if _, err := FromOpenAPI([]byte("openapi: 3.0.0\npaths: {}")); err == nil {
		t.Fatal("empty paths accepted")
	}
	if _, err := FromOpenAPI([]byte("openapi: 3.0.0\npaths:\n  /x:\n    description: nope")); err == nil {
		t.Fatal("non-operation path accepted")
	}
}

func TestImportDispatchAndHelpers(t *testing.T) {
	if _, err := Import("bogus", nil); err == nil {
		t.Fatal("unknown format accepted")
	}
	if _, err := Import("curl", []byte("curl https://x/a")); err != nil {
		t.Fatalf("dispatch curl: %v", err)
	}
	used := map[string]int{}
	if got := uniqueName(used, ""); got != "request" {
		t.Fatalf("empty name = %q", got)
	}
	if got := uniqueName(used, "same"); got != "same" || uniqueName(used, "same") != "same #2" {
		t.Fatalf("duplicate names = %v", used)
	}
	long := strings.Repeat("x", 300)
	if got := uniqueName(map[string]int{}, long); len(got) != 200 {
		t.Fatalf("long name length = %d", len(got))
	}
	if keys := sortedKeys(map[string]any{"b": 1, "a": 2}); keys[0] != "a" {
		t.Fatalf("sorted keys = %v", keys)
	}
	if origin, uri, err := splitOrigin("https://x:8443/a?b=1"); err != nil || origin != "https://x:8443" || uri != "/a?b=1" {
		t.Fatalf("splitOrigin = %q %q %v", origin, uri, err)
	}
	if _, _, err := splitOrigin("nope"); err == nil {
		t.Fatal("relative origin accepted")
	}
	if pathOnly("/a?x=1") != "/a" || pathOnly("") != "/" {
		t.Fatal("pathOnly mismatch")
	}
	if tokens, err := splitShell("a 'b c' \"d\" e"); err != nil || len(tokens) != 4 || tokens[1] != "b c" || tokens[2] != "d" {
		t.Fatalf("splitShell = %v %v", tokens, err)
	}
}
