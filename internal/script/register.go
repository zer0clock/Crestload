package script

import (
	"fmt"
	"math/rand"

	"go.starlark.net/starlark"
)

// threadStateKey is the starlark.Thread local key holding *threadState.
const threadStateKey = "crestload.script.state"

// threadState tells builtins whether the current thread runs the registration
// phase or a VU, and exposes the matching runtime state.
type threadState struct {
	reg *registration
	vu  *VU
}

func threadStateOf(thread *starlark.Thread) *threadState {
	if thread == nil {
		return nil
	}
	st, _ := thread.Local(threadStateKey).(*threadState)
	return st
}

func (st *threadState) rand() *rand.Rand {
	if st == nil {
		return nil
	}
	if st.vu != nil {
		return st.vu.rng
	}
	if st.reg != nil {
		return st.reg.rng
	}
	return nil
}

// registration collects the declarative output of the registration phase.
type registration struct {
	tasks    []registeredTask
	names    map[string]struct{}
	vuStart  starlark.Callable
	vuStop   starlark.Callable
	setup    starlark.Callable
	teardown starlark.Callable
	summary  starlark.Callable
	prints   []string
	rng      *rand.Rand
}

const maxRegistrationPrints = 20

func newRegistration() *registration {
	return &registration{
		names: make(map[string]struct{}),
		rng:   rand.New(rand.NewSource(1)),
	}
}

func (r *registration) print(_ *starlark.Thread, msg string) {
	if len(r.prints) >= maxRegistrationPrints {
		return
	}
	r.prints = append(r.prints, msg)
}

var (
	addTaskBuiltin     = starlark.NewBuiltin("add_task", registerTask)
	addVUStartBuiltin  = starlark.NewBuiltin("add_vu_start", registerVUStart)
	addVUStopBuiltin   = starlark.NewBuiltin("add_vu_stop", registerVUStop)
	addSetupBuiltin    = starlark.NewBuiltin("add_setup", registerSetup)
	addTeardownBuiltin = starlark.NewBuiltin("add_teardown", registerTeardown)
	addSummaryBuiltin  = starlark.NewBuiltin("add_summary", registerSummary)
)

// predeclaredDict builds the builtin environment for a compilation. The values
// are stateless; they locate the active registration/VU through the thread.
func predeclaredDict() starlark.StringDict {
	return starlark.StringDict{
		"add_task":     addTaskBuiltin,
		"add_vu_start": addVUStartBuiltin,
		"add_vu_stop":  addVUStopBuiltin,
		"add_setup":    addSetupBuiltin,
		"add_teardown": addTeardownBuiltin,
		"add_summary":  addSummaryBuiltin,
		"transaction":  transactionBuiltin,
		"http":         httpNamespaceValue,
		"util":         utilNamespaceValue,
		"metric":       metricNamespaceValue,
	}
}

// registrationOf returns the active registration or an error when called from
// a VU thread. Registration-only builtins use it.
func registrationOf(thread *starlark.Thread, name string) (*registration, error) {
	st := threadStateOf(thread)
	if st == nil || st.reg == nil {
		return nil, fmt.Errorf("%s: only allowed during registration (top level), not inside a task or hook", name)
	}
	return st.reg, nil
}

