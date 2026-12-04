package metrics

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestCollectorConcurrentUse(t *testing.T) {
	collector, base := newTestCollector(t)
	const (
		goroutines = 8
		iterations = 300
	)
	outcomes := []model.Outcome{model.OutcomeSuccess, model.OutcomeTargetError, model.OutcomeGeneratorError}
	var wait sync.WaitGroup
	for goroutine := 0; goroutine < goroutines; goroutine++ {
		wait.Add(1)
		go func(id int) {
			defer wait.Done()
			for iteration := 0; iteration < iterations; iteration++ {
				outcome := outcomes[iteration%len(outcomes)]
				collector.RecordRequest(fmt.Sprintf("req-%d", iteration%10), outcome,
					time.Duration(iteration%100)*time.Microsecond, int64(iteration), int64(iteration), "")
				collector.RecordTransaction(fmt.Sprintf("tx-%d", iteration%5), outcome,
					time.Duration(iteration%50)*time.Microsecond)
				collector.RecordError(fmt.Sprintf("err-%d", iteration%20), "request", "boom", "")
				collector.SetUsers(model.UsersSnapshot{Target: 100, Active: id*10 + iteration%10})
			}
		}(goroutine)
	}
	wait.Add(1)
	go func() {
		defer wait.Done()
		for step := 1; step <= 50; step++ {
			now := base.Add(time.Duration(step) * time.Second)
			collector.Tick(now, model.GeneratorSnapshot{State: model.HealthOK})
			_ = collector.Snapshot(now, step%2 == 0)
			_ = collector.Series()
		}
	}()
	wait.Wait()

	const expectedTotal = goroutines * iterations
	snapshot := collector.FinalSnapshot(base.Add(100 * time.Second))
	if snapshot.QPS.Total != expectedTotal {
		t.Fatalf("QPS.Total = %d, want %d", snapshot.QPS.Total, expectedTotal)
	}
	var counted int64
	for _, stats := range snapshot.Requests {
		counted += stats.Total
		if stats.Total != stats.Success+stats.TargetErrors+stats.GeneratorErrors {
			t.Fatalf("inconsistent stats: %+v", stats)
		}
	}
	if counted != expectedTotal {
		t.Fatalf("sum of request totals = %d, want %d", counted, expectedTotal)
	}
	if snapshot.QPS.Success+snapshot.QPS.TargetErrors+snapshot.QPS.GeneratorErrors != expectedTotal {
		t.Fatalf("outcome counts do not add up: %+v", snapshot.QPS)
	}
}
