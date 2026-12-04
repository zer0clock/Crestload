package script

import (
	"context"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func iterateErr(t *testing.T, vu *VU) error {
	t.Helper()
	err := vu.Iterate(t.Context())
	if err == nil {
		t.Fatal("expected Iterate to fail")
	}
	return err
}

func TestAutoTransactionOutcomes(t *testing.T) {
	src := `
def alpha(ctx):
    http.get("/alpha")
add_task("alpha", alpha)
`
	cases := []struct {
		name    string
		handler func(*exec.HTTPRequest) *exec.HTTPResponse
		want    model.Outcome
	}{
		{"success", func(*exec.HTTPRequest) *exec.HTTPResponse { return jsonResponse(200, "{}") }, model.OutcomeSuccess},
		{"target-error", func(*exec.HTTPRequest) *exec.HTTPResponse { return failedResponse(400) }, model.OutcomeTargetError},
		{"generator-error", func(*exec.HTTPRequest) *exec.HTTPResponse { return generatorErrResponse() }, model.OutcomeGeneratorError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prog := compileOK(t, src, Options{Filename: "auto.star", BaseURL: "http://example.test"})
			host := newFakeHost(1)
			host.handler = tc.handler
			vu := newStartedVU(t, prog, host)
			if err := vu.Iterate(t.Context()); err != nil {
				t.Fatalf("Iterate: %v", err)
			}
			autos := host.autoTxns()
			if len(autos) != 1 {
				t.Fatalf("auto transactions = %+v, want 1", autos)
			}
			if autos[0].name != "alpha" {
				t.Errorf("auto name = %q, want alpha", autos[0].name)
			}
			if autos[0].outcome != tc.want {
				t.Errorf("auto outcome = %q, want %q", autos[0].outcome, tc.want)
			}
			if autos[0].started.IsZero() {
				t.Errorf("auto transaction start time was not recorded")
			}
			if len(host.endedTxns()) != 0 {
				t.Errorf("no explicit transaction should have started")
			}
		})
	}
}

