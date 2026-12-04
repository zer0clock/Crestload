package script

import (
	"crypto/rand"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"go.starlark.net/starlark"

	"crestload/internal/exec"
	"crestload/internal/model"
)

var (
	httpGetBuiltin     = newHTTPBuiltin("get", "GET")
	httpPostBuiltin    = newHTTPBuiltin("post", "POST")
	httpPutBuiltin     = newHTTPBuiltin("put", "PUT")
	httpPatchBuiltin   = newHTTPBuiltin("patch", "PATCH")
	httpDeleteBuiltin  = newHTTPBuiltin("delete", "DELETE")
	httpRequestBuiltin = starlark.NewBuiltin("http.request", builtinHTTPRequest)

	utilSleepBuiltin   = starlark.NewBuiltin("util.sleep", builtinUtilSleep)
	utilRandIntBuiltin = starlark.NewBuiltin("util.rand_int", builtinUtilRandInt)
	utilChoiceBuiltin  = starlark.NewBuiltin("util.choice", builtinUtilChoice)
	utilUUIDBuiltin    = starlark.NewBuiltin("util.uuid", builtinUtilUUID)
	utilNowMSBuiltin   = starlark.NewBuiltin("util.now_ms", builtinUtilNowMS)
	utilEnvBuiltin     = starlark.NewBuiltin("util.env", builtinUtilEnv)

	transactionBuiltin = starlark.NewBuiltin("transaction", builtinTransaction)

	// cryptoRandRead is crypto/rand.Read, injectable for error-path tests.
	cryptoRandRead = rand.Read
)

func newHTTPBuiltin(name, method string) *starlark.Builtin {
	fnName := "http." + name
	return starlark.NewBuiltin(fnName, func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		vu, err := execHostOf(thread, fnName)
		if err != nil {
			return nil, err
		}
		return builtinHTTP(vu, fnName, method, args, kwargs)
	})
}

// httpOptions holds the optional per-request settings.
type httpOptions struct {
	name         string
	headers      map[string]string
	body         []byte
	expectStatus []int
	timeout      time.Duration
}

// builtinHTTP implements http.get/post/put/patch/delete.
func builtinHTTP(vu *VU, fnName, method string, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	rest, err := popOptionalCtx(vu, args, fnName)
	if err != nil {
		return nil, err
	}
	var (
		pathVal    starlark.Value
		nameVal    starlark.Value
		headersVal starlark.Value
		bodyVal    starlark.Value
		expectVal  starlark.Value
		timeoutVal starlark.Value
	)
	if err := starlark.UnpackArgs(fnName, rest, kwargs,
		"path", &pathVal,
		"name?", &nameVal,
		"headers?", &headersVal,
		"body?", &bodyVal,
		"expect_status?", &expectVal,
		"timeout_ms?", &timeoutVal,
	); err != nil {
		return nil, err
	}
	return performHTTP(vu, fnName, method, pathVal, nameVal, headersVal, bodyVal, expectVal, timeoutVal)
}

// builtinHTTPRequest implements http.request(ctx, method, path, ...). The
// leading ctx is optional for symmetry with the shorthand helpers.
func builtinHTTPRequest(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "http.request"
	vu, err := execHostOf(thread, fnName)
	if err != nil {
		return nil, err
	}
	rest, err := popOptionalCtx(vu, args, fnName)
	if err != nil {
		return nil, err
	}
	var (
		methodVal  starlark.Value
		pathVal    starlark.Value
		nameVal    starlark.Value
		headersVal starlark.Value
		bodyVal    starlark.Value
		expectVal  starlark.Value
		timeoutVal starlark.Value
	)
	if err := starlark.UnpackArgs(fnName, rest, kwargs,
		"method", &methodVal,
		"path", &pathVal,
		"name?", &nameVal,
		"headers?", &headersVal,
		"body?", &bodyVal,
		"expect_status?", &expectVal,
		"timeout_ms?", &timeoutVal,
	); err != nil {
		return nil, err
	}
	method, err := stringValue(methodVal)
	if err != nil {
		return nil, fmt.Errorf("%s: method: %w", fnName, err)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		return nil, fmt.Errorf("%s: method must not be empty", fnName)
	}
	return performHTTP(vu, fnName, method, pathVal, nameVal, headersVal, bodyVal, expectVal, timeoutVal)
}

