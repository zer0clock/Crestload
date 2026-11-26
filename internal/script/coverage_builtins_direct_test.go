package script

import (
	"errors"
	"strings"
	"testing"

	"go.starlark.net/starlark"
)

func coverageProg(t *testing.T) (*Program, *VU, *VU) {
	t.Helper()
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{Filename: "direct.star"})
	return prog, prog.NewVU(newFakeHost(1)), prog.NewVU(newFakeHost(2))
}

func TestPopOptionalCtxBranches(t *testing.T) {
	_, vuA, vuB := coverageProg(t)
	rest, err := popOptionalCtx(vuA, nil, "http.get")
	if err != nil || len(rest) != 0 {
		t.Fatalf("empty args = %v/%v", rest, err)
	}
	args := starlark.Tuple{starlark.String("path")}
	rest, err = popOptionalCtx(vuA, args, "http.get")
	if err != nil || len(rest) != 1 || rest[0] != starlark.String("path") {
		t.Fatalf("non-ctx first arg = %v/%v", rest, err)
	}
	withCtx := starlark.Tuple{newCtxValue(vuA), starlark.String("/x")}
	rest, err = popOptionalCtx(vuA, withCtx, "http.get")
	if err != nil || len(rest) != 1 || rest[0] != starlark.String("/x") {
		t.Fatalf("matching ctx = %v/%v", rest, err)
	}
	if _, err := popOptionalCtx(vuA, starlark.Tuple{newCtxValue(vuB)}, "http.get"); err == nil || !strings.Contains(err.Error(), "different VU") {
		t.Fatalf("foreign ctx error = %v", err)
	}
}

func TestHTTPBuiltinsForeignContext(t *testing.T) {
	_, vuA, vuB := coverageProg(t)
	if _, err := builtinHTTP(vuA, "http.get", "GET", starlark.Tuple{newCtxValue(vuB), starlark.String("/x")}, nil); err == nil || !strings.Contains(err.Error(), "different VU") {
		t.Fatalf("builtinHTTP foreign ctx error = %v", err)
	}
	if _, err := builtinHTTPRequest(vuA.thread, nil, starlark.Tuple{newCtxValue(vuB), starlark.String("GET"), starlark.String("/x")}, nil); err == nil || !strings.Contains(err.Error(), "different VU") {
		t.Fatalf("builtinHTTPRequest foreign ctx error = %v", err)
	}
	if _, err := builtinHTTPRequest(vuA.thread, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "http.request") {
		t.Fatalf("builtinHTTPRequest missing args error = %v", err)
	}
	if _, err := builtinHTTPRequest(vuA.thread, nil, starlark.Tuple{starlark.MakeInt(1), starlark.String("/x")}, nil); err == nil || !strings.Contains(err.Error(), "method") {
		t.Fatalf("builtinHTTPRequest method type error = %v", err)
	}
	regThread := &starlark.Thread{Name: "register"}
	if _, err := builtinHTTPRequest(regThread, nil, starlark.Tuple{starlark.String("GET"), starlark.String("/x")}, nil); err == nil || !strings.Contains(err.Error(), "not allowed during registration") {
		t.Fatalf("registration error = %v", err)
	}
}

func TestTransactionBuiltinForeignContext(t *testing.T) {
	prog, vuA, vuB := coverageProg(t)
	_, err := builtinTransaction(vuA.thread, nil, starlark.Tuple{
		newCtxValue(vuB), starlark.String("t"), prog.tasks[0].fn,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "different VU") {
		t.Fatalf("transaction foreign ctx error = %v", err)
	}
}

func TestUtilRandomSourceUnavailable(t *testing.T) {
	thread := &starlark.Thread{}
	if _, err := builtinUtilRandInt(thread, nil, starlark.Tuple{starlark.MakeInt(1), starlark.MakeInt(2)}, nil); err == nil || !strings.Contains(err.Error(), "random source unavailable") {
		t.Fatalf("rand_int error = %v", err)
	}
	if _, err := builtinUtilChoice(thread, nil, starlark.Tuple{starlark.NewList(nil)}, nil); err == nil || !strings.Contains(err.Error(), "random source unavailable") {
		t.Fatalf("choice error = %v", err)
	}
}

func TestUtilUUIDEntropyFailure(t *testing.T) {
	old := cryptoRandRead
	cryptoRandRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { cryptoRandRead = old })
	if _, err := builtinUtilUUID(nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "entropy unavailable") {
		t.Fatalf("uuid error = %v", err)
	}
}

func TestThreadStateRandFromVU(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{})
	vu := prog.NewVU(newFakeHost(1))
	st := &threadState{vu: vu}
	if rng := st.rand(); rng != vu.rng {
		t.Fatalf("threadState vu rand = %v, want %v", rng, vu.rng)
	}
}
