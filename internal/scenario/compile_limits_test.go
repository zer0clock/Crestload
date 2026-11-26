package scenario

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func parseExpectError(t *testing.T, src, want string) {
	t.Helper()
	_, err := Parse([]byte(src))
	if err == nil {
		t.Fatalf("expected error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err, want)
	}
}

func manyFlowsYAML(n int) []byte {
	var b strings.Builder
	b.WriteString("version: 1\nflows:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "  - name: f%d\n    steps:\n      - request: {method: GET, path: /}\n", i)
	}
	return []byte(b.String())
}

func manyStepsYAML(n int) []byte {
	var b strings.Builder
	b.WriteString("version: 1\nflows:\n  - name: f\n    steps:\n")
	for i := 0; i < n; i++ {
		b.WriteString("      - sleep: {min_ms: 0, max_ms: 0}\n")
	}
	return []byte(b.String())
}

func manyExtractorsYAML(n int) []byte {
	var b strings.Builder
	b.WriteString("version: 1\nflows:\n  - name: f\n    steps:\n      - request:\n          method: GET\n          path: /\n          extract:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "            x%d: {json: \"a\"}\n", i)
	}
	return []byte(b.String())
}

func manyAssertionsYAML(n int) []byte {
	var b strings.Builder
	b.WriteString("version: 1\nflows:\n  - name: f\n    steps:\n      - request:\n          method: GET\n          path: /\n          expect:\n            json:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "              k%d: v\n", i)
	}
	return []byte(b.String())
}

func manyHeadersYAML(n int) []byte {
	var b strings.Builder
	b.WriteString("version: 1\ndefaults:\n  headers:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "    H%d: v\n", i)
	}
	b.WriteString("flows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n")
	return []byte(b.String())
}

func TestParseScenarioLimits(t *testing.T) {
	longName := strings.Repeat("n", 121)
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"version", "version: 2\nflows: []\n", "unsupported scenario version"},
		{"scenario name", "version: 1\nname: " + longName + "\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n", "name is too long"},
		{"base url template", "version: 1\ndefaults: {base_url: \"{{unclosed\"}\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n", "defaults.base_url"},
		{"variable template", "version: 1\nvariables: {x: \"{{unclosed\"}\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n", "variables.x"},
		{"nil flow", "version: 1\nflows: [null]\n", "flows[0] is empty"},
		{"flow name", "version: 1\nflows:\n  - name: \"   \"\n    steps:\n      - request: {method: GET, path: /}\n", "flow name is required"},
		{"flow name long", "version: 1\nflows:\n  - name: " + longName + "\n    steps:\n      - request: {method: GET, path: /}\n", "name is too long"},
		{"flow steps", "version: 1\nflows:\n  - name: f\n    steps: []\n", "at least one step"},
		{"transaction name", "version: 1\nflows:\n  - name: f\n    steps:\n      - transaction:\n          name: \"\"\n          steps:\n            - request: {method: GET, path: /}\n", "transaction name is required"},
		{"transaction steps", "version: 1\nflows:\n  - name: f\n    steps:\n      - transaction: {name: t, steps: []}\n", "must have at least one step"},
		{"nested only transaction", "version: 1\nflows:\n  - name: f\n    steps:\n      - transaction:\n          name: outer\n          steps:\n            - transaction:\n                name: inner\n                steps:\n                  - request: {method: GET, path: /}\n", "nested transactions are not supported"},
		{"set name", "version: 1\nflows:\n  - name: f\n    steps:\n      - set: {name: \"bad name\", value: x}\n", "invalid set variable name"},
		{"set template", "version: 1\nflows:\n  - name: f\n    steps:\n      - set: {name: ok, value: \"{{unclosed\"}\n", "set \"ok\""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}

	parseExpectError(t, string(manyFlowsYAML(maxFlows+1)), "too many flows")
	parseExpectError(t, string(manyStepsYAML(maxStepsPerFlow+1)), "too many steps")
}

func TestParseHeaderLimits(t *testing.T) {
	parseExpectError(t, string(manyHeadersYAML(maxHeaderCount+1)), "too many defaults.headers")
	parseExpectError(t, "version: 1\ndefaults:\n  headers:\n    \"   \": v\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n", "invalid defaults.headers name")
	parseExpectError(t, "version: 1\ndefaults:\n  headers:\n    X-Long: "+strings.Repeat("v", maxHeaderValue+1)+"\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n", "value is too long")
	parseExpectError(t, "version: 1\ndefaults:\n  headers:\n    X-Tpl: \"{{unclosed\"\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n", "defaults.headers")
}

func TestParseRequestLimits(t *testing.T) {
	head := "version: 1\nflows:\n  - name: f\n    steps:\n      - request:\n          method: GET\n          path: /\n"
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"name too long", head + "          name: " + strings.Repeat("r", 201) + "\n", "request name is too long"},
		{"body too large", head + "          body: " + strings.Repeat("a", maxRequestBody+1) + "\n", "request body exceeds"},
		{"body template", head + "          body: \"{{unclosed\"\n", "body:"},
		{"timeout invalid", head + "          timeout_ms: 50\n", "timeout_ms must be between"},
		{"extract name", head + "          extract:\n            \"bad name\": {json: a}\n", "invalid extract name"},
		{"extract regex invalid", head + "          extract:\n            tok: {regex: \"(\"}\n", "regex"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}
	parseExpectError(t, string(manyExtractorsYAML(maxExtractCount+1)), "too many extractors")
	parseExpectError(t, string(manyAssertionsYAML(maxAssertions+1)), "too many assertions")
}

func TestParseRequestDefaults(t *testing.T) {
	src := "version: 1\nflows:\n  - name: f\n    steps:\n      - request:\n          path: /items?x=1\n          timeout_ms: 1500\n          extract:\n            skip: null\n            token:\n              regex: \"tok=([a-z]+)\"\n              group: 1\n              required: false\n"
	scn, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	req, ok := scn.Flows[0].Steps[0].(*RequestStep)
	if !ok {
		t.Fatalf("step = %T, want *RequestStep", scn.Flows[0].Steps[0])
	}
	if req.Method != "GET" {
		t.Errorf("default method = %q, want GET", req.Method)
	}
	if req.Name != "GET /items" {
		t.Errorf("derived name = %q, want GET /items", req.Name)
	}
	if req.Timeout != 1500*time.Millisecond {
		t.Errorf("timeout = %v, want 1500ms", req.Timeout)
	}
	if len(req.Extractors) != 1 {
		t.Fatalf("extractors = %+v, want 1", req.Extractors)
	}
	ex := req.Extractors[0]
	if ex.Name != "token" || ex.Kind != ExtractRegex || ex.Regex == nil || ex.Group != 1 || ex.Required {
		t.Fatalf("extractor = %+v", ex)
	}
}
