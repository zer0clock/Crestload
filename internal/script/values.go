package script

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.starlark.net/starlark"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// responseValue is the Starlark view of one exec.HTTPResponse. It is immutable
// and safe to hand to script code; HTTP failures never become Go errors.
type responseValue struct {
	status  int
	ok      bool
	errMsg  string
	elapsed time.Duration
	body    []byte
	header  http.Header
}

func newResponseValue(resp *exec.HTTPResponse) *responseValue {
	rv := &responseValue{}
	if resp == nil {
		rv.errMsg = "no response returned by host"
		return rv
	}
	rv.status = resp.Status
	rv.elapsed = resp.Elapsed
	rv.body = resp.Body
	rv.header = resp.Header
	rv.ok = resp.Err == nil && (resp.Outcome == model.OutcomeSuccess || resp.Outcome == "")
	if resp.Err != nil {
		rv.errMsg = resp.Err.Error()
	} else if !rv.ok && rv.errMsg == "" {
		if resp.ErrorClass != "" {
			rv.errMsg = fmt.Sprintf("request failed (%s, status %d)", resp.ErrorClass, resp.Status)
		} else {
			rv.errMsg = fmt.Sprintf("request failed (status %d)", resp.Status)
		}
	}
	return rv
}

func (r *responseValue) String() string {
	return fmt.Sprintf("<response status=%d ok=%v>", r.status, r.ok)
}
func (r *responseValue) Type() string          { return "response" }
func (r *responseValue) Freeze()               { _ = r } // immutable value: nothing to freeze
func (r *responseValue) Truth() starlark.Bool  { return starlark.True }
func (r *responseValue) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: response") }

var responseAttrNames = []string{
	"elapsed_ms", "error", "header", "json", "ok", "status", "text",
}

func (r *responseValue) Attr(name string) (starlark.Value, error) {
	switch name {
	case "status":
		return starlark.MakeInt(r.status), nil
	case "ok":
		return starlark.Bool(r.ok), nil
	case "error":
		return starlark.String(r.errMsg), nil
	case "elapsed_ms":
		return starlark.MakeInt64(r.elapsed.Milliseconds()), nil
	case "json":
		return starlark.NewBuiltin("json", r.jsonMethod), nil
	case "text":
		return starlark.NewBuiltin("text", r.textMethod), nil
	case "header":
		return starlark.NewBuiltin("header", r.headerMethod), nil
	}
	return nil, nil
}

func (r *responseValue) AttrNames() []string { return responseAttrNames }

// text returns the raw response body as a byte string.
func (r *responseValue) textMethod(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if err := starlark.UnpackArgs("response.text", args, kwargs); err != nil {
		return nil, err
	}
	return starlark.String(r.body), nil
}

// header returns one response header (case-insensitive), or "" when absent.
func (r *responseValue) headerMethod(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var nameVal starlark.Value
	if err := starlark.UnpackArgs("response.header", args, kwargs, "name", &nameVal); err != nil {
		return nil, err
	}
	name, err := stringValue(nameVal)
	if err != nil {
		return nil, fmt.Errorf("response.header: %w", err)
	}
	if r.header == nil {
		return starlark.String(""), nil
	}
	return starlark.String(r.header.Get(name)), nil
}

// json parses the body as JSON and returns the value at path. A missing path
// yields None; malformed JSON is a script error.
func (r *responseValue) jsonMethod(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var pathVal starlark.Value = starlark.String("")
	if err := starlark.UnpackArgs("response.json", args, kwargs, "path?", &pathVal); err != nil {
		return nil, err
	}
	path, err := stringValue(pathVal)
	if err != nil {
		return nil, fmt.Errorf("response.json: %w", err)
	}
	if len(r.body) == 0 {
		return nil, fmt.Errorf("response.json: response body is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(r.body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("response.json: invalid JSON body: %v", err)
	}
	raw, found := jsonLookup(doc, path)
	if !found {
		return starlark.None, nil
	}
	val, err := jsonToStarlark(raw)
	if err != nil {
		return nil, fmt.Errorf("response.json: %v", err)
	}
	return val, nil
}

// jsonLookup walks a decoded JSON document using a dotted path such as
// "data.token" or "items[0].id". An empty path returns the whole document.
func jsonLookup(root any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	if path == "" {
		return root, true
	}
	cur := root
	for _, seg := range strings.Split(path, ".") {
		if seg == "" {
			continue
		}
		name := seg
		rest := ""
		if i := strings.IndexByte(seg, '['); i >= 0 {
			name, rest = seg[:i], seg[i:]
		}
		if name != "" {
			obj, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			next, ok := obj[name]
			if !ok {
				return nil, false
			}
			cur = next
		}
		for rest != "" {
			if rest[0] != '[' {
				return nil, false
			}
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return nil, false
			}
			idx, err := strconv.Atoi(strings.TrimSpace(rest[1:end]))
			if err != nil || idx < 0 {
				return nil, false
			}
			arr, ok := cur.([]any)
			if !ok || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
			rest = rest[end+1:]
		}
	}
	return cur, true
}

