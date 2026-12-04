package script

import (
	"strings"
	"testing"

	"crestload/internal/model"
)

func compileOK(t *testing.T, src string, opts Options) *Program {
	t.Helper()
	prog, err := Compile(src, opts)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	return prog
}

func newStartedVU(t *testing.T, prog *Program, host *fakeHost) *VU {
	t.Helper()
	vu := prog.NewVU(host)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	t.Cleanup(func() { vu.Stop(t.Context()) })
	return vu
}

func TestCompileRegistersTasksInOrder(t *testing.T) {
	src := `
def login(ctx):
    pass

def browse(ctx):
    pass

def logout():
    pass

add_task("login", login, weight=2, wait_min=1, wait_max=2.5)
add_task("browse", browse, weight=3, wait_min=0.5, wait_max=1.5)
add_task("logout", logout)
add_vu_start(login)
add_vu_stop(logout)
`
	prog := compileOK(t, src, Options{Filename: "login.star"})
	tasks := prog.Tasks()
	if len(tasks) != 3 {
		t.Fatalf("got %d tasks, want 3", len(tasks))
	}
	want := []Task{
		{Name: "login", Weight: 2, WaitMinMS: 1000, WaitMaxMS: 2500},
		{Name: "browse", Weight: 3, WaitMinMS: 500, WaitMaxMS: 1500},
		{Name: "logout", Weight: 1, WaitMinMS: 0, WaitMaxMS: 0},
	}
	for i := range want {
		if tasks[i] != want[i] {
			t.Errorf("task[%d] = %+v, want %+v", i, tasks[i], want[i])
		}
	}
}

func TestCompileSyntaxErrorHasPosition(t *testing.T) {
	src := "def ok():\n    pass\n\ndef broken(:\n    pass\n"
	_, err := Compile(src, Options{Filename: "broken.star"})
	if err == nil {
		t.Fatal("expected a syntax error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "broken.star:4:") {
		t.Fatalf("error %q does not carry file:line position", msg)
	}

	res := Validate(src, Options{Filename: "broken.star"})
	if res.Valid {
		t.Fatal("Validate reported invalid source as valid")
	}
	if len(res.Errors) == 0 || res.Errors[0].Line != 4 {
		t.Fatalf("Validate errors = %+v, want line 4", res.Errors)
	}
	if res.Type != model.ScriptTypeStarlark {
		t.Fatalf("type = %q, want starlark", res.Type)
	}
}

func TestCompileRuntimeErrorDuringRegistrationHasPosition(t *testing.T) {
	src := "x = 1\n\nadd_task(\"t\", lambda ctx: None)\nfail(\"nope\")\n"
	_, err := Compile(src, Options{Filename: "reg.star"})
	if err == nil {
		t.Fatal("expected registration error")
	}
	if !strings.Contains(err.Error(), "reg.star:4:") || !strings.Contains(err.Error(), "fail: nope") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCompileRejectsHostBuiltinsDuringRegistration(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"http", "http.get(\"/x\")\n", "not allowed during registration"},
		{"sleep", "util.sleep(1)\n", "not allowed during registration"},
		{"transaction", "transaction(\"t\", lambda: None)\n", "not allowed during registration"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile(tc.src, Options{Filename: "reg.star"})
			if err == nil {
				t.Fatalf("expected error for %q", tc.src)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "reg.star:1:") {
				t.Fatalf("error %q does not carry a line number", err)
			}
		})
	}
}

