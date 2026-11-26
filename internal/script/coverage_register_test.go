package script

import (
	"strings"
	"testing"

	"go.starlark.net/starlark"
)

func TestThreadStateHelpers(t *testing.T) {
	if st := threadStateOf(nil); st != nil {
		t.Fatalf("threadStateOf(nil) = %+v", st)
	}
	var nilState *threadState
	if rng := nilState.rand(); rng != nil {
		t.Fatalf("nil threadState rand = %v", rng)
	}
	if rng := (&threadState{}).rand(); rng != nil {
		t.Fatalf("empty threadState rand = %v", rng)
	}
	reg := newRegistration()
	if rng := (&threadState{reg: reg}).rand(); rng != reg.rng {
		t.Fatalf("registration rand = %v, want %v", rng, reg.rng)
	}
}

func TestRegistrationPrintCap(t *testing.T) {
	reg := newRegistration()
	thread := &starlark.Thread{}
	for i := 0; i < 25; i++ {
		reg.print(thread, "line")
	}
	if len(reg.prints) != maxRegistrationPrints {
		t.Fatalf("registration prints = %d, want %d", len(reg.prints), maxRegistrationPrints)
	}
}

func TestValidatePrintWarningCap(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 12; i++ {
		b.WriteString("print(\"registration line\")\n")
	}
	b.WriteString("def f(ctx):\n    pass\nadd_task(\"f\", f)\n")
	res := Validate(b.String(), Options{Filename: "prints.star"})
	if !res.Valid {
		t.Fatalf("valid script rejected: %+v", res.Errors)
	}
	if len(res.Warnings) != 11 {
		t.Fatalf("warnings = %d, want 10 print lines + 1 suppression", len(res.Warnings))
	}
	last := res.Warnings[len(res.Warnings)-1]
	if !strings.Contains(last, "suppressed") || !strings.Contains(last, "2 more") {
		t.Fatalf("suppression warning = %q", last)
	}
}

func TestRegisterActivationErrors(t *testing.T) {
	longName := strings.Repeat("n", 129)
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"task-missing-args", "add_task()\n", "add_task"},
		{"task-name-type", "def f(ctx):\n    pass\nadd_task(1, f)\n", "name"},
		{"task-name-long", "def f(ctx):\n    pass\nadd_task(\"" + longName + "\", f)\n", "too long"},
		{"task-weight-type", "def f(ctx):\n    pass\nadd_task(\"f\", f, weight=\"x\")\n", "weight"},
		{"task-wait-min-type", "def f(ctx):\n    pass\nadd_task(\"f\", f, wait_min=\"x\")\n", "wait_min"},
		{"task-wait-max-type", "def f(ctx):\n    pass\nadd_task(\"f\", f, wait_max=\"x\")\n", "wait_max"},
		{"start-missing-args", "def f(ctx):\n    pass\nadd_task(\"f\", f)\nadd_vu_start()\n", "add_vu_start"},
		{"start-not-callable", "def f(ctx):\n    pass\nadd_task(\"f\", f)\nadd_vu_start(42)\n", "fn must be a function"},
		{"stop-missing-args", "def f(ctx):\n    pass\nadd_task(\"f\", f)\nadd_vu_stop()\n", "add_vu_stop"},
		{"stop-not-callable", "def f(ctx):\n    pass\nadd_task(\"f\", f)\nadd_vu_stop(42)\n", "fn must be a function"},
		{"stop-duplicate", "def f(ctx):\n    pass\nadd_task(\"f\", f)\nadd_vu_stop(f)\nadd_vu_stop(f)\n", "already registered"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile(tc.src, Options{Filename: "reg.star"})
			if err == nil {
				t.Fatalf("expected error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestLifecycleBuiltinsRejectedInsideVU(t *testing.T) {
	cases := []struct {
		name string
		call string
	}{
		{"start", "add_vu_start(lambda: None)"},
		{"stop", "add_vu_stop(lambda: None)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "def t(ctx):\n    " + tc.call + "\nadd_task(\"t\", t)\n"
			prog := compileOK(t, src, Options{Filename: "reg.star"})
			host := newFakeHost(1)
			vu := newStartedVU(t, prog, host)
			err := iterateErr(t, vu)
			if !strings.Contains(err.Error(), "only allowed during registration") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
