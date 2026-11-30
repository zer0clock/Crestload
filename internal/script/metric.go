package script

import (
	"fmt"
	"regexp"

	"go.starlark.net/starlark"
)

var customMetricNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)

// metricNamespace exposes metric.counter/gauge/trend.
type metricNamespace struct{}

var metricNamespaceValue = metricNamespace{}

func (metricNamespace) String() string        { return "<metric>" }
func (metricNamespace) Type() string          { return "metric" }
func (metricNamespace) Freeze()               { _ = metricNamespace{} }
func (metricNamespace) Truth() starlark.Bool  { return starlark.True }
func (metricNamespace) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: metric") }

func (metricNamespace) AttrNames() []string { return []string{"counter", "gauge", "trend"} }

func (metricNamespace) Attr(name string) (starlark.Value, error) {
	switch name {
	case "counter", "gauge", "trend":
	default:
		return nil, nil
	}
	kind := name
	return starlark.NewBuiltin("metric."+name, func(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var metricName string
		if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "name", &metricName); err != nil {
			return nil, err
		}
		if !customMetricNameRe.MatchString(metricName) {
			return nil, fmt.Errorf("%s: invalid metric name %q", fn.Name(), metricName)
		}
		return &metricValue{name: metricName, kind: kind}, nil
	}), nil
}

// metricValue is a user-defined metric handle. It carries only identity; the
// current VU host is resolved when add() runs.
type metricValue struct {
	name string
	kind string
}

func (m *metricValue) String() string        { return fmt.Sprintf("metric(%s:%s)", m.kind, m.name) }
func (m *metricValue) Type() string          { return "metric" }
func (m *metricValue) Freeze()               { _ = m }
func (m *metricValue) Truth() starlark.Bool  { return starlark.True }
func (m *metricValue) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: metric") }

func (m *metricValue) AttrNames() []string { return []string{"add"} }

func (m *metricValue) Attr(name string) (starlark.Value, error) {
	if name != "add" {
		return nil, nil
	}
	return starlark.NewBuiltin("metric."+m.kind+".add", func(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		vu, err := execHostOf(thread, fn.Name())
		if err != nil {
			return nil, err
		}
		if vu.host == nil {
			return nil, fmt.Errorf("%s: no exec.Host available", fn.Name())
		}
		var raw starlark.Value
		if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "value", &raw); err != nil {
			return nil, err
		}
		value, ok := starlark.AsFloat(raw)
		if !ok {
			return nil, fmt.Errorf("%s: value must be a number, got %s", fn.Name(), raw.Type())
		}
		vu.host.RecordCustom(m.name, m.kind, value)
		return starlark.None, nil
	}), nil
}
