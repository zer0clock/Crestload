package importer

import (
	"strings"
	"testing"
)

func TestImportDispatchAllFormats(t *testing.T) {
	har := []byte(`{"log":{"entries":[{"request":{"method":"GET","url":"https://x/a"}}]}}`)
	if _, err := Import("HAR", har); err != nil {
		t.Fatalf("HAR dispatch: %v", err)
	}
	openapi := []byte("openapi: 3.0.0\npaths:\n  /x:\n    get: {}\n")
	if _, err := Import("openapi", openapi); err != nil {
		t.Fatalf("openapi dispatch: %v", err)
	}
	if _, err := Import(" curl ", []byte("curl https://x/a")); err != nil {
		t.Fatalf("curl dispatch: %v", err)
	}
	if _, err := Import("har", []byte("{}")); err == nil {
		t.Fatal("invalid HAR via Import accepted")
	}
}

func TestHARSkipBranches(t *testing.T) {
	source := []byte(`{"log":{"entries":[
 {"request":{"method":"","url":"https://x/a"}},
 {"request":{"method":"GET","url":""}},
 {"request":{"method":"GET","url":"://bad"}},
 {"request":{"method":"GET","url":"/relative"}},
 {"request":{"method":"GET","url":"https://x/ok"}}
]}}`)
	out, err := FromHAR(source)
	if err != nil {
		t.Fatalf("FromHAR: %v", err)
	}
	if strings.Contains(string(out), "bad") || !strings.Contains(string(out), "/ok") {
		t.Fatalf("HAR skip output:\n%s", out)
	}
}

func TestCurlMoreBranches(t *testing.T) {
	cases := []string{
		"curl --compressed --url https://x/a",
		`curl "https://x/a\"b"`,
		`curl 'https://x/a\b'`,
		`curl https://x/a\ b`,
	}
	for _, command := range cases {
		if _, err := FromCurl(command); err != nil {
			t.Fatalf("%q: %v", command, err)
		}
	}
	if _, err := FromCurl(`curl https://x/a\`); err == nil || !strings.Contains(err.Error(), "unterminated") {
		t.Fatalf("dangling escape err = %v", err)
	}
	if tokens, err := splitShell("a\\b 'c\\d'"); err != nil || len(tokens) != 2 || tokens[0] != "ab" || tokens[1] != `c\d` {
		t.Fatalf("splitShell escapes = %#v %v", tokens, err)
	}
}

func TestOpenAPIBaseURLFallbacks(t *testing.T) {
	cases := []string{
		"openapi: 3.0.0\npaths:\n  /x:\n    get: {}\n",
		"openapi: 3.0.0\nservers: nope\npaths:\n  /x:\n    get: {}\n",
		"openapi: 3.0.0\nservers:\n  - nope\npaths:\n  /x:\n    get: {}\n",
		"openapi: 3.0.0\nservers:\n  - url: 42\npaths:\n  /x:\n    get: {}\n",
		"openapi: 3.0.0\nservers:\n  - url: /relative\npaths:\n  /x:\n    get: {}\n",
	}
	for _, source := range cases {
		out, err := FromOpenAPI([]byte(source))
		if err != nil {
			t.Fatalf("source %q: %v", source, err)
		}
		if !strings.Contains(string(out), "http://127.0.0.1:8080") {
			t.Fatalf("default base missing:\n%s", out)
		}
	}
	out, err := FromOpenAPI([]byte(`{"openapi":"3.0.0","paths":{"/bad":"nope","/x":{"trace":{},"get":{}},"/y":null}}`))
	if err != nil {
		t.Fatalf("mixed paths: %v", err)
	}
	if !strings.Contains(string(out), "GET /x") {
		t.Fatalf("mixed paths output:\n%s", out)
	}
}

func TestUtilBranches(t *testing.T) {
	if _, _, err := splitOrigin("http://[::1"); err == nil {
		t.Fatal("invalid URL accepted")
	}
	if _, _, err := splitOrigin("http:///path"); err == nil || !strings.Contains(err.Error(), "no host") {
		t.Fatalf("hostless URL err = %v", err)
	}
	if pathOnly("?x=1") != "" || pathOnly("#frag") != "" || pathOnly("ok") != "ok" {
		t.Fatal("pathOnly branches")
	}
}
