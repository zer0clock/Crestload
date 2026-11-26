package script

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"go.starlark.net/starlark"
)

func runScriptCall(t *testing.T, call string) (*fakeHost, error) {
	t.Helper()
	src := "def t(ctx):\n    " + call + "\nadd_task(\"t\", t)\n"
	prog := compileOK(t, src, Options{Filename: "builtin.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := vu.Iterate(t.Context())
	if err == nil {
		t.Fatalf("%s: expected error", call)
	}
	return host, err
}

func TestBuiltinArgumentErrors(t *testing.T) {
	cases := []struct {
		name string
		call string
		want string
	}{
		{"http-missing-path", "http.get()", "http.get"},
		{"http-request-missing-path", "http.request(ctx, \"GET\")", "http.request"},
		{"http-path-type", "http.get(1)", "path"},
		{"http-name-type", "http.get(\"/x\", name=1)", "name"},
		{"http-timeout-type", "http.get(\"/x\", timeout_ms=\"x\")", "timeout_ms"},
		{"transaction-missing-fn", "transaction(ctx, \"t\")", "transaction"},
		{"transaction-continue-type", "transaction(ctx, \"t\", lambda: None, continue_on_error=1)", "continue_on_error"},
		{"sleep-missing-args", "util.sleep()", "util.sleep"},
		{"rand-int-missing-args", "util.rand_int()", "util.rand_int"},
		{"rand-int-a-type", "util.rand_int(\"x\", 1)", "a:"},
		{"rand-int-b-type", "util.rand_int(1, \"x\")", "b:"},
		{"choice-missing-args", "util.choice()", "util.choice"},
		{"uuid-extra-arg", "util.uuid(1)", "util.uuid"},
		{"now-ms-extra-arg", "util.now_ms(1)", "util.now_ms"},
		{"env-missing-args", "util.env()", "util.env"},
		{"env-name-type", "util.env(1)", "name"},
		{"env-empty-name", "util.env(\"\")", "must not be empty"},
		{"rand-int-range-large", "util.rand_int(-9223372036854775808, 9223372036854775807)", "too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, err := runScriptCall(t, tc.call)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
			if len(host.errors()) != 1 {
				t.Fatalf("script errors = %+v, want 1", host.errors())
			}
		})
	}
}

func TestTransactionWithoutHost(t *testing.T) {
	src := "def t(ctx):\n    transaction(ctx, \"t\", lambda: None)\nadd_task(\"t\", t)\n"
	prog := compileOK(t, src, Options{Filename: "nohost.star"})
	vu := prog.NewVU(nil)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer vu.Stop(t.Context())
	err := vu.Iterate(t.Context())
	if err == nil || !strings.Contains(err.Error(), "no exec.Host available") {
		t.Fatalf("Iterate error = %v", err)
	}
}

func TestUtilSleepTimerReturn(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{})
	vu := prog.NewVU(newFakeHost(1))
	vu.ctx = context.Background()
	val, err := builtinUtilSleep(vu.thread, nil, starlark.Tuple{starlark.Float(0.002)}, nil)
	if err != nil || val != starlark.None {
		t.Fatalf("util.sleep timer path = %v/%v", val, err)
	}
}

func TestUtilSleepZeroWithCanceledContext(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{})
	vu := prog.NewVU(newFakeHost(1))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	vu.ctx = ctx
	_, err := builtinUtilSleep(vu.thread, nil, starlark.Tuple{starlark.MakeInt(0)}, nil)
	if err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("util.sleep(0) error = %v", err)
	}
}

func TestUtilSleepWatchdogCancellation(t *testing.T) {
	oldTimeout := watchdogTimeout
	watchdogTimeout = 50 * time.Millisecond
	t.Cleanup(func() { watchdogTimeout = oldTimeout })

	src := "def t(ctx):\n    util.sleep(10)\nadd_task(\"t\", t)\n"
	prog := compileOK(t, src, Options{Filename: "sleep.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := iterateErr(t, vu)
	if !strings.Contains(err.Error(), "cancelled: script operation exceeded") {
		t.Fatalf("watchdog sleep error = %v", err)
	}
}

func TestUtilRandIntSpanBoundaries(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    pass\nadd_task(\"t\", t)\n", Options{})
	vu := prog.NewVU(newFakeHost(1))
	if val, err := builtinUtilRandInt(vu.thread, nil, starlark.Tuple{starlark.MakeInt(5), starlark.MakeInt(5)}, nil); err != nil || val.String() != "5" {
		t.Fatalf("util.rand_int(5,5) = %v/%v", val, err)
	}
	if _, err := builtinUtilRandInt(vu.thread, nil, starlark.Tuple{starlark.MakeInt64(math.MinInt64), starlark.MakeInt64(math.MaxInt64)}, nil); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("huge range error = %v", err)
	}
}