// performHTTP renders script arguments into an exec.HTTPRequest and executes it
// through the host. HTTP failures return a response value, never a Go error.
func performHTTP(vu *VU, fnName, method string, pathVal, nameVal, headersVal, bodyVal, expectVal, timeoutVal starlark.Value) (starlark.Value, error) {
	path, err := stringValue(pathVal)
	if err != nil {
		return nil, fmt.Errorf("%s: path: %w", fnName, err)
	}
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%s: path must not be empty", fnName)
	}
	var name string
	if nameVal != nil && nameVal != starlark.None {
		name, err = stringValue(nameVal)
		if err != nil {
			return nil, fmt.Errorf("%s: name: %w", fnName, err)
		}
	}
	headers, err := stringsDict(fnName, headersVal)
	if err != nil {
		return nil, err
	}
	body, err := bytesValue(fnName, bodyVal)
	if err != nil {
		return nil, err
	}
	expectStatus, err := intListValue(fnName, expectVal)
	if err != nil {
		return nil, err
	}
	var timeout time.Duration
	if timeoutVal != nil && timeoutVal != starlark.None {
		ms, err := intValue(timeoutVal)
		if err != nil {
			return nil, fmt.Errorf("%s: timeout_ms: %w", fnName, err)
		}
		if ms < 0 || ms > 300_000 {
			return nil, fmt.Errorf("%s: timeout_ms must be between 0 and 300000, got %d", fnName, ms)
		}
		timeout = time.Duration(ms) * time.Millisecond
	}
	req := &exec.HTTPRequest{
		Method:         method,
		URL:            joinURL(vu.baseURL(), path),
		Name:           name,
		Headers:        headers,
		Body:           body,
		Timeout:        timeout,
		CaptureBody:    true, // Starlark exposes r.json()/r.text()
		ExpectedStatus: expectStatus,
	}
	if req.Name == "" {
		req.Name = method + " " + path
	}
	return vu.doRequest(req), nil
}

// popOptionalCtx removes a leading ctx argument when present.
func popOptionalCtx(vu *VU, args starlark.Tuple, fnName string) (starlark.Tuple, error) {
	if len(args) == 0 {
		return args, nil
	}
	cv, ok := args[0].(*ctxValue)
	if !ok {
		return args, nil
	}
	if cv.vu != vu {
		return nil, fmt.Errorf("%s: ctx belongs to a different VU", fnName)
	}
	return args[1:], nil
}

// builtinTransaction implements transaction(ctx, name, fn, continue_on_error=False).
func builtinTransaction(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "transaction"
	vu, err := execHostOf(thread, fnName)
	if err != nil {
		return nil, err
	}
	if vu.host == nil {
		return nil, fmt.Errorf("%s: no exec.Host available", fnName)
	}
	rest, err := popOptionalCtx(vu, args, fnName)
	if err != nil {
		return nil, err
	}
	var (
		nameVal starlark.Value
		fnVal   starlark.Value
		contVal starlark.Value = starlark.False
	)
	if err := starlark.UnpackArgs(fnName, rest, kwargs,
		"name", &nameVal,
		"fn", &fnVal,
		"continue_on_error?", &contVal,
	); err != nil {
		return nil, err
	}
	name, err := stringValue(nameVal)
	if err != nil {
		return nil, fmt.Errorf("%s: name: %w", fnName, err)
	}
	name = trimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%s: transaction name must not be empty", fnName)
	}
	fn, ok := fnVal.(starlark.Callable)
	if !ok {
		return nil, fmt.Errorf("%s: fn must be a function, got %s", fnName, fnVal.Type())
	}
	continueOnError, err := boolValue(contVal)
	if err != nil {
		return nil, fmt.Errorf("%s: continue_on_error: %w", fnName, err)
	}
	if vu.txnDepth > 0 {
		return nil, fmt.Errorf("%s %q: nested transactions are not allowed", fnName, name)
	}

	ctx := vu.context()
	if err := vu.host.BeginTransaction(ctx, name); err != nil {
		return nil, fmt.Errorf("%s %q: %w", fnName, name, err)
	}
	prevOutcome := vu.txnOutcome
	vu.txnOutcome = model.OutcomeSuccess
	vu.txnDepth++
	_, callErr := starlark.Call(thread, fn, nil, nil)
	outcome := vu.txnOutcome
	vu.txnDepth--
	vu.txnOutcome = prevOutcome
	if callErr != nil {
		outcome = model.OutcomeGeneratorError
	}
	vu.host.EndTransaction(ctx, outcome)
	if callErr != nil {
		if continueOnError {
			vu.recordScriptError(callErr)
			return starlark.None, nil
		}
		return nil, callErr
	}
	return starlark.None, nil
}

