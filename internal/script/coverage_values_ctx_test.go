package script

import (
	"strings"
	"testing"

	"go.starlark.net/starlark"
)

func newCoverageVU(t *testing.T, host *fakeHost) *VU {
	t.Helper()
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{Filename: "ctx.star"})
	return prog.NewVU(host)
}

func TestCtxValueStarlarkInterface(t *testing.T) {
	vu := newCoverageVU(t, newFakeHost(7))
	vu.iteration = 3
	cv := newCtxValue(vu)
	if got := cv.String(); !strings.Contains(got, "vu=7") || !strings.Contains(got, "iteration=3") {
		t.Fatalf("String = %q", got)
	}
	if cv.Type() != "ctx" {
		t.Fatalf("Type = %q", cv.Type())
	}
	cv.Freeze()
	if cv.Truth() != starlark.True {
		t.Fatalf("Truth = %v", cv.Truth())
	}
	if _, err := cv.Hash(); err == nil || !strings.Contains(err.Error(), "unhashable") {
		t.Fatalf("Hash error = %v", err)
	}
	if names := cv.AttrNames(); len(names) != 6 {
		t.Fatalf("AttrNames = %v", names)
	}
	if v, err := cv.Attr("unknown"); err != nil || v != nil {
		t.Fatalf("unknown Attr = %v/%v", v, err)
	}
	for _, attr := range []string{"vu_id", "iteration", "vars", "get", "set", "unset"} {
		v, err := cv.Attr(attr)
		if err != nil || v == nil {
			t.Fatalf("Attr(%q) = %v/%v", attr, v, err)
		}
	}
}

func TestCtxGetBranches(t *testing.T) {
	vu := newCoverageVU(t, newFakeHost(1))
	cv := newCtxValue(vu)
	vu.varsSet("token", "abc")
	if _, err := cv.get(nil, nil, nil, nil); err == nil {
		t.Fatal("get without key accepted")
	}
	if _, err := cv.get(nil, nil, starlark.Tuple{starlark.MakeInt(1)}, nil); err == nil || !strings.Contains(err.Error(), "want string") {
		t.Fatalf("get key type error = %v", err)
	}
	if v, err := cv.get(nil, nil, starlark.Tuple{starlark.String("token")}, nil); err != nil || v != starlark.String("abc") {
		t.Fatalf("get token = %v/%v", v, err)
	}
	if v, err := cv.get(nil, nil, starlark.Tuple{starlark.String("missing")}, nil); err != nil || v != starlark.None {
		t.Fatalf("get missing = %v/%v", v, err)
	}
	if v, err := cv.get(nil, nil, starlark.Tuple{starlark.String("missing"), starlark.MakeInt(42)}, nil); err != nil || v != starlark.MakeInt(42) {
		t.Fatalf("get default = %v/%v", v, err)
	}
}

func TestCtxSetBranches(t *testing.T) {
	vu := newCoverageVU(t, newFakeHost(1))
	cv := newCtxValue(vu)
	if _, err := cv.set(nil, nil, nil, nil); err == nil {
		t.Fatal("set without arguments accepted")
	}
	if _, err := cv.set(nil, nil, starlark.Tuple{starlark.MakeInt(1), starlark.String("x")}, nil); err == nil || !strings.Contains(err.Error(), "want string") {
		t.Fatalf("set key type error = %v", err)
	}
	if _, err := cv.set(nil, nil, starlark.Tuple{starlark.String(""), starlark.String("x")}, nil); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Fatalf("set empty key error = %v", err)
	}
	cases := []struct {
		key  string
		val  starlark.Value
		want string
	}{
		{"num", starlark.MakeInt(9), "9"},
		{"ratio", starlark.Float(1.5), "1.5"},
		{"yes", starlark.True, "true"},
		{"no", starlark.False, "false"},
	}
	for _, tc := range cases {
		if _, err := cv.set(nil, nil, starlark.Tuple{starlark.String(tc.key), tc.val}, nil); err != nil {
			t.Fatalf("set %s: %v", tc.key, err)
		}
		if got := vu.vars()[tc.key]; got != tc.want {
			t.Fatalf("set %s = %q, want %q", tc.key, got, tc.want)
		}
	}
	if _, err := cv.set(nil, nil, starlark.Tuple{starlark.String("bad"), starlark.NewList(nil)}, nil); err == nil || !strings.Contains(err.Error(), "cannot store list") {
		t.Fatalf("rich value error = %v", err)
	}
}

