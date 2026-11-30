package engine

import (
	"sync"
	"testing"
)

type customRecorder struct {
	fakeRecorder
	mu     sync.Mutex
	values []float64
	kinds  []string
}

func (c *customRecorder) RecordCustom(name, kind string, value float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kinds = append(c.kinds, kind)
	c.values = append(c.values, value)
}

func TestHostRecordsCustomMetrics(t *testing.T) {
	rec := &customRecorder{}
	eng, err := New(Config{RunID: "custom", RunConfig: loadCfg(t), Factory: idleFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	host := newVUHost(eng, 1)
	host.RecordCustom("orders", "counter", 2)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.values) != 1 || rec.values[0] != 2 || rec.kinds[0] != "counter" {
		t.Fatalf("custom records = %+v/%+v", rec.values, rec.kinds)
	}
}

func TestHostCustomMetricWithoutRecorder(t *testing.T) {
	eng, err := New(Config{RunID: "custom2", RunConfig: loadCfg(t), Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	newVUHost(eng, 1).RecordCustom("x", "gauge", 1)
}
