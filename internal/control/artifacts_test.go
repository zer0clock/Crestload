package control

import (
	"errors"
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/store"
)

type summaryRuntime struct {
	fakeRuntime
	artifacts map[string]string
	err       error
}

func (s summaryRuntime) RenderSummary() (map[string]string, error) {
	return s.artifacts, s.err
}

func testArtifactManager(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	m, err := New(Deps{
		Store:        st,
		NewCollector: func(CollectorOptions) Collector { return newFakeCollector() },
		NewHealth:    func(HealthOptions) HealthMonitor { return fakeHealth{} },
		Logger:       quietLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := st.CreateRun(store.RunRecord{SchemaVersion: 1, RunID: "run_art", Status: model.RunStatusRunning, StartedAt: time.Now()}, "v"); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	return m, st
}

func TestCollectArtifacts(t *testing.T) {
	m, st := testArtifactManager(t)
	rs := &runState{id: "run_art", rt: summaryRuntime{artifacts: map[string]string{
		"summary.md": "hello",
		"junit.xml":  "<xml/>",
	}}}
	report := model.Report{Snapshot: model.Snapshot{RunID: "run_art"}}
	m.collectArtifacts(rs, &report)
	if len(report.Artifacts) != 2 || report.Artifacts[0] != "junit.xml" {
		t.Fatalf("artifacts = %+v", report.Artifacts)
	}
	stored, err := st.ReadArtifacts("run_art")
	if err != nil || string(stored["summary.md"]) != "hello" {
		t.Fatalf("stored = %v %v", stored, err)
	}
	got, err := m.Artifacts("run_art")
	if err != nil || len(got) != 2 {
		t.Fatalf("manager artifacts = %v %v", got, err)
	}
}

func TestCollectArtifactsErrors(t *testing.T) {
	m, _ := testArtifactManager(t)
	rs := &runState{id: "run_art", rt: summaryRuntime{err: errors.New("summary boom")}}
	report := model.Report{Snapshot: model.Snapshot{RunID: "run_art"}}
	m.collectArtifacts(rs, &report)
	if len(report.Artifacts) != 0 || len(report.Quality.Notes) != 1 {
		t.Fatalf("error report = %+v", report)
	}
	badName := &runState{id: "run_art", rt: summaryRuntime{artifacts: map[string]string{"../escape": "x"}}}
	report = model.Report{}
	m.collectArtifacts(badName, &report)
	if len(report.Artifacts) != 0 {
		t.Fatalf("bad artifact stored: %+v", report.Artifacts)
	}
	noStore, err := New(Deps{
		NewCollector: func(CollectorOptions) Collector { return newFakeCollector() },
		NewHealth:    func(HealthOptions) HealthMonitor { return fakeHealth{} },
		Logger:       quietLogger(),
	})
	if err != nil {
		t.Fatalf("New no store: %v", err)
	}
	if got, err := noStore.Artifacts("run_x"); err != nil || got != nil {
		t.Fatalf("no-store artifacts = %v %v", got, err)
	}
	noStore.collectArtifacts(&runState{id: "run_x", rt: summaryRuntime{artifacts: map[string]string{"a": "b"}}}, &model.Report{})
}
