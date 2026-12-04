package store

import (
	"testing"
	"time"

	"crestload/internal/model"
)

func TestScriptCRUD(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := NewScriptID()
	script := model.Script{
		ID:      id,
		Name:    "demo",
		Type:    model.ScriptTypeYAML,
		Content: "version: 1\n",
	}
	if err := s.SaveScript(script); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetScript(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "demo" || got.Hash == "" || got.UpdatedAt.IsZero() {
		t.Fatalf("unexpected script: %+v", got)
	}
	list, err := s.ListScripts()
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	if err := s.DeleteScript(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetScript(id); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestRunLifecycle(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec := RunRecord{
		RunID:     NewRunID(),
		Name:      "demo-run",
		Status:    model.RunStatusRunning,
		StartedAt: time.Now().UTC().Add(-time.Minute),
		Config:    model.RunConfig{Users: 10, SpawnRate: 5, DurationSeconds: 60},
		Script:    model.ScriptInfo{ID: "scr_x", Name: "demo", Type: model.ScriptTypeYAML, Hash: "sha256:x"},
	}
	if err := s.CreateRun(rec, "version: 1\n"); err != nil {
		t.Fatal(err)
	}
	snapshot := model.Snapshot{
		RunID:          rec.RunID,
		Name:           rec.Name,
		Status:         model.RunStatusRunning,
		StartedAt:      rec.StartedAt,
		Config:         rec.Config,
		Script:         rec.Script,
		QPS:            model.Rate{Avg: 12.5, Total: 100},
		TPS:            model.Rate{Avg: 3.5, Total: 20},
		ElapsedSeconds: 8,
	}
	if err := s.AppendSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestSnapshot(rec.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.QPS.Avg != 12.5 || latest.Status != model.RunStatusRunning {
		t.Fatalf("unexpected latest: %+v", latest)
	}
	finished := time.Now().UTC()
	report := model.Report{
		SchemaVersion: 1,
		Snapshot: model.Snapshot{
			RunID:          rec.RunID,
			Name:           rec.Name,
			Status:         model.RunStatusCompleted,
			StartedAt:      rec.StartedAt,
			FinishedAt:     &finished,
			ElapsedSeconds: 60,
			Config:         rec.Config,
			Script:         rec.Script,
			QPS:            model.Rate{Avg: 10, FailureRate: 0.01},
			TPS:            model.Rate{Avg: 2},
			Quality:        model.Quality{HealthState: model.HealthOK},
		},
	}
	if err := s.FinishRun(report); err != nil {
		t.Fatal(err)
	}
	runs, total, err := s.ListRuns(10, 0, model.RunListFilter{})
	if err != nil || total != 1 || len(runs) != 1 {
		t.Fatalf("list runs: %v total=%d runs=%+v", err, total, runs)
	}
	if runs[0].QPS != 10 || runs[0].Status != model.RunStatusCompleted {
		t.Fatalf("unexpected summary: %+v", runs[0])
	}
	if err := s.DeleteRun(rec.RunID); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverInterrupted(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec := RunRecord{
		RunID:     NewRunID(),
		Status:    model.RunStatusRunning,
		StartedAt: time.Now().UTC(),
		Config:    model.RunConfig{Users: 1},
		Script:    model.ScriptInfo{ID: "scr_x", Name: "demo", Type: model.ScriptTypeYAML},
	}
	if err := s.CreateRun(rec, "version: 1\n"); err != nil {
		t.Fatal(err)
	}
	ids, err := s.RecoverInterrupted(time.Now().UTC())
	if err != nil || len(ids) != 1 {
		t.Fatalf("recover: %v %v", err, ids)
	}
	meta, err := s.GetRunMeta(rec.RunID)
	if err != nil || meta.Status != model.RunStatusInterrupted || meta.FinishedAt == nil {
		t.Fatalf("meta after recover: %+v %v", meta, err)
	}
}
