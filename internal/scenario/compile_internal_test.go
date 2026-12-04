package scenario

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestValidationErrorsErrorText(t *testing.T) {
	if got := (&ValidationErrors{}).Error(); got != "invalid scenario" {
		t.Fatalf("empty Error = %q", got)
	}
	ve := &ValidationErrors{Errors: []model.ValidationError{
		{Message: "first"},
		{Line: 7, Message: "second"},
	}}
	want := "invalid scenario: first; line 7: second"
	if got := ve.Error(); got != want {
		t.Fatalf("Error = %q, want %q", got, want)
	}
}

func TestErrorsOfExtraction(t *testing.T) {
	if errs := ErrorsOf(nil); errs != nil {
		t.Fatalf("ErrorsOf(nil) = %+v", errs)
	}
	ve := &ValidationErrors{Errors: []model.ValidationError{{Line: 3, Message: "bad"}}}
	if errs := ErrorsOf(ve); len(errs) != 1 || errs[0].Line != 3 {
		t.Fatalf("ErrorsOf(ValidationErrors) = %+v", errs)
	}
	plain := errors.New("plain failure")
	if errs := ErrorsOf(plain); len(errs) != 1 || errs[0].Message != "plain failure" {
		t.Fatalf("ErrorsOf(plain) = %+v", errs)
	}
}

func TestBuilderWarnf(t *testing.T) {
	b := &builder{}
	b.warnf("warning %d", 2)
	if len(b.warnings) != 1 || b.warnings[0] != "warning 2" {
		t.Fatalf("warnings = %+v", b.warnings)
	}
}

func TestParseOversizedContent(t *testing.T) {
	_, err := Parse(make([]byte, maxScriptBytes+1))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want size limit", err)
	}
}

func TestParseDecodeErrors(t *testing.T) {
	if _, err := Parse([]byte("version: [\n")); err == nil {
		t.Fatal("expected YAML syntax error")
	}
	_, err := Parse([]byte("version: not-a-number\nflows: []\n"))
	if err == nil || !strings.Contains(err.Error(), "cannot unmarshal") {
		t.Fatalf("error = %v, want type error", err)
	}
	if errs := ErrorsOf(err); len(errs) == 0 || errs[0].Line != 1 {
		t.Fatalf("type error line = %+v", errs)
	}
}

func TestSplitYAMLLine(t *testing.T) {
	cases := []struct {
		in   string
		line int
		msg  string
	}{
		{"line 42: bad field", 42, "bad field"},
		{"  line 7: x", 7, "x"},
		{"no prefix", 0, "no prefix"},
		{"line : missing number", 0, "line : missing number"},
	}
	for _, tc := range cases {
		line, msg := splitYAMLLine(tc.in)
		if line != tc.line || msg != tc.msg {
			t.Fatalf("splitYAMLLine(%q) = %d,%q want %d,%q", tc.in, line, msg, tc.line, tc.msg)
		}
	}
}

func TestLoadFileMissingFile(t *testing.T) {
	if _, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("expected read error")
	}
}

func TestYAMLStepUnmarshalErrors(t *testing.T) {
	head := "version: 1\nflows:\n  - name: f\n    steps:\n"
	cases := []struct {
		name string
		step string
	}{
		{"non mapping", "      - 42\n"},
		{"request decode", "      - request: 42\n"},
		{"transaction decode", "      - transaction: 42\n"},
		{"sleep decode", "      - sleep: 42\n"},
		{"set decode", "      - set: 42\n"},
		{"two fields", "      - request: {method: GET, path: /}\n        sleep: {min_ms: 1, max_ms: 2}\n"},
		{"unknown field", "      - bogus: 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(head + tc.step)); err == nil {
				t.Fatalf("expected decode error for %q", tc.step)
			}
		})
	}
}

func TestYAMLStatusUnmarshalErrors(t *testing.T) {
	head := "version: 1\nflows:\n  - name: f\n    steps:\n      - request:\n          method: GET\n          path: /\n          expect:\n            status: "
	for _, raw := range []string{"abc\n", "[abc]\n", "{a: 1}\n"} {
		t.Run(strings.TrimSpace(raw), func(t *testing.T) {
			if _, err := Parse([]byte(head + raw)); err == nil {
				t.Fatalf("expected status decode error for %q", raw)
			}
		})
	}
}

func TestAnyToStringConversions(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{"text", "text"},
		{nil, ""},
		{true, "true"},
		{7, "7"},
		{int64(8), "8"},
		{1.5, "1.5"},
		{[]string{"a", "b"}, "[a b]"},
	}
	for _, tc := range cases {
		if got := anyToString(tc.in); got != tc.want {
			t.Fatalf("anyToString(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCompileStepsDefensiveBranches(t *testing.T) {
	b := &builder{}
	if steps := b.compileSteps([]*yamlStep{nil}, false); len(steps) != 0 || len(b.errs) != 0 {
		t.Fatalf("nil step: steps=%d errs=%+v", len(steps), b.errs)
	}
	b2 := &builder{}
	if steps := b2.compileSteps([]*yamlStep{{}}, false); len(steps) != 0 {
		t.Fatalf("empty step produced %d steps", len(steps))
	}
	if len(b2.errs) != 1 || !strings.Contains(b2.errs[0].Message, "unknown step") {
		t.Fatalf("errs = %+v, want unknown step", b2.errs)
	}
}

func TestStepInterfaceSealing(t *testing.T) {
	steps := []Step{&RequestStep{}, &TransactionStep{}, &SleepStep{}, &SetStep{}}
	want := []string{"request", "transaction", "sleep", "set"}
	for i, st := range steps {
		st.step() // the explicit no-op marker keeps Step sealed to this package
		if got := stepKindName(st); got != want[i] {
			t.Fatalf("step[%d] kind = %q, want %q", i, got, want[i])
		}
	}
}

func stepKindName(st Step) string {
	switch st.(type) {
	case *RequestStep:
		return "request"
	case *TransactionStep:
		return "transaction"
	case *SleepStep:
		return "sleep"
	case *SetStep:
		return "set"
	}
	return "unknown"
}
