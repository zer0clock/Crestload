// Package script implements the Starlark scenario runtime used by crestload.
//
// A scenario source has two phases:
//
//   - Registration phase: Compile executes the top-level (module) statements
//     once. They call add_task/add_vu_start/add_vu_stop to describe the
//     workload. Network and sleep builtins are rejected in this phase, and the
//     interpreter step budget is bounded by Options.MaxValidationSteps.
//   - VU phase: each virtual user gets its own starlark.Thread and executes the
//     registered tasks. HTTP calls go through exec.Host so the engine records
//     every request and transaction exactly once.
//
// A Program is immutable after Compile and safe to share between VUs. All
// per-VU state lives in the ctx value handed to task functions and in
// host.Vars(); module globals are frozen by the Starlark runtime.
package script

import (
	"errors"
	"fmt"
	"strings"

	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"crestload/internal/model"
)

const (
	// defaultMaxValidationSteps bounds the number of interpreter steps spent in
	// the registration phase when Options.MaxValidationSteps is zero. A step is
	// roughly one interpreted instruction, so this allows substantial setup
	// code while still stopping a runaway top-level expression quickly.
	defaultMaxValidationSteps uint64 = 2_000_000

	// defaultFilename is used in error positions when Options.Filename is empty.
	defaultFilename = "script.star"

	// builtinPositionFile is the synthetic filename Starlark uses for frames of
	// Go builtins; those frames must not shadow real script positions.
	builtinPositionFile = "<builtin>"

	// maxTaskNameLen bounds metric cardinality for auto task names.
	maxTaskNameLen = 128

	// maxWaitMS bounds a single think-time window (10 minutes); longer waits
	// belong in util.sleep with an explicit cancellation story.
	maxWaitMS = 600_000
)

// Options configures Compile/Validate.
type Options struct {
	// Filename is used in error positions. Defaults to "script.star".
	Filename string
	// BaseURL is the prefix prepended to relative request paths. Absolute
	// http(s):// URLs are used verbatim.
	BaseURL string
	// MaxValidationSteps bounds registration-phase interpreter steps.
	// Defaults to 2_000_000 when zero.
	MaxValidationSteps uint64
}

// Task is one registered workload task. Tasks() returns them in registration
// order.
type Task struct {
	Name      string
	Weight    int
	WaitMinMS int
	WaitMaxMS int
}

// registeredTask pairs the public Task description with the callable body.
type registeredTask struct {
	Task
	fn starlark.Callable
}

// Program is a compiled Starlark scenario. It is immutable and may be shared
// by any number of VUs.
type Program struct {
	filename    string
	baseURL     string
	tasks       []registeredTask
	totalWeight int
	vuStart     starlark.Callable
	vuStop      starlark.Callable
	setup       starlark.Callable
	teardown    starlark.Callable
	summary     starlark.Callable

	// globals keeps the (frozen) module environment reachable for as long as
	// registered functions may run.
	globals starlark.StringDict

	// prints collects print() output emitted during registration; Validate
	// surfaces it as warnings.
	prints []string
}

// Compile parses source and executes its registration phase (top-level
// statements). It never performs network or filesystem I/O: host builtins
// return errors when called outside a VU. Evaluation and syntax errors carry
// file:line:col positions.
func Compile(source string, opts Options) (*Program, error) {
	opts = normalizeOptions(opts)

	reg := newRegistration()
	thread := &starlark.Thread{
		Name:  "crestload-register",
		Print: reg.print,
	}
	thread.SetLocal(threadStateKey, &threadState{reg: reg})
	thread.SetMaxExecutionSteps(opts.MaxValidationSteps)

	globals, err := starlark.ExecFileOptions(scriptFileOptions(), thread, opts.Filename, source, predeclaredDict())
	if err != nil {
		return nil, formatScriptError(opts.Filename, err)
	}

	if len(reg.tasks) == 0 {
		return nil, &scriptError{
			file: opts.Filename,
			msg:  "no tasks registered: call add_task(name, fn, ...) at the top level",
		}
	}
	total := 0
	for i := range reg.tasks {
		total += reg.tasks[i].Weight
		// Freeze task bodies so they can be called concurrently by all VUs.
		reg.tasks[i].fn.Freeze()
	}
	if reg.vuStart != nil {
		reg.vuStart.Freeze()
	}
	if reg.vuStop != nil {
		reg.vuStop.Freeze()
	}
	if reg.setup != nil {
		reg.setup.Freeze()
	}
	if reg.teardown != nil {
		reg.teardown.Freeze()
	}
	if reg.summary != nil {
		reg.summary.Freeze()
	}
	if total <= 0 {
		return nil, &scriptError{
			file: opts.Filename,
			msg:  "total task weight must be positive: at least one task needs weight > 0",
		}
	}

	return &Program{
		filename:    opts.Filename,
		baseURL:     opts.BaseURL,
		tasks:       reg.tasks,
		totalWeight: total,
		vuStart:     reg.vuStart,
		vuStop:      reg.vuStop,
		setup:       reg.setup,
		teardown:    reg.teardown,
		summary:     reg.summary,
		globals:     globals,
		prints:      reg.prints,
	}, nil
}

// Tasks returns registered tasks in registration order.
func (p *Program) Tasks() []Task {
	out := make([]Task, len(p.tasks))
	for i := range p.tasks {
		out[i] = p.tasks[i].Task
	}
	return out
}

