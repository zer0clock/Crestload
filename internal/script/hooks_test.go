package script

import (
	"strings"
	"testing"
)

func TestSetupTeardownHooksRun(t *testing.T) {
	src := `
state = []

def setup(ctx):
    ctx.set("started", "yes")

def teardown():
    pass

def task(ctx):
    pass
add_setup(setup)
add_teardown(teardown)
add_task("task", task)
`
	prog := compileOK(t, src, Options{Filename: "hooks.star"})
	host := newFakeHost(1)
	if err := prog.RunSetup(t.Context(), host); err != nil {
		t.Fatalf("RunSetup: %v", err)
	}
	if host.varSnapshot()["started"] != "yes" {
		t.Fatalf("setup vars = %+v", host.varSnapshot())
	}
	if err := prog.RunTeardown(t.Context(), host); err != nil {
		t.Fatalf("RunTeardown: %v", err)
	}
}

func TestHooksAbsent(t *testing.T) {
	prog := compileOK(t, `def task():
    pass
add_task("task", task)
`, Options{})
	if err := prog.RunSetup(t.Context(), nil); err != nil {
		t.Fatalf("absent setup: %v", err)
	}
	if err := prog.RunTeardown(t.Context(), nil); err != nil {
		t.Fatalf("absent teardown: %v", err)
	}
	artifacts, err := prog.RunSummary()
	if err != nil || artifacts != nil {
		t.Fatalf("absent summary = %v %v", artifacts, err)
	}
}

func TestSetupHookFailure(t *testing.T) {
	src := `def setup():
    fail("setup boom")

def task():
    pass
add_setup(setup)
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	if err := prog.RunSetup(t.Context(), newFakeHost(1)); err == nil || !strings.Contains(err.Error(), "setup boom") {
		t.Fatalf("setup error = %v", err)
	}
}

func TestHookRegistrationErrors(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`def f():
    pass
add_setup(f)
add_setup(f)
def task():
    pass
add_task("t", task)
`, "already registered"},
		{`add_setup(1)
def task():
    pass
add_task("t", task)
`, "must be a function"},
		{`add_setup()
def task():
    pass
add_task("t", task)
`, "add_setup"},
		{`def s():
    return {}
add_summary(s)
add_summary(s)
def task():
    pass
add_task("t", task)
`, "already registered"},
	}
	for i, tc := range cases {
		_, err := Compile(tc.src, Options{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
}

func TestSummaryHook(t *testing.T) {
	src := `def summary():
    return {"junit.xml": "<xml/>", "notes.md": "hello"}

def task():
    pass
add_summary(summary)
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	artifacts, err := prog.RunSummary()
	if err != nil {
		t.Fatalf("RunSummary: %v", err)
	}
	if len(artifacts) != 2 || artifacts["junit.xml"] != "<xml/>" || artifacts["notes.md"] != "hello" {
		t.Fatalf("artifacts = %+v", artifacts)
	}
}

func TestSummaryHookErrors(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`def summary():
    return 1
def task():
    pass
add_summary(summary)
add_task("t", task)
`, "must return a dict"},
		{`def summary():
    return {1: "x"}
def task():
    pass
add_summary(summary)
add_task("t", task)
`, "filename must be a string"},
		{`def summary():
    return {"x.txt": 1}
def task():
    pass
add_summary(summary)
add_task("t", task)
`, "must be a string"},
		{`def summary():
    return {"../escape": "x"}
def task():
    pass
add_summary(summary)
add_task("t", task)
`, "plain file name"},
		{`def summary():
    return {"": "x"}
def task():
    pass
add_summary(summary)
add_task("t", task)
`, "invalid summary artifact name"},
	}
	for i, tc := range cases {
		prog := compileOK(t, tc.src, Options{})
		_, err := prog.RunSummary()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
}

func TestValidateArtifactName(t *testing.T) {
	valid := []string{"a.txt", "report.json", strings.Repeat("x", 128)}
	for _, name := range valid {
		if err := validateArtifactName(name); err != nil {
			t.Fatalf("valid %q: %v", name, err)
		}
	}
	invalid := []string{"", "a/b", "a\\b", ".", "..", strings.Repeat("x", 129)}
	for _, name := range invalid {
		if err := validateArtifactName(name); err == nil {
			t.Fatalf("invalid %q accepted", name)
		}
	}
}

func TestSetupNilContext(t *testing.T) {
	prog := compileOK(t, `def setup():
    pass

def task():
    pass
add_setup(setup)
add_task("task", task)
`, Options{})
	if err := prog.RunSetup(nil, nil); err != nil {
		t.Fatalf("RunSetup(nil ctx): %v", err)
	}
}

func TestSummaryHookFailure(t *testing.T) {
	src := `def summary():
    fail("summary boom")

def task():
    pass
add_summary(summary)
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	if _, err := prog.RunSummary(); err == nil || !strings.Contains(err.Error(), "summary boom") {
		t.Fatalf("summary failure = %v", err)
	}
}

func TestSummaryHookLimits(t *testing.T) {
	oldFiles, oldBytes := maxSummaryFiles, maxSummaryFileBytes
	maxSummaryFiles = 1
	maxSummaryFileBytes = 2
	defer func() { maxSummaryFiles, maxSummaryFileBytes = oldFiles, oldBytes }()
	tooMany := compileOK(t, `def summary():
    return {"a.txt": "x", "b.txt": "y"}

def task():
    pass
add_summary(summary)
add_task("task", task)
`, Options{})
	if _, err := tooMany.RunSummary(); err == nil || !strings.Contains(err.Error(), "max 1") {
		t.Fatalf("too many files = %v", err)
	}
	tooLong := compileOK(t, `def summary():
    return {"a.txt": "hello"}

def task():
    pass
add_summary(summary)
add_task("task", task)
`, Options{})
	if _, err := tooLong.RunSummary(); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("too long content = %v", err)
	}
}

func TestHookRegistrationPhaseOnly(t *testing.T) {
	src := `def task():
    add_setup(lambda: None)
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	vu := newStartedVU(t, prog, newFakeHost(1))
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "only allowed during registration") {
		t.Fatalf("hook in VU err = %v", err)
	}
}
