package scenario

import (
	"strings"
	"testing"
)

func TestParseValidScenario(t *testing.T) {
	src := []byte(`
version: 1
name: test
defaults:
  base_url: http://127.0.0.1:8080
  timeout_ms: 2000
  headers:
    X-Test: yes
variables:
  email: user-{{vu.id}}@example.com
flows:
  - name: browse
    weight: 2
    wait_ms: {min_ms: 1, max_ms: 2}
    steps:
      - request:
          name: list
          method: GET
          path: /items
          expect:
            status: 200
            body_contains: ok
            json: {id: "1"}
          extract:
            first_id: {json: "items.0.id"}
      - transaction:
          name: detail
          steps:
            - request:
                method: GET
                path: "/items/{{first_id}}"
                headers:
                  Authorization: "Bearer {{token}}"
`)
	scn, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if scn.Name != "test" || len(scn.Flows) != 1 {
		t.Fatalf("unexpected scenario: %+v", scn)
	}
	if scn.Summary.Requests != 2 || scn.Summary.Transactions != 1 {
		t.Fatalf("summary = %+v", scn.Summary)
	}
	if scn.Flows[0].Steps[0].(*RequestStep).Name != "list" {
		t.Fatalf("request name not preserved")
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"unknown field", "version: 1\nbogus: true\nflows: []\n", "field bogus not found"},
		{"no flows", "version: 1\n", "at least one flow"},
		{"nested transaction", `
version: 1
flows:
  - name: f
    steps:
      - transaction:
          name: outer
          steps:
            - transaction:
                name: inner
                steps:
                  - request: {method: GET, path: /}
`, "nested transactions"},
		{"bad status", `
version: 1
flows:
  - name: f
    steps:
      - request: {method: GET, path: /, expect: {status: 999}}
`, "invalid expected status"},
		{"unclosed template", `
version: 1
flows:
  - name: f
    steps:
      - request: {method: GET, path: "/{{foo"}
`, "unclosed"},
		{"bad extract", `
version: 1
flows:
  - name: f
    steps:
      - request:
          method: GET
          path: /
          extract:
            x: {json: a, header: b}
`, "exactly one"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.src))
			if err == nil {
				t.Fatalf("expected error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestValidationResult(t *testing.T) {
	res := Validate([]byte("version: 1\nflows: []\n"))
	if res.Valid || len(res.Errors) == 0 {
		t.Fatalf("expected invalid result: %+v", res)
	}
}
