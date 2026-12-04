package scenario

import (
	"errors"
	"strings"
	"testing"
)

func TestTemplateRawAccessor(t *testing.T) {
	tpl, err := CompileTemplate("prefix-{{x}}-suffix")
	if err != nil {
		t.Fatal(err)
	}
	if got := tpl.Raw(); got != "prefix-{{x}}-suffix" {
		t.Fatalf("Raw = %q", got)
	}
}

func TestCompileTemplateEmptyPlaceholderName(t *testing.T) {
	// "{{|fallback}}" has an empty variable name before the default separator.
	if _, err := CompileTemplate("{{|fallback}}"); err == nil || !strings.Contains(err.Error(), "empty template variable") {
		t.Fatalf("error = %v, want empty variable error", err)
	}
}

func TestTemplateResolveUnavailableContext(t *testing.T) {
	cases := []struct {
		tpl  string
		want string
	}{
		{"{{vu.id}}", "vu.id is not available"},
		{"{{vu.iteration}}", "vu.iteration is not available"},
		{"{{run.id}}", "undefined template variable"},
		{"{{env.}}", "undefined template variable"},
		{"{{missing}}", "undefined template variable"},
	}
	for _, tc := range cases {
		tpl, err := CompileTemplate(tc.tpl)
		if err != nil {
			t.Fatalf("%s: %v", tc.tpl, err)
		}
		if _, err := tpl.Render(nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s Render error = %v, want %q", tc.tpl, err, tc.want)
		}
	}
}

func TestTemplateRenderWithInjectedEnv(t *testing.T) {
	t.Setenv("CRESTLOAD_SCENARIO_ENV", "from-os")
	ctx := &RenderContext{Env: func(key string) string {
		switch key {
		case "CRESTLOAD_SCENARIO_MISSING":
			return ""
		case "CRESTLOAD_SCENARIO_INJECTED":
			return "from-func"
		}
		return ""
	}}
	cases := []struct {
		tpl  string
		want string
	}{
		{"{{env.CRESTLOAD_SCENARIO_ENV}}", "from-os"},
		{"{{env.CRESTLOAD_SCENARIO_INJECTED}}", "from-func"},
		{"{{env.CRESTLOAD_SCENARIO_MISSING|fallback}}", "fallback"},
	}
	for _, tc := range cases {
		tpl, err := CompileTemplate(tc.tpl)
		if err != nil {
			t.Fatalf("%s: %v", tc.tpl, err)
		}
		got, err := tpl.Render(ctx)
		if err != nil {
			t.Fatalf("%s Render: %v", tc.tpl, err)
		}
		if got != tc.want {
			t.Fatalf("%s = %q, want %q", tc.tpl, got, tc.want)
		}
	}
}

func TestTemplateRunIDEmptyContext(t *testing.T) {
	tpl, err := CompileTemplate("{{run.id}}")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tpl.Render(&RenderContext{}); err == nil || !strings.Contains(err.Error(), "undefined") {
		t.Fatalf("Render = %q, %v; want undefined error", got, err)
	}
}

func TestTemplateRenderPropagatesPartError(t *testing.T) {
	tpl, err := CompileTemplate("{{vu.id}}")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tpl.Render(nil); err == nil || got != "" {
		t.Fatalf("Render = %q, %v; want error", got, err)
	}
}

func TestNewUUIDFallback(t *testing.T) {
	old := uuidRandRead
	uuidRandRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { uuidRandRead = old })

	tpl, err := CompileTemplate("{{uuid}}")
	if err != nil {
		t.Fatal(err)
	}
	first, err := tpl.Render(nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.HasPrefix(first, "00000000-0000-4000-8000-") || len(first) != 36 {
		t.Fatalf("fallback uuid = %q", first)
	}
	second, err := tpl.Render(nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if second == first {
		t.Fatalf("fallback uuids did not advance: %q", first)
	}
}