func jsonToStarlark(v any) (starlark.Value, error) {
	switch x := v.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(x), nil
	case string:
		return starlark.String(x), nil
	case json.Number:
		s := x.String()
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return starlark.MakeInt64(i), nil
		}
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return starlark.MakeUint64(u), nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid JSON number %q", s)
		}
		return starlark.Float(f), nil
	case float64:
		return starlark.Float(x), nil
	case []any:
		elems := make([]starlark.Value, len(x))
		for i, e := range x {
			ev, err := jsonToStarlark(e)
			if err != nil {
				return nil, err
			}
			elems[i] = ev
		}
		return starlark.NewList(elems), nil
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		dict := starlark.NewDict(len(x))
		for _, k := range keys {
			ev, err := jsonToStarlark(x[k])
			if err != nil {
				return nil, err
			}
			// Keys are Starlark strings (always hashable), so SetKey cannot fail.
			_ = dict.SetKey(starlark.String(k), ev)
		}
		return dict, nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", v)
	}
}

// ctxValue is the per-VU context object passed to task and hook functions. All
// mutable state lives in host.Vars() so the engine and the script see the same
// values.
type ctxValue struct {
	vu      *VU
	getFn   *starlark.Builtin
	setFn   *starlark.Builtin
	unsetFn *starlark.Builtin
}

func newCtxValue(v *VU) *ctxValue {
	cv := &ctxValue{vu: v}
	cv.getFn = starlark.NewBuiltin("ctx.get", cv.get)
	cv.setFn = starlark.NewBuiltin("ctx.set", cv.set)
	cv.unsetFn = starlark.NewBuiltin("ctx.unset", cv.unset)
	return cv
}

func (c *ctxValue) String() string {
	return fmt.Sprintf("<ctx vu=%d iteration=%d>", c.vu.vuID(), c.vu.iteration)
}
func (c *ctxValue) Type() string          { return "ctx" }
func (c *ctxValue) Freeze()               { _ = c } // immutable value: nothing to freeze
func (c *ctxValue) Truth() starlark.Bool  { return starlark.True }
func (c *ctxValue) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: ctx") }

var ctxAttrNames = []string{"get", "iteration", "set", "unset", "vars", "vu_id"}

func (c *ctxValue) Attr(name string) (starlark.Value, error) {
	switch name {
	case "vu_id":
		return starlark.MakeInt(c.vu.vuID()), nil
	case "iteration":
		return starlark.MakeInt64(c.vu.iteration), nil
	case "vars":
		return c.varsDict(), nil
	case "get":
		return c.getFn, nil
	case "set":
		return c.setFn, nil
	case "unset":
		return c.unsetFn, nil
	}
	return nil, nil
}

func (c *ctxValue) AttrNames() []string { return ctxAttrNames }

func (c *ctxValue) varsDict() *starlark.Dict {
	vars := c.vu.vars()
	dict := starlark.NewDict(len(vars))
	for k, v := range vars {
		_ = dict.SetKey(starlark.String(k), starlark.String(v))
	}
	dict.Freeze()
	return dict
}