// builtinUtilSleep implements util.sleep(seconds).
func builtinUtilSleep(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "util.sleep"
	vu, err := execHostOf(thread, fnName)
	if err != nil {
		return nil, err
	}
	var secVal starlark.Value
	if err := starlark.UnpackArgs(fnName, args, kwargs, "seconds", &secVal); err != nil {
		return nil, err
	}
	sec, err := secondsToDuration(fnName, secVal, 3600)
	if err != nil {
		return nil, err
	}
	ctx := vu.context()
	cancelCh := vu.operationCancel()
	d := time.Duration(sec * float64(time.Second))
	if d <= 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return starlark.None, nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return starlark.None, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-cancelCh:
		return nil, fmt.Errorf("%s: cancelled: script operation exceeded %s", fnName, watchdogTimeout)
	}
}

// builtinUtilRandInt implements util.rand_int(a, b) with an inclusive range.
func builtinUtilRandInt(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "util.rand_int"
	st := threadStateOf(thread)
	rng := st.rand()
	if rng == nil {
		return nil, fmt.Errorf("%s: random source unavailable", fnName)
	}
	var (
		aVal starlark.Value
		bVal starlark.Value
	)
	if err := starlark.UnpackArgs(fnName, args, kwargs, "a", &aVal, "b", &bVal); err != nil {
		return nil, err
	}
	a, err := int64Value(aVal)
	if err != nil {
		return nil, fmt.Errorf("%s: a: %w", fnName, err)
	}
	b, err := int64Value(bVal)
	if err != nil {
		return nil, fmt.Errorf("%s: b: %w", fnName, err)
	}
	if a > b {
		return nil, fmt.Errorf("%s: a (%d) must be <= b (%d)", fnName, a, b)
	}
	span := uint64(b) - uint64(a) + 1
	if span == 0 || span > math.MaxInt64 {
		return nil, fmt.Errorf("%s: range %d..%d is too large", fnName, a, b)
	}
	return starlark.MakeInt64(a + rng.Int63n(int64(span))), nil
}

// builtinUtilChoice implements util.choice(seq).
func builtinUtilChoice(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "util.choice"
	st := threadStateOf(thread)
	rng := st.rand()
	if rng == nil {
		return nil, fmt.Errorf("%s: random source unavailable", fnName)
	}
	var seqVal starlark.Value
	if err := starlark.UnpackArgs(fnName, args, kwargs, "seq", &seqVal); err != nil {
		return nil, err
	}
	seq, ok := seqVal.(starlark.Indexable)
	if !ok {
		return nil, fmt.Errorf("%s: seq must be a list or tuple, got %s", fnName, seqVal.Type())
	}
	if seq.Len() == 0 {
		return nil, fmt.Errorf("%s: seq must not be empty", fnName)
	}
	return seq.Index(rng.Intn(seq.Len())), nil
}

// builtinUtilUUID implements util.uuid() (random RFC 4122 version 4 UUID).
func builtinUtilUUID(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "util.uuid"
	if err := starlark.UnpackArgs(fnName, args, kwargs); err != nil {
		return nil, err
	}
	var b [16]byte
	if _, err := cryptoRandRead(b[:]); err != nil {
		return nil, fmt.Errorf("%s: %w", fnName, err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return starlark.String(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])), nil
}

// builtinUtilNowMS implements util.now_ms().
func builtinUtilNowMS(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if err := starlark.UnpackArgs("util.now_ms", args, kwargs); err != nil {
		return nil, err
	}
	return starlark.MakeInt64(time.Now().UnixMilli()), nil
}

// builtinUtilEnv implements util.env(name, default="").
func builtinUtilEnv(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	const fnName = "util.env"
	var (
		nameVal starlark.Value
		defVal  starlark.Value = starlark.String("")
	)
	if err := starlark.UnpackArgs(fnName, args, kwargs, "name", &nameVal, "default?", &defVal); err != nil {
		return nil, err
	}
	name, err := stringValue(nameVal)
	if err != nil {
		return nil, fmt.Errorf("%s: name: %w", fnName, err)
	}
	if name == "" {
		return nil, fmt.Errorf("%s: name must not be empty", fnName)
	}
	if val, ok := os.LookupEnv(name); ok {
		return starlark.String(val), nil
	}
	// defVal is initialized to the empty string and UnpackArgs can only replace
	// it with a non-nil Starlark value, so an absent default is always a string.
	return defVal, nil
}