func registerTask(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	reg, err := registrationOf(thread, "add_task")
	if err != nil {
		return nil, err
	}
	var (
		nameVal    starlark.Value
		fnVal      starlark.Value
		weightVal  starlark.Value = starlark.MakeInt(1)
		waitMinVal starlark.Value = starlark.MakeInt(0)
		waitMaxVal starlark.Value = starlark.MakeInt(0)
	)
	if err := starlark.UnpackArgs("add_task", args, kwargs,
		"name", &nameVal,
		"fn", &fnVal,
		"weight?", &weightVal,
		"wait_min?", &waitMinVal,
		"wait_max?", &waitMaxVal,
	); err != nil {
		return nil, err
	}
	name, err := stringValue(nameVal)
	if err != nil {
		return nil, fmt.Errorf("add_task: name: %w", err)
	}
	name = trimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("add_task: task name must not be empty")
	}
	if len(name) > maxTaskNameLen {
		return nil, fmt.Errorf("add_task: task name is too long (%d > %d)", len(name), maxTaskNameLen)
	}
	fn, ok := fnVal.(starlark.Callable)
	if !ok {
		return nil, fmt.Errorf("add_task: fn must be a function, got %s", fnVal.Type())
	}
	weight, err := intValue(weightVal)
	if err != nil {
		return nil, fmt.Errorf("add_task: weight: %w", err)
	}
	if weight < 0 || weight > 1_000_000 {
		return nil, fmt.Errorf("add_task: weight must be between 0 and 1000000, got %d", weight)
	}
	waitMin, err := secondsToMillis("add_task", "wait_min", waitMinVal)
	if err != nil {
		return nil, err
	}
	waitMax, err := secondsToMillis("add_task", "wait_max", waitMaxVal)
	if err != nil {
		return nil, err
	}
	if waitMax < waitMin {
		return nil, fmt.Errorf("add_task: wait_max (%dms) must be >= wait_min (%dms)", waitMax, waitMin)
	}
	if _, dup := reg.names[name]; dup {
		return nil, fmt.Errorf("add_task: duplicate task name %q", name)
	}
	reg.names[name] = struct{}{}
	reg.tasks = append(reg.tasks, registeredTask{
		Task: Task{Name: name, Weight: weight, WaitMinMS: waitMin, WaitMaxMS: waitMax},
		fn:   fn,
	})
	return starlark.None, nil
}

func registerVUStart(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	reg, err := registrationOf(thread, "add_vu_start")
	if err != nil {
		return nil, err
	}
	var fnVal starlark.Value
	if err := starlark.UnpackArgs("add_vu_start", args, kwargs, "fn", &fnVal); err != nil {
		return nil, err
	}
	fn, ok := fnVal.(starlark.Callable)
	if !ok {
		return nil, fmt.Errorf("add_vu_start: fn must be a function, got %s", fnVal.Type())
	}
	if reg.vuStart != nil {
		return nil, fmt.Errorf("add_vu_start: hook is already registered")
	}
	reg.vuStart = fn
	return starlark.None, nil
}

func registerVUStop(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	reg, err := registrationOf(thread, "add_vu_stop")
	if err != nil {
		return nil, err
	}
	var fnVal starlark.Value
	if err := starlark.UnpackArgs("add_vu_stop", args, kwargs, "fn", &fnVal); err != nil {
		return nil, err
	}
	fn, ok := fnVal.(starlark.Callable)
	if !ok {
		return nil, fmt.Errorf("add_vu_stop: fn must be a function, got %s", fnVal.Type())
	}
	if reg.vuStop != nil {
		return nil, fmt.Errorf("add_vu_stop: hook is already registered")
	}
	reg.vuStop = fn
	return starlark.None, nil
}

// execHostOf returns the host bound to the current VU thread, or an error when
// the builtin is used during registration.
func execHostOf(thread *starlark.Thread, name string) (*VU, error) {
	st := threadStateOf(thread)
	if st == nil || st.vu == nil {
		return nil, fmt.Errorf("%s: not allowed during registration phase (top-level); move this call into a task function", name)
	}
	return st.vu, nil
}

func registerHook(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple, slot func(*registration) *starlark.Callable) (starlark.Value, error) {
	reg, err := registrationOf(thread, fn.Name())
	if err != nil {
		return nil, err
	}
	var callable starlark.Value
	if err := starlark.UnpackPositionalArgs(fn.Name(), args, kwargs, 1, &callable); err != nil {
		return nil, err
	}
	hook, ok := callable.(starlark.Callable)
	if !ok {
		return nil, fmt.Errorf("%s: fn must be a function, got %s", fn.Name(), callable.Type())
	}
	target := slot(reg)
	if *target != nil {
		return nil, fmt.Errorf("%s: hook is already registered", fn.Name())
	}
	*target = hook
	return starlark.None, nil
}

func registerSetup(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	return registerHook(thread, fn, args, kwargs, func(r *registration) *starlark.Callable { return &r.setup })
}

func registerTeardown(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	return registerHook(thread, fn, args, kwargs, func(r *registration) *starlark.Callable { return &r.teardown })
}

func registerSummary(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	return registerHook(thread, fn, args, kwargs, func(r *registration) *starlark.Callable { return &r.summary })
}
