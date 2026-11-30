package metrics

import (
	"fmt"
	"testing"
)

// TestCreateErrorAggregateReusesExisting covers the double-checked path under
// the write lock: a class created by another goroutine must not be duplicated.
func TestCreateErrorAggregateReusesExisting(t *testing.T) {
	collector, _ := newTestCollector(t)
	key := errorKey{class: "boom", side: "generator"}

	collector.errorsMu.Lock()
	first := collector.createErrorAggregate(key)
	second := collector.createErrorAggregate(key)
	collector.errorsMu.Unlock()

	if first != second {
		t.Fatalf("createErrorAggregate returned different aggregates for one key")
	}
	if len(collector.errorKeys) != 1 {
		t.Fatalf("errorKeys = %d, want 1", len(collector.errorKeys))
	}
}

// TestCreateErrorAggregateOverflows covers the class budget and the single
// overflow bucket that absorbs everything beyond it.
func TestCreateErrorAggregateOverflows(t *testing.T) {
	collector, _ := newTestCollector(t)
	collector.errorsMu.Lock()
	defer collector.errorsMu.Unlock()

	for index := 0; index < maxRealErrorClasses; index++ {
		collector.createErrorAggregate(errorKey{class: fmt.Sprintf("class-%02d", index), side: "generator"})
	}
	first := collector.createErrorAggregate(errorKey{class: "overflow-a", side: "generator"})
	second := collector.createErrorAggregate(errorKey{class: "overflow-b", side: "generator"})

	if first != second {
		t.Fatalf("overflow aggregates differ, want one shared bucket")
	}
	if first.class != otherMetricName {
		t.Fatalf("overflow class = %q, want %q", first.class, otherMetricName)
	}
	if first.message == "" {
		t.Fatalf("overflow message is empty, want an explanation")
	}
	if len(collector.errors) != maxRealErrorClasses {
		t.Fatalf("errors = %d, want %d", len(collector.errors), maxRealErrorClasses)
	}
}