// Validate runs only the registration phase and returns structured diagnostics.
// It never contacts the network.
func Validate(source string, opts Options) model.ValidationResult {
	res := model.ValidationResult{Type: model.ScriptTypeStarlark}
	prog, err := Compile(source, opts)
	if err != nil {
		res.Valid = false
		res.Errors = validationErrors(err)
		return res
	}
	res.Valid = true
	res.Summary = model.ValidationSummary{
		Tasks:        len(prog.tasks),
		Requests:     estimateRequests(source),
		Transactions: 0,
	}
	const maxWarnings = 10
	for i, msg := range prog.prints {
		if i >= maxWarnings {
			res.Warnings = append(res.Warnings, fmt.Sprintf("print: ... %d more registration print lines suppressed", len(prog.prints)-maxWarnings))
			break
		}
		res.Warnings = append(res.Warnings, "print: "+msg)
	}
	return res
}

func normalizeOptions(opts Options) Options {
	if opts.Filename == "" {
		opts.Filename = defaultFilename
	}
	if opts.MaxValidationSteps == 0 {
		opts.MaxValidationSteps = defaultMaxValidationSteps
	}
	opts.BaseURL = strings.TrimRight(opts.BaseURL, "/")
	return opts
}

func scriptFileOptions() *syntax.FileOptions {
	// Zero value: no while, no set, no control flow at top level, no global
	// reassignment and no recursion. That keeps registration declarative and
	// removes easy ways to build unbounded loops in the sandbox.
	return new(syntax.FileOptions)
}

// joinURL resolves a script-supplied path against the configured base URL.
func joinURL(base, path string) string {
	lower := strings.ToLower(path)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return path
	}
	if base == "" {
		return path
	}
	if path == "" {
		return base
	}
	if strings.HasPrefix(path, "?") || strings.HasPrefix(path, "#") {
		return base + path
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

// estimateRequests roughly counts HTTP call sites in the source. It ignores
// comments and strings, so it is only an advisory structural hint; zero or
// under-counting is acceptable.
func estimateRequests(source string) int {
	total := 0
	for _, call := range []string{
		"http.get(", "http.post(", "http.put(", "http.patch(",
		"http.delete(", "http.request(",
	} {
		total += strings.Count(source, call)
	}
	return total
}

// scriptError is a user-facing script diagnostic with an optional position.
type scriptError struct {
	file  string
	line  int
	col   int
	msg   string
	cause error
}

func (e *scriptError) Error() string {
	prefix := e.file
	if e.line > 0 {
		prefix = fmt.Sprintf("%s:%d", e.file, e.line)
		if e.col > 0 {
			prefix = fmt.Sprintf("%s:%d", prefix, e.col)
		}
	}
	if prefix == "" {
		return e.msg
	}
	return prefix + ": " + e.msg
}

func (e *scriptError) Unwrap() error { return e.cause }

// formatScriptError converts interpreter errors into a positioned scriptError.
func formatScriptError(defaultFile string, err error) error {
	if err == nil {
		return nil
	}
	var se *scriptError
	if errors.As(err, &se) && se != nil {
		return se
	}
	file, line, col, msg := errorPosition(err)
	if file == "" {
		file = defaultFile
	}
	return &scriptError{file: file, line: line, col: col, msg: msg, cause: err}
}

// errorPosition extracts the innermost source position from a Starlark error.
func errorPosition(err error) (file string, line, col int, msg string) {
	var se syntax.Error
	if errors.As(err, &se) {
		return positionFields(se.Pos, se.Msg)
	}
	var sep *syntax.Error
	if errors.As(err, &sep) && sep != nil {
		return positionFields(sep.Pos, sep.Msg)
	}
	var rel resolve.ErrorList
	if errors.As(err, &rel) && len(rel) > 0 {
		return positionFields(rel[0].Pos, rel[0].Msg)
	}
	var rev *starlark.EvalError
	if errors.As(err, &rev) && rev != nil {
		// The call stack is outermost first; builtin frames carry a synthetic
		// "<builtin>" position with line 0, so the last real script position is
		// the failing location.
		for i := len(rev.CallStack) - 1; i >= 0; i-- {
			pos := rev.CallStack[i].Pos
			if pos.IsValid() && pos.Line > 0 && pos.Filename() != builtinPositionFile {
				return positionFields(pos, rev.Msg)
			}
		}
		return "", 0, 0, rev.Msg
	}
	return "", 0, 0, err.Error()
}

func positionFields(pos syntax.Position, msg string) (string, int, int, string) {
	return pos.Filename(), int(pos.Line), int(pos.Col), msg
}

// validationErrors converts an error into model.ValidationError entries,
// preserving every resolver diagnostic when present.
func validationErrors(err error) []model.ValidationError {
	var rel resolve.ErrorList
	if errors.As(err, &rel) && len(rel) > 0 {
		out := make([]model.ValidationError, 0, len(rel))
		for _, re := range rel {
			out = append(out, model.ValidationError{
				Line:    int(re.Pos.Line),
				Column:  int(re.Pos.Col),
				Message: re.Msg,
			})
		}
		return out
	}
	var se *scriptError
	if errors.As(err, &se) && se != nil {
		return []model.ValidationError{{Line: se.line, Column: se.col, Message: se.msg}}
	}
	_, line, col, msg := errorPosition(err)
	return []model.ValidationError{{Line: line, Column: col, Message: msg}}
}
