package script

import (
	"strings"
	"testing"

	"go.starlark.net/starlark"
)

func TestMetricCustomSamples(t *testing.T) {
	src := `
orders = metric.counter("orders")
latency = metric.trend("checkout_latency")
depth = metric.gauge("queue_depth")

def task(ctx):
    orders.add(1)
    orders.add(2)
    latency.add(12.5)
    depth.add(7)
add_task("task", task)
`
	prog := compileOK(t, src, Options{Filename: "metric.star"})
	host := newFakeHost(1)
	vu := newStartedVU(t, prog, host)
	if err := vu.Iterate(t.Context()); err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	records := host.customRecords()
	if len(records) != 4 {
		t.Fatalf("records = %+v", records)
	}
	want := []customRecord{
		{name: "orders", kind: "counter", value: 1},
		{name: "orders", kind: "counter", value: 2},
		{name: "checkout_latency", kind: "trend", value: 12.5},
		{name: "queue_depth", kind: "gauge", value: 7},
	}
	for i, record := range records {
		if record != want[i] {
			t.Fatalf("record[%d] = %+v, want %+v", i, record, want[i])
		}
	}
}

func TestMetricRegistrationPhaseRejected(t *testing.T) {
	src := `
counter = metric.counter("x")
counter.add(1)
`
	if _, err := Compile(src, Options{}); err == nil || !strings.Contains(err.Error(), "registration phase") {
		t.Fatalf("registration add err = %v", err)
	}
}

func TestMetricInvalidNameAndArgs(t *testing.T) {
	if _, err := Compile("m = metric.counter('bad name')", Options{}); err == nil || !strings.Contains(err.Error(), "invalid metric name") {
		t.Fatalf("invalid name err = %v", err)
	}
	if _, err := Compile("m = metric.counter()", Options{}); err == nil {
		t.Fatal("missing name accepted")
	}
	src := `
m = metric.counter("x")
def task():
    m.add("nope")
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	vu := newStartedVU(t, prog, newFakeHost(1))
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "value") {
		t.Fatalf("bad arg err = %v", err)
	}
}

func TestMetricMissingValueArg(t *testing.T) {
	src := `
m = metric.counter("x")
def task():
    m.add()
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	vu := newStartedVU(t, prog, newFakeHost(1))
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "value") {
		t.Fatalf("missing arg err = %v", err)
	}
}

func TestMetricNoHost(t *testing.T) {
	src := `
m = metric.counter("x")
def task():
    m.add(1)
add_task("task", task)
`
	prog := compileOK(t, src, Options{})
	vu := prog.NewVU(nil)
	if err := vu.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := vu.Iterate(t.Context()); err == nil || !strings.Contains(err.Error(), "no exec.Host") {
		t.Fatalf("nil host err = %v", err)
	}
}

func TestMetricNamespaceValue(t *testing.T) {
	namespace := metricNamespaceValue
	if namespace.String() != "<metric>" || namespace.Type() != "metric" {
		t.Fatalf("namespace identity = %q/%q", namespace.String(), namespace.Type())
	}
	namespace.Freeze()
	if namespace.Truth() != starlark.True {
		t.Fatal("namespace truth")
	}
	if _, err := namespace.Hash(); err == nil {
		t.Fatal("namespace hashable")
	}
	if names := namespace.AttrNames(); len(names) != 3 {
		t.Fatalf("attrs = %v", names)
	}
	for _, name := range []string{"counter", "gauge", "trend"} {
		if value, err := namespace.Attr(name); err != nil || value == nil {
			t.Fatalf("attr %s = %v %v", name, value, err)
		}
	}
	if value, err := namespace.Attr("missing"); err != nil || value != nil {
		t.Fatalf("missing attr = %v %v", value, err)
	}
}

func TestMetricValueMethods(t *testing.T) {
	value := &metricValue{name: "x", kind: "gauge"}
	if value.String() != "metric(gauge:x)" || value.Type() != "metric" {
		t.Fatalf("value identity = %q/%q", value.String(), value.Type())
	}
	value.Freeze()
	if value.Truth() != starlark.True {
		t.Fatal("value truth")
	}
	if _, err := value.Hash(); err == nil {
		t.Fatal("value hashable")
	}
	if names := value.AttrNames(); len(names) != 1 || names[0] != "add" {
		t.Fatalf("value attrs = %v", names)
	}
	if attr, err := value.Attr("missing"); err != nil || attr != nil {
		t.Fatalf("missing attr = %v %v", attr, err)
	}
	attr, err := value.Attr("add")
	if err != nil || attr == nil {
		t.Fatalf("add attr = %v %v", attr, err)
	}
}