func (c *ctxValue) get(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var (
		keyVal starlark.Value
		defVal starlark.Value = starlark.None
	)
	if err := starlark.UnpackArgs("ctx.get", args, kwargs, "key", &keyVal, "default?", &defVal); err != nil {
		return nil, err
	}
	key, err := stringValue(keyVal)
	if err != nil {
		return nil, fmt.Errorf("ctx.get: %w", err)
	}
	if val, ok := c.vu.varsLookup(key); ok {
		return starlark.String(val), nil
	}
	// defVal is never nil: it starts as None and UnpackArgs only stores Starlark values.
	return defVal, nil
}

func (c *ctxValue) set(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var (
		keyVal starlark.Value
		valVal starlark.Value
	)
	if err := starlark.UnpackArgs("ctx.set", args, kwargs, "key", &keyVal, "value", &valVal); err != nil {
		return nil, err
	}
	key, err := stringValue(keyVal)
	if err != nil {
		return nil, fmt.Errorf("ctx.set: %w", err)
	}
	if key == "" {
		return nil, fmt.Errorf("ctx.set: key must not be empty")
	}
	if valVal == starlark.None {
		c.vu.varsDelete(key)
		return starlark.None, nil
	}
	val, err := ctxStoreString(valVal)
	if err != nil {
		return nil, err
	}
	c.vu.varsSet(key, val)
	return starlark.None, nil
}

func (c *ctxValue) unset(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var keyVal starlark.Value
	if err := starlark.UnpackArgs("ctx.unset", args, kwargs, "key", &keyVal); err != nil {
		return nil, err
	}
	key, err := stringValue(keyVal)
	if err != nil {
		return nil, fmt.Errorf("ctx.unset: %w", err)
	}
	return starlark.Bool(c.vu.varsDelete(key)), nil
}

// ctxStoreString renders a value for host.Vars(), which stores strings.
func ctxStoreString(v starlark.Value) (string, error) {
	switch x := v.(type) {
	case starlark.String:
		return string(x), nil
	case starlark.Int:
		return x.String(), nil
	case starlark.Float:
		return formatFloat(float64(x)), nil
	case starlark.Bool:
		if bool(x) {
			return "true", nil
		}
		return "false", nil
	default:
		return "", fmt.Errorf("ctx.set: cannot store %s in ctx vars; use string, int, float or bool", v.Type())
	}
}

// httpNamespace exposes the http.* builtin family as an attribute namespace.
type httpNamespace struct{}

var httpNamespaceValue = httpNamespace{}

func (httpNamespace) String() string        { return "<http>" }
func (httpNamespace) Type() string          { return "http" }
func (n httpNamespace) Freeze()             { _ = n } // stateless namespace: nothing to freeze
func (httpNamespace) Truth() starlark.Bool  { return starlark.True }
func (httpNamespace) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: http") }
func (httpNamespace) AttrNames() []string {
	return []string{"delete", "get", "patch", "post", "put", "request"}
}

func (httpNamespace) Attr(name string) (starlark.Value, error) {
	switch name {
	case "get":
		return httpGetBuiltin, nil
	case "post":
		return httpPostBuiltin, nil
	case "put":
		return httpPutBuiltin, nil
	case "patch":
		return httpPatchBuiltin, nil
	case "delete":
		return httpDeleteBuiltin, nil
	case "request":
		return httpRequestBuiltin, nil
	}
	return nil, nil
}

// utilNamespace exposes the util.* helper family.
type utilNamespace struct{}

var utilNamespaceValue = utilNamespace{}

func (utilNamespace) String() string        { return "<util>" }
func (utilNamespace) Type() string          { return "util" }
func (n utilNamespace) Freeze()             { _ = n } // stateless namespace: nothing to freeze
func (utilNamespace) Truth() starlark.Bool  { return starlark.True }
func (utilNamespace) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: util") }

func (utilNamespace) AttrNames() []string {
	return []string{"choice", "env", "now_ms", "rand_int", "sleep", "uuid"}
}

func (utilNamespace) Attr(name string) (starlark.Value, error) {
	switch name {
	case "sleep":
		return utilSleepBuiltin, nil
	case "rand_int":
		return utilRandIntBuiltin, nil
	case "choice":
		return utilChoiceBuiltin, nil
	case "uuid":
		return utilUUIDBuiltin, nil
	case "now_ms":
		return utilNowMSBuiltin, nil
	case "env":
		return utilEnvBuiltin, nil
	}
	return nil, nil
}