func TestAutoTransactionOnScriptFailure(t *testing.T) {
	src := `
def alpha(ctx):
    fail("boom")
add_task("alpha", alpha)
`
	prog := compileOK(t, src, Options{Filename: "auto.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := iterateErr(t, vu)
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("unexpected error: %v", err)
	}
	autos := host.autoTxns()
	if len(autos) != 1 || autos[0].outcome != model.OutcomeGeneratorError {
		t.Fatalf("auto transactions = %+v, want generator_error", autos)
	}
}

func TestWeightedTaskSelection(t *testing.T) {
	src := `
def heavy(ctx):
    http.get("/heavy")
def light(ctx):
    http.get("/light")
add_task("heavy", heavy, weight=3)
add_task("light", light, weight=1)
`
	prog := compileOK(t, src, Options{Filename: "weight.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	const iterations = 4000
	for i := 0; i < iterations; i++ {
		if err := vu.Iterate(t.Context()); err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
	}
	heavy, light := 0, 0
	for _, u := range host.urls() {
		switch u {
		case "http://example.test/heavy":
			heavy++
		case "http://example.test/light":
			light++
		}
	}
	if heavy+light != iterations {
		t.Fatalf("recorded %d requests, want %d", heavy+light, iterations)
	}
	// Expected 3:1; allow generous tolerance for a random walk.
	if heavy < 2600 || heavy > 3400 {
		t.Errorf("heavy selections = %d, want ~3000", heavy)
	}
	if light < 600 || light > 1400 {
		t.Errorf("light selections = %d, want ~1000", light)
	}
}

func TestThinkTimeWait(t *testing.T) {
	// Run the slow task directly via a dedicated program.
	slowSrc := "def slow(ctx):\n    http.get(\"/slow\")\nadd_task(\"slow\", slow, wait_min=0.02, wait_max=0.02)\n"
	slowProg := compileOK(t, slowSrc, Options{Filename: "wait.star", BaseURL: "http://example.test"})
	slowHost := newFakeHost(1)
	slowVU := newStartedVU(t, slowProg, slowHost)
	for i := 0; i < 2; i++ {
		began := time.Now()
		if err := slowVU.Iterate(t.Context()); err != nil {
			t.Fatalf("slow iteration: %v", err)
		}
		if elapsed := time.Since(began); elapsed < 15*time.Millisecond {
			t.Errorf("iteration %d took %v, want at least the 20ms wait", i, elapsed)
		}
	}

	// Zero wait must not add a delay.
	fastSrc := "def fast(ctx):\n    http.get(\"/fast\")\nadd_task(\"fast\", fast)\n"
	fastProg := compileOK(t, fastSrc, Options{Filename: "wait.star", BaseURL: "http://example.test"})
	fastHost := newFakeHost(1)
	fastVU := newStartedVU(t, fastProg, fastHost)
	began := time.Now()
	for i := 0; i < 5; i++ {
		if err := fastVU.Iterate(t.Context()); err != nil {
			t.Fatalf("fast iteration: %v", err)
		}
	}
	if elapsed := time.Since(began); elapsed > 500*time.Millisecond {
		t.Errorf("five no-wait iterations took %v", elapsed)
	}
}

func TestCtxVars(t *testing.T) {
	src := `
def t(ctx):
    if ctx.iteration != 1:
        fail("iteration = " + str(ctx.iteration))
    if ctx.vu_id != 7:
        fail("vu_id = " + str(ctx.vu_id))
    ctx.set("token", "abc")
    ctx.set("count", 42)
    ctx.set("ratio", 1.5)
    ctx.set("flag", True)
    if ctx.get("token") != "abc":
        fail("get token")
    if ctx.get("missing", "fallback") != "fallback":
        fail("get default")
    if ctx.get("missing") != None:
        fail("get missing should be None")
    v = ctx.vars
    if type(v) != "dict":
        fail("vars type = " + type(v))
    if v["token"] != "abc":
        fail("vars token")
    if not ctx.unset("count"):
        fail("unset should return True")
    if ctx.unset("count"):
        fail("second unset should return False")
    ctx.set("gone", "x")
    ctx.set("gone", None)
    if ctx.get("gone") != None:
        fail("set None should unset")
    ctx.set("token", "def")
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "ctx.star"})
	host := newFakeHost(7)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	vars := host.varSnapshot()
	if vars["token"] != "def" {
		t.Errorf("token = %q", vars["token"])
	}
	if vars["ratio"] != "1.5" {
		t.Errorf("ratio = %q", vars["ratio"])
	}
	if vars["flag"] != "true" {
		t.Errorf("flag = %q", vars["flag"])
	}
	if _, ok := vars["count"]; ok {
		t.Errorf("count should have been unset")
	}
	if _, ok := vars["gone"]; ok {
		t.Errorf("gone should have been unset")
	}
}

func TestCtxSetRejectsRichValues(t *testing.T) {
	src := `
def t(ctx):
    ctx.set("bad", [1, 2])
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "ctx.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := iterateErr(t, vu)
	if !strings.Contains(err.Error(), "cannot store list") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStartStopHooks(t *testing.T) {
	src := `
def start(ctx):
    http.get("/start")
def stop(ctx):
    http.get("/stop")
def task(ctx):
    http.get("/task")
add_task("task", task)
add_vu_start(start)
add_vu_stop(stop)
`
	prog := compileOK(t, src, Options{Filename: "hooks.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := prog.NewVU(host)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	vu.Stop(t.Context())
	got := host.urls()
	want := []string{
		"http://example.test/start",
		"http://example.test/task",
		"http://example.test/stop",
	}
	if len(got) != len(want) {
		t.Fatalf("urls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("urls = %v, want %v", got, want)
		}
	}
}

func TestStopHookErrorRecorded(t *testing.T) {
	src := `
def stop(ctx):
    fail("stop boom")
def task(ctx):
    http.get("/task")
add_task("task", task)
add_vu_stop(stop)
`
	prog := compileOK(t, src, Options{Filename: "hooks.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := prog.NewVU(host)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	vu.Stop(t.Context()) // must not panic
	errs := host.errors()
	if len(errs) != 1 || !strings.Contains(errs[0].err.Error(), "stop boom") {
		t.Fatalf("script errors = %+v", errs)
	}
}

func TestStopHookRunsWithCancelledContext(t *testing.T) {
	src := `
def stop(ctx):
    http.get("/stop")
def task(ctx):
    http.get("/task")
add_task("task", task)
add_vu_stop(stop)
`
	prog := compileOK(t, src, Options{Filename: "hooks.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := prog.NewVU(host)
	ctx, cancel := context.WithCancel(context.Background())
	if err := vu.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	cancel()
	vu.Stop(ctx)
	got := host.urls()
	if len(got) != 1 || got[0] != "http://example.test/stop" {
		t.Fatalf("vu_stop did not run with the grace context: %v", got)
	}
}

func TestFailReportsScriptErrorWithPosition(t *testing.T) {
	src := `
def t(ctx):
    fail("boom")
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "fail.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := iterateErr(t, vu)
	if !strings.Contains(err.Error(), "fail.star:3:") {
		t.Fatalf("error lacks file:line: %v", err)
	}
	if !strings.Contains(err.Error(), "fail: boom") {
		t.Fatalf("error lacks message: %v", err)
	}
	errs := host.errors()
	if len(errs) != 1 {
		t.Fatalf("script errors = %+v, want 1", errs)
	}
	if errs[0].class != "script" {
		t.Errorf("error class = %q, want script", errs[0].class)
	}
}

func TestPrintGoesToHostLog(t *testing.T) {
	src := `
def t(ctx):
    print("hello", 42)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "print.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	logs := host.logLines()
	if len(logs) != 1 || logs[0] != "hello 42" {
		t.Fatalf("logs = %v, want [hello 42]", logs)
	}
}

func TestAddTaskInsideVURejected(t *testing.T) {
	src := `
def t(ctx):
    add_task("inner", lambda: None)
add_task("t", t)
`
	prog := compileOK(t, src, Options{Filename: "reg.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	err := iterateErr(t, vu)
	if !strings.Contains(err.Error(), "only allowed during registration") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(host.errors()) != 1 {
		t.Fatalf("script error not recorded")
	}
}

func TestVULifecycle(t *testing.T) {
	prog := compileOK(t, "def t(ctx):\n    http.get(\"/x\")\nadd_task(\"t\", t)\n", Options{Filename: "life.star", BaseURL: "http://example.test"})
	vu := prog.NewVU(newFakeHost(1))
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "before Start") {
		t.Fatalf("Iterate before Start error = %v", err)
	}
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := vu.Start(t.Context()); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Fatalf("double Start error = %v", err)
	}
	vu.Stop(t.Context())
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "already stopped") {
		t.Fatalf("Iterate after Stop error = %v", err)
	}
}

func TestZeroArgAndLambdaTasks(t *testing.T) {
	src := `
def ping():
    http.get("/ping")
add_task("ping", ping)
add_task("lambda", lambda: http.get("/lambda"))
`
	prog := compileOK(t, src, Options{Filename: "args.star", BaseURL: "http://example.test"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	for i := 0; i < 10; i++ {
		if err := vu.Iterate(t.Context()); err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
	}
	if host.requestCount() != 10 {
		t.Fatalf("requests = %d, want 10", host.requestCount())
	}
}
