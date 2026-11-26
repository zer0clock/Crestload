package scenario

import "testing"

func TestCompileValidationExtras(t *testing.T) {
	valid := map[string]string{
		"sleep-and-set": `
version: 1
variables:
  greeting: hi
flows:
  - name: f
    steps:
      - sleep: {min_ms: 1, max_ms: 2}
      - set: {name: x, value: "{{greeting}}"}
      - request:
          method: GET
          path: https://example.com/x
          expect: {status: [200, 204], json: {ok: true}}
          extract:
            sid: {header: X-Session, required: false}
`,
		"weight-default": `
version: 1
flows:
  - name: f
    weight: 0
    steps:
      - request: {method: GET, path: /}
`,
	}
	for name, src := range valid {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(src)); err != nil {
				t.Fatalf("%v", err)
			}
		})
	}

	invalid := map[string]string{
		"bad-base-url": `
version: 1
defaults: {base_url: "ftp://example.com"}
flows:
  - name: f
    steps:
      - request: {method: GET, path: /}
`,
		"bad-timeout": `
version: 1
defaults: {timeout_ms: 50}
flows:
  - name: f
    steps:
      - request: {method: GET, path: /}
`,
		"bad-variable": `
version: 1
variables:
  "bad name": x
flows:
  - name: f
    steps:
      - request: {method: GET, path: /}
`,
		"bad-flow-wait": `
version: 1
flows:
  - name: f
    wait_ms: {min_ms: 5, max_ms: 1}
    steps:
      - request: {method: GET, path: /}
`,
		"bad-method": `
version: 1
flows:
  - name: f
    steps:
      - request: {method: "BAD METHOD", path: /}
`,
		"empty-path": `
version: 1
flows:
  - name: f
    steps:
      - request: {method: GET, path: ""}
`,
		"bad-expect": `
version: 1
flows:
  - name: f
    steps:
      - request: {method: GET, path: /, expect: {status: [42]}}
`,
		"bad-sleep": `
version: 1
flows:
  - name: f
    steps:
      - sleep: {min_ms: -1, max_ms: 1}
`,
	}
	for name, src := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(src)); err == nil {
				t.Fatalf("expected error")
			}
		})
	}
}
