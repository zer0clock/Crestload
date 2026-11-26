package script

import (
	"errors"
	"testing"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

func TestJoinURLBranches(t *testing.T) {
	cases := []struct{ base, path, want string }{
		{"", "/x", "/x"},
		{"", "", ""},
		{"http://b", "", "http://b"},
		{"http://b", "?q=1", "http://b?q=1"},
		{"http://b", "#frag", "http://b#frag"},
		{"http://b/", "/x", "http://b/x"},
		{"http://b", "HTTPS://Other.test/x", "HTTPS://Other.test/x"},
		{"http://b", "https://other.test/x", "https://other.test/x"},
	}
	for _, tc := range cases {
		if got := joinURL(tc.base, tc.path); got != tc.want {
			t.Fatalf("joinURL(%q,%q) = %q, want %q", tc.base, tc.path, got, tc.want)
		}
	}
}

func TestScriptErrorFormatting(t *testing.T) {
	cases := []struct {
		err  *scriptError
		want string
	}{
		{&scriptError{msg: "plain"}, "plain"},
		{&scriptError{file: "f.star", msg: "plain"}, "f.star: plain"},
		{&scriptError{file: "f.star", line: 4, msg: "boom"}, "f.star:4: boom"},
		{&scriptError{file: "f.star", line: 4, col: 7, msg: "boom"}, "f.star:4:7: boom"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Fatalf("Error = %q, want %q", got, tc.want)
		}
	}
	cause := errors.New("cause")
	withCause := &scriptError{file: "f", msg: "m", cause: cause}
	if !errors.Is(withCause, cause) {
		t.Fatal("Unwrap did not expose the cause")
	}
}

func TestFormatScriptErrorPaths(t *testing.T) {
	if err := formatScriptError("default.star", nil); err != nil {
		t.Fatalf("nil error = %v", err)
	}
	existing := &scriptError{file: "own.star", line: 2, msg: "already formatted"}
	if got := formatScriptError("default.star", existing); got != existing {
		t.Fatalf("existing script error = %v, want passthrough", got)
	}
	plain := formatScriptError("default.star", errors.New("plain boom"))
	se, ok := plain.(*scriptError)
	if !ok {
		t.Fatalf("plain error = %T, want *scriptError", plain)
	}
	if se.file != "default.star" || se.msg != "plain boom" || se.line != 0 || se.col != 0 {
		t.Fatalf("plain script error = %+v", se)
	}

	file := "syn.star"
	syntaxErr := &syntax.Error{Pos: syntax.MakePosition(&file, 4, 2), Msg: "syntax boom"}
	formatScriptError("default.star", syntaxErr)
	file2, line, col, msg := errorPosition(syntaxErr)
	if file2 != "syn.star" || line != 4 || col != 2 || msg != "syntax boom" {
		t.Fatalf("syntax position = %q %d %d %q", file2, line, col, msg)
	}

	evalErr := &starlark.EvalError{Msg: "eval boom"}
	file3, line3, col3, msg3 := errorPosition(evalErr)
	if file3 != "" || line3 != 0 || col3 != 0 || msg3 != "eval boom" {
		t.Fatalf("eval position = %q %d %d %q", file3, line3, col3, msg3)
	}
	file4, line4, col4, msg4 := errorPosition(errors.New("generic boom"))
	if file4 != "" || line4 != 0 || col4 != 0 || msg4 != "generic boom" {
		t.Fatalf("generic position = %q %d %d %q", file4, line4, col4, msg4)
	}
}

func TestValidationErrorsFallback(t *testing.T) {
	plain := validationErrors(errors.New("plain failure"))
	if len(plain) != 1 || plain[0].Message != "plain failure" || plain[0].Line != 0 {
		t.Fatalf("plain validation errors = %+v", plain)
	}
	positioned := validationErrors(&scriptError{line: 3, col: 5, msg: "positioned"})
	if len(positioned) != 1 || positioned[0].Line != 3 || positioned[0].Column != 5 || positioned[0].Message != "positioned" {
		t.Fatalf("script validation errors = %+v", positioned)
	}
}