func TestCompileRejectsBadRegistrations(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"no-tasks", "x = 1\n", "no tasks registered"},
		{"duplicate", "def f(ctx):\n    pass\nadd_task(\"a\", f)\nadd_task(\"a\", f)\n", "duplicate task name"},
		{"empty-name", "def f(ctx):\n    pass\nadd_task(\"\", f)\n", "must not be empty"},
		{"bad-fn", "add_task(\"a\", 42)\n", "fn must be a function"},
		{"neg-weight", "def f(ctx):\n    pass\nadd_task(\"a\", f, weight=-1)\n", "weight must be between"},
		{"wait-order", "def f(ctx):\n    pass\nadd_task(\"a\", f, wait_min=2, wait_max=1)\n", "wait_max"},
		{"zero-weight", "def f(ctx):\n    pass\nadd_task(\"a\", f, weight=0)\n", "total task weight must be positive"},
		{"two-starts", "def f(ctx):\n    pass\nadd_vu_start(f)\nadd_vu_start(f)\n", "already registered"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile(tc.src, Options{Filename: "bad.star"})
			if err == nil {
				t.Fatalf("expected error for %q", tc.src)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestCompileRejectsLoadAndTopLevelControlFlow(t *testing.T) {
	for _, src := range []string{
		"load(\"other.star\", \"x\")\n",
		"for i in [1]:\n    pass\n",
		"while True:\n    pass\n",
	} {
		_, err := Compile(src, Options{Filename: "limit.star"})
		if err == nil {
			t.Fatalf("expected %q to be rejected", src)
		}
	}
}

func TestCompileRegistrationStepLimit(t *testing.T) {
	// The comprehension is the only place the interpreter can burn steps in
	// the registration phase (top-level loops are rejected by resolver options).
	src := "xs = [i for i in range(100000)]\n\ndef f(ctx):\n    pass\n\nadd_task(\"f\", f)\n"
	_, err := Compile(src, Options{Filename: "steps.star", MaxValidationSteps: 500})
	if err == nil {
		t.Fatal("expected step limit error")
	}
	if !strings.Contains(err.Error(), "too many steps") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "steps.star:1:") {
		t.Fatalf("error does not carry a position: %v", err)
	}
}

func TestValidateValidScript(t *testing.T) {
	src := `

def flow(ctx):
    print("registering", ctx)
    http.get("/a")
    http.post("/b", body="x")
    http.request(ctx, "PUT", "/c")

def flow2(ctx):
    pass

print("hello from registration")
add_task("flow", flow, weight=2, wait_min=1, wait_max=2)
add_task("flow2", flow2, weight=1)
`
	res := Validate(src, Options{Filename: "v.star"})
	if !res.Valid {
		t.Fatalf("expected valid, got errors %+v", res.Errors)
	}
	if res.Type != model.ScriptTypeStarlark {
		t.Fatalf("type = %q", res.Type)
	}
	if res.Summary.Tasks != 2 {
		t.Fatalf("tasks = %d, want 2", res.Summary.Tasks)
	}
	if res.Summary.Requests != 3 {
		t.Fatalf("requests = %d, want 3", res.Summary.Requests)
	}
	if res.Summary.Transactions != 0 {
		t.Fatalf("transactions = %d, want 0", res.Summary.Transactions)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "hello from registration") {
		t.Fatalf("warnings = %+v, want registration print", res.Warnings)
	}
}

func TestValidateInvalidScriptNoNetwork(t *testing.T) {
	// Registration is validated without any host: a top-level HTTP call must be
	// reported as an error instead of contacting the network.
	src := "http.get(\"http://127.0.0.1:1/never\")\n\ndef f(ctx):\n    pass\n\nadd_task(\"f\", f)\n"
	res := Validate(src, Options{Filename: "net.star"})
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	if len(res.Errors) == 0 || res.Errors[0].Line != 1 {
		t.Fatalf("errors = %+v, want line 1", res.Errors)
	}
	if !strings.Contains(res.Errors[0].Message, "not allowed during registration") {
		t.Fatalf("message = %q", res.Errors[0].Message)
	}
}

func TestValidateTaskOnlyHTTPIsValid(t *testing.T) {
	src := "def f(ctx):\n    http.get(\"/x\")\n\nadd_task(\"f\", f)\n"
	res := Validate(src, Options{Filename: "ok.star"})
	if !res.Valid {
		t.Fatalf("expected valid, errors %+v", res.Errors)
	}
	if res.Summary.Requests != 1 {
		t.Fatalf("requests = %d, want 1", res.Summary.Requests)
	}
}

func TestProgramTasksReturnsCopy(t *testing.T) {
	prog := compileOK(t, "def f(ctx):\n    pass\n\nadd_task(\"f\", f)\n", Options{})
	tasks := prog.Tasks()
	tasks[0].Name = "mutated"
	if got := prog.Tasks()[0].Name; got != "f" {
		t.Fatalf("Program.Tasks exposed internal slice: got %q", got)
	}
}
