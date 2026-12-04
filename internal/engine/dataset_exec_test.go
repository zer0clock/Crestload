package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"crestload/internal/dataset"
	"crestload/internal/scenario"
)

func TestExecutorInjectsDatasetVariables(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	urlTemplate, err := scenario.CompileTemplate("/ok/{{data.users.id}}")
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{
		Name: "f", Weight: 1,
		Steps: []scenario.Step{&scenario.RequestStep{Name: "get", Method: http.MethodGet, URL: urlTemplate}},
	}}}
	cfg := loadCfg(t)
	cfg.DurationSeconds = 1
	cfg.Users = 2
	cfg.Normalize()
	factory := NewYAMLFactory(scn, cfg, nil, "run-dataset", srv.URL)
	pool, err := dataset.New("users", []string{"id"}, []dataset.Row{{"id": "7"}, {"id": "8"}}, "shared", "loop")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	factory.SetDatasets([]*dataset.Pool{pool})
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "ds", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) == 0 {
		t.Fatal("no requests ran")
	}
	seen := map[string]bool{}
	for _, path := range paths {
		seen[path] = true
	}
	if !seen["/ok/7"] || !seen["/ok/8"] {
		t.Fatalf("dataset values not rendered into paths: %v", paths)
	}
	rec.mu.Lock()
	errorCount := len(rec.errors)
	rec.mu.Unlock()
	if errorCount != 0 {
		t.Fatalf("unexpected errors: %+v", rec.errors)
	}
	if reqs, _ := rec.count(); reqs == 0 {
		t.Fatal("no request metrics recorded")
	}
}

func TestExecutorDatasetExhaustionRecordsScriptError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	urlTemplate, _ := scenario.CompileTemplate("/ok")
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{
		Name: "f", Weight: 1,
		Steps: []scenario.Step{&scenario.RequestStep{Name: "get", Method: http.MethodGet, URL: urlTemplate}},
	}}}
	cfg := loadCfg(t)
	cfg.DurationSeconds = 1
	cfg.Users = 1
	cfg.Normalize()
	factory := NewYAMLFactory(scn, cfg, nil, "run-empty", srv.URL)
	pool, err := dataset.New("empty", []string{"id"}, nil, "unique", "loop")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	factory.SetDatasets([]*dataset.Pool{pool})
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "dse", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rec.mu.Lock()
	datasetErrors := rec.errors["dataset"]
	rec.mu.Unlock()
	if datasetErrors == 0 {
		t.Fatalf("dataset exhaustion not recorded: %+v", rec.errors)
	}
}