func TestCtxUnsetBranches(t *testing.T) {
	vu := newCoverageVU(t, newFakeHost(1))
	cv := newCtxValue(vu)
	if _, err := cv.unset(nil, nil, nil, nil); err == nil {
		t.Fatal("unset without key accepted")
	}
	if _, err := cv.unset(nil, nil, starlark.Tuple{starlark.MakeInt(1)}, nil); err == nil || !strings.Contains(err.Error(), "want string") {
		t.Fatalf("unset key type error = %v", err)
	}
	vu.varsSet("token", "abc")
	if v, err := cv.unset(nil, nil, starlark.Tuple{starlark.String("token")}, nil); err != nil || v != starlark.True {
		t.Fatalf("unset = %v/%v", v, err)
	}
	if v, err := cv.unset(nil, nil, starlark.Tuple{starlark.String("token")}, nil); err != nil || v != starlark.False {
		t.Fatalf("second unset = %v/%v", v, err)
	}
}

func TestNamespaceValues(t *testing.T) {
	if got := httpNamespaceValue.String(); got != "<http>" {
		t.Fatalf("http String = %q", got)
	}
	if httpNamespaceValue.Type() != "http" {
		t.Fatalf("http Type = %q", httpNamespaceValue.Type())
	}
	httpNamespaceValue.Freeze()
	if httpNamespaceValue.Truth() != starlark.True {
		t.Fatalf("http Truth = %v", httpNamespaceValue.Truth())
	}
	if _, err := httpNamespaceValue.Hash(); err == nil || !strings.Contains(err.Error(), "unhashable") {
		t.Fatalf("http Hash error = %v", err)
	}
	if names := httpNamespaceValue.AttrNames(); len(names) != 6 {
		t.Fatalf("http AttrNames = %v", names)
	}
	for _, attr := range []string{"get", "post", "put", "patch", "delete", "request"} {
		if v, err := httpNamespaceValue.Attr(attr); err != nil || v == nil {
			t.Fatalf("http Attr(%q) = %v/%v", attr, v, err)
		}
	}
	if v, err := httpNamespaceValue.Attr("missing"); err != nil || v != nil {
		t.Fatalf("http unknown Attr = %v/%v", v, err)
	}

	if got := utilNamespaceValue.String(); got != "<util>" {
		t.Fatalf("util String = %q", got)
	}
	if utilNamespaceValue.Type() != "util" {
		t.Fatalf("util Type = %q", utilNamespaceValue.Type())
	}
	utilNamespaceValue.Freeze()
	if utilNamespaceValue.Truth() != starlark.True {
		t.Fatalf("util Truth = %v", utilNamespaceValue.Truth())
	}
	if _, err := utilNamespaceValue.Hash(); err == nil || !strings.Contains(err.Error(), "unhashable") {
		t.Fatalf("util Hash error = %v", err)
	}
	if names := utilNamespaceValue.AttrNames(); len(names) != 6 {
		t.Fatalf("util AttrNames = %v", names)
	}
	for _, attr := range []string{"sleep", "rand_int", "choice", "uuid", "now_ms", "env"} {
		if v, err := utilNamespaceValue.Attr(attr); err != nil || v == nil {
			t.Fatalf("util Attr(%q) = %v/%v", attr, v, err)
		}
	}
	if v, err := utilNamespaceValue.Attr("missing"); err != nil || v != nil {
		t.Fatalf("util unknown Attr = %v/%v", v, err)
	}
}
