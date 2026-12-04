package script

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUtilRuntime(t *testing.T) {
	t.Setenv("CRESTLOAD_TEST_VAR", "from-env")
	src := `
def t(ctx):
    c = util.choice(["a", "b"])
    if c != "a" and c != "b":
        fail("choice returned " + str(c))
    n = util.rand_int(5, 5)
    if n != 5:
        fail("rand_int")
    if util.env("CRESTLOAD_TEST_VAR") != "from-env":
        fail("env")
    if util.env("CRESTLOAD_TEST_MISSING_XYZ", "fallback") != "fallback":
        fail("env default")
    if util.now_ms() <= 0:
        fail("now_ms")
    u = util.uuid()
    if len(u) != 36:
        fail("uuid = " + u)
    util.sleep(0)
    ctx.set("uuid", u)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "util.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if got := host.varSnapshot()["uuid"]; len(got) != 36 {
		t.Errorf("uuid var = %q", got)
	}
}

func TestUtilErrors(t *testing.T) {
	cases := []struct {
		name string
		call string
		want string
	}{
		{"rand-order", "util.rand_int(5, 1)", "must be <= b"},
		{"choice-empty", "util.choice([])", "must not be empty"},
		{"choice-type", "util.choice({\"a\": 1})", "must be a list or tuple"},
		{"sleep-negative", "util.sleep(-1)", "seconds must be >= 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `def t(ctx):
    ` + tc.call + `
add_task("t", t)
`
			prog := compileOK(t, src, Options{Filename: "util.star"})
			host := newFakeHost(1)
			vu := newStartedVU(t, prog, host)
			err := iterateErr(t, vu)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestRegistrationPureUtilsAllowed(t *testing.T) {
	src := `
FALLBACK = util.env("CRESTLOAD_TEST_MISSING_ENV_XYZ", "fallback")
N = util.rand_int(10, 10)
T = util.now_ms()
U = util.uuid()

def t(ctx):
    if FALLBACK != "fallback":
        fail("env fallback")
    if N != 10:
        fail("rand")
    if T <= 0:
        fail("now")
    if len(U) != 36:
        fail("uuid")
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "regutil.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
}

func TestWatchdogCancelsRunawayScript(t *testing.T) {
	oldTimeout := watchdogTimeout
	oldSteps := runtimeMaxSteps
	watchdogTimeout = 120 * time.Millisecond
	runtimeMaxSteps = math.MaxUint64
	t.Cleanup(func() {
		watchdogTimeout = oldTimeout
		runtimeMaxSteps = oldSteps
	})

	src := `
def spin(ctx):
    x = 0
    for i in range(1000000000):
        x = x + i
add_task("spin", spin)
`
	prog := compileOK(t, src, Options{Filename: "spin.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)

	began := time.Now()
	err := iterateErr(t, vu)
	elapsed := time.Since(began)
	if elapsed > 5*time.Second {
		t.Fatalf("watchdog took %v to cancel the script", elapsed)
	}
	if !strings.Contains(err.Error(), "watchdog") {
		t.Fatalf("error = %v, want watchdog cancellation", err)
	}
	if len(host.errors()) != 1 {
		t.Fatalf("script errors = %+v, want 1", host.errors())
	}

	// A cancelled operation must not poison the following iteration.
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "watchdog") {
		t.Fatalf("second iteration error = %v, want watchdog cancellation", err)
	}
}

func TestIterateCancellationDuringSleep(t *testing.T) {
	src := `
def t(ctx):
    util.sleep(10)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "sleep.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	began := time.Now()
	err := vu.Iterate(ctx)
	elapsed := time.Since(began)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("sleep was not interrupted, took %v", elapsed)
	}
	if len(host.errors()) != 0 {
		t.Errorf("cancellation must not be recorded as a script error: %+v", host.errors())
	}
}

func TestConcurrentVUs(t *testing.T) {
	src := `
def work(ctx):
    ctx.set("n", str(util.rand_int(1, 100)))
    http.get("/x")
    transaction(ctx, "tx", lambda: http.get("/z"))
    for i in range(2):
        http.get("/y")
add_task("work", work)
`
	prog := compileOK(t, src, Options{Filename: "race.star", BaseURL: "http://example.test"})
	const vus = 8
	const iterations = 100
	hosts := make([]*fakeHost, vus)
	var wg sync.WaitGroup
	errs := make(chan error, vus)
	for i := 0; i < vus; i++ {
		host := newFakeHost(i + 1)
		hosts[i] = host
		vu := prog.NewVU(host)
		wg.Add(1)
		go func(vu *VU, host *fakeHost) {
			defer wg.Done()
			ctx := context.Background()
			if err := vu.Start(ctx); err != nil {
				errs <- err
				return
			}
			for j := 0; j < iterations; j++ {
				if err := vu.Iterate(ctx); err != nil {
					errs <- err
					return
				}
			}
			vu.Stop(ctx)
		}(vu, host)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent VU failed: %v", err)
	}
	for i, host := range hosts {
		if got := host.requestCount(); got != iterations*4 {
			t.Errorf("host %d requests = %d, want %d", i, got, iterations*4)
		}
		if got := len(host.begunTxns()); got != iterations {
			t.Errorf("host %d explicit transactions = %d, want %d", i, got, iterations)
		}
		if got := len(host.autoTxns()); got != 0 {
			t.Errorf("host %d auto transactions = %d, want 0", i, got)
		}
	}
}
