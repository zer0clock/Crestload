package script

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.starlark.net/starlark"
)

// intValue converts a Starlark int to a Go int.
func intValue(v starlark.Value) (int, error) {
	i, ok := v.(starlark.Int)
	if !ok {
		return 0, fmt.Errorf("got %s, want int", v.Type())
	}
	n, ok := i.Int64()
	if !ok || int64(int(n)) != n {
		return 0, fmt.Errorf("integer %s is out of range", i.String())
	}
	return int(n), nil
}

// int64Value converts a Starlark int to a Go int64.
func int64Value(v starlark.Value) (int64, error) {
	i, ok := v.(starlark.Int)
	if !ok {
		return 0, fmt.Errorf("got %s, want int", v.Type())
	}
	n, ok := i.Int64()
	if !ok {
		return 0, fmt.Errorf("integer %s is out of range", i.String())
	}
	return n, nil
}

// floatValue converts a Starlark int or float to a Go float64.
func floatValue(v starlark.Value) (float64, error) {
	switch x := v.(type) {
	case starlark.Int:
		n, ok := x.Int64()
		if !ok {
			return 0, fmt.Errorf("integer %s is out of range", x.String())
		}
		return float64(n), nil
	case starlark.Float:
		return float64(x), nil
	default:
		return 0, fmt.Errorf("got %s, want int or float", v.Type())
	}
}

// boolValue converts a Starlark bool (or None for optional flags) to bool.
func boolValue(v starlark.Value) (bool, error) {
	switch x := v.(type) {
	case starlark.Bool:
		return bool(x), nil
	case starlark.NoneType:
		return false, nil
	default:
		return false, fmt.Errorf("got %s, want bool", v.Type())
	}
}

// stringValue converts a Starlark string to a Go string.
func stringValue(v starlark.Value) (string, error) {
	s, ok := v.(starlark.String)
	if !ok {
		return "", fmt.Errorf("got %s, want string", v.Type())
	}
	return string(s), nil
}

// secondsToMillis converts a Starlark number of seconds (int or float) to
// integer milliseconds for the Task wait window.
func secondsToMillis(fnName, param string, v starlark.Value) (int, error) {
	sec, err := floatValue(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %s: %w", fnName, param, err)
	}
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0, fmt.Errorf("%s: %s must be a finite number of seconds", fnName, param)
	}
	if sec < 0 {
		return 0, fmt.Errorf("%s: %s must be >= 0, got %v", fnName, param, sec)
	}
	ms := int(math.Round(sec * 1000))
	if ms > maxWaitMS {
		return 0, fmt.Errorf("%s: %s must be <= %d seconds, got %v", fnName, param, maxWaitMS/1000, sec)
	}
	return ms, nil
}

// secondsToDuration converts a Starlark number of seconds to a time.Duration
// with an explicit maximum.
func secondsToDuration(fnName string, v starlark.Value, maxSeconds float64) (float64, error) {
	sec, err := floatValue(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", fnName, err)
	}
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0, fmt.Errorf("%s: seconds must be finite", fnName)
	}
	if sec < 0 {
		return 0, fmt.Errorf("%s: seconds must be >= 0, got %v", fnName, sec)
	}
	if sec > maxSeconds {
		return 0, fmt.Errorf("%s: seconds must be <= %v, got %v", fnName, maxSeconds, sec)
	}
	return sec, nil
}

// stringsDict converts a Starlark dict of strings to map[string]string.
func stringsDict(fnName string, v starlark.Value) (map[string]string, error) {
	if v == nil || v == starlark.None {
		return nil, nil
	}
	d, ok := v.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("%s: headers must be a dict of strings, got %s", fnName, v.Type())
	}
	if d.Len() == 0 {
		return nil, nil
	}
	out := make(map[string]string, d.Len())
	for _, item := range d.Items() {
		key, err := stringValue(item[0])
		if err != nil {
			return nil, fmt.Errorf("%s: header name: %w", fnName, err)
		}
		val, err := stringValue(item[1])
		if err != nil {
			return nil, fmt.Errorf("%s: header %q value: %w", fnName, key, err)
		}
		out[key] = val
	}
	return out, nil
}

// bytesValue converts a Starlark string/bytes/None request body to bytes.
func bytesValue(fnName string, v starlark.Value) ([]byte, error) {
	if v == nil || v == starlark.None {
		return nil, nil
	}
	switch x := v.(type) {
	case starlark.String:
		if x == "" {
			return nil, nil
		}
		return []byte(string(x)), nil
	case starlark.Bytes:
		return []byte(string(x)), nil
	default:
		return nil, fmt.Errorf("%s: body must be a string, got %s", fnName, v.Type())
	}
}

// intListValue converts the expect_status argument to []int. Accepted forms:
// a single int, a list/tuple of ints, or None.
func intListValue(fnName string, v starlark.Value) ([]int, error) {
	if v == nil || v == starlark.None {
		return nil, nil
	}
	if n, ok := v.(starlark.Int); ok {
		i, err := intValue(n)
		if err != nil {
			return nil, fmt.Errorf("%s: expect_status: %w", fnName, err)
		}
		return []int{i}, nil
	}
	seq, ok := v.(starlark.Indexable)
	if !ok {
		return nil, fmt.Errorf("%s: expect_status must be an int or a list of ints, got %s", fnName, v.Type())
	}
	if seq.Len() == 0 {
		return nil, nil
	}
	out := make([]int, 0, seq.Len())
	for i := 0; i < seq.Len(); i++ {
		n, err := intValue(seq.Index(i))
		if err != nil {
			return nil, fmt.Errorf("%s: expect_status[%d]: %w", fnName, i, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// formatFloat formats a float the same way Starlark would print it.
func formatFloat(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// trimSpace is a tiny helper so registration errors read naturally.
func trimSpace(s string) string { return strings.TrimSpace(s) }
