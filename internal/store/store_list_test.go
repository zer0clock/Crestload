package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestListRunsPaginationAndSummaries(t *testing.T) {
	s, root := newTestStore(t)
	for _, id := range []string{"run_a", "run_b", "run_c"} {
		if err := s.CreateRun(testRunRecord(id, model.RunStatusCompleted), "v"); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := s.ListRuns(2, 0, model.RunListFilter{})
	if err != nil || total != 3 || len(items) != 2 {
		t.Fatalf("ListRuns(2,0) = %d/%d, %v", len(items), total, err)
	}
	if items[0].RunID != "run_c" || items[1].RunID != "run_b" {
		t.Fatalf("ListRuns order = %q,%q", items[0].RunID, items[1].RunID)
	}
	if items, total, err = s.ListRuns(10, 3, model.RunListFilter{}); err != nil || total != 3 || len(items) != 0 {
		t.Fatalf("ListRuns offset past end = %d/%d, %v", len(items), total, err)
	}
	if items, _, err = s.ListRuns(-1, -1, model.RunListFilter{}); err != nil || len(items) != 3 {
		t.Fatalf("ListRuns defaults = %d, %v", len(items), err)
	}
	if items, _, err = s.ListRuns(1000, 0, model.RunListFilter{}); err != nil || len(items) != 3 {
		t.Fatalf("ListRuns limit clamp = %d, %v", len(items), err)
	}

	// A report-backed summary carries rates, quality and the report name.
	finished := time.Now().UTC()
	report := model.Report{SchemaVersion: 1, Snapshot: model.Snapshot{
		RunID: "run_a", Name: "report-name", Status: model.RunStatusCompleted,
		FinishedAt: &finished, ElapsedSeconds: 12,
		QPS: model.Rate{Avg: 5, FailureRate: 0.25}, TPS: model.Rate{Avg: 2},
		Quality: model.Quality{GeneratorLimited: true},
	}}
	if err := s.FinishRun(report); err != nil {
		t.Fatal(err)
	}
	// A snapshot-backed summary carries the live rates and health state.
	if err := s.AppendSnapshot(model.Snapshot{
		RunID: "run_b", Status: model.RunStatusRunning, ElapsedSeconds: 4,
		QPS: model.Rate{Avg: 7, FailureRate: 0.5}, TPS: model.Rate{Avg: 1},
		Quality: model.Quality{HealthState: model.HealthWarn},
	}); err != nil {
		t.Fatal(err)
	}
	// A run dir without metadata is counted but skipped in the page.
	if err := os.MkdirAll(filepath.Join(root, "runs", "run_dead"), 0o755); err != nil {
		t.Fatal(err)
	}
	items, total, err = s.ListRuns(10, 0, model.RunListFilter{})
	if err != nil || total != 4 || len(items) != 3 {
		t.Fatalf("ListRuns with broken run = %d/%d, %v", len(items), total, err)
	}
	byID := map[string]model.RunSummary{}
	for _, item := range items {
		byID[item.RunID] = item
	}
	reportSummary := byID["run_a"]
	if reportSummary.QPS != 5 || reportSummary.DurationSeconds != 12 || reportSummary.GeneratorLimited != true ||
		reportSummary.HealthState != model.HealthOK || reportSummary.Name != "report-name" || reportSummary.FinishedAt == nil {
		t.Fatalf("report summary = %+v", reportSummary)
	}
	snapshotSummary := byID["run_b"]
	if snapshotSummary.QPS != 7 || snapshotSummary.TPS != 1 || snapshotSummary.DurationSeconds != 4 ||
		snapshotSummary.FailureRate != 0.5 || snapshotSummary.HealthState != model.HealthWarn {
		t.Fatalf("snapshot summary = %+v", snapshotSummary)
	}
	if _, err := s.runSummary("missing"); err == nil {
		t.Fatal("runSummary(missing) must fail")
	}

	s2, root2 := newTestStore(t)
	if err := os.RemoveAll(filepath.Join(root2, "runs")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "runs"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s2.ListRuns(10, 0, model.RunListFilter{}); err == nil {
		t.Fatal("ListRuns with a broken runs dir must fail")
	}
}

func TestDeleteRunNotFound(t *testing.T) {
	s, root := newTestStore(t)
	if err := s.DeleteRun(NewRunID()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteRun(missing) error = %v", err)
	}
	id := NewRunID()
	if err := s.CreateRun(testRunRecord(id, model.RunStatusCompleted), "v"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRun(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "runs", id)); !os.IsNotExist(err) {
		t.Fatalf("run dir still present: %v", err)
	}
}

func TestRecoverInterruptedVariants(t *testing.T) {
	s, root := newTestStore(t)
	now := time.Now().UTC()
	if err := os.WriteFile(filepath.Join(root, "runs", "stray.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "runs", "run_nometa"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateRun(testRunRecord("run_done", model.RunStatusCompleted), "v"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateRun(testRunRecord("run_live", model.RunStatusRunning), "v"); err != nil {
		t.Fatal(err)
	}
	ids, err := s.RecoverInterrupted(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "run_live" {
		t.Fatalf("RecoverInterrupted ids = %v", ids)
	}
	rec, err := s.GetRunMeta("run_live")
	if err != nil || rec.Status != model.RunStatusInterrupted || rec.FinishedAt == nil {
		t.Fatalf("recovered meta = %+v, %v", rec, err)
	}

	s2, root2 := newTestStore(t)
	if err := os.RemoveAll(filepath.Join(root2, "runs")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "runs"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.RecoverInterrupted(now); err == nil {
		t.Fatal("RecoverInterrupted with a broken runs dir must fail")
	}

	s3, _ := newTestStore(t)
	if err := s3.CreateRun(testRunRecord("run_blocked", model.RunStatusStarting), "v"); err != nil {
		t.Fatal(err)
	}
	oldRename := renameFile
	renameFile = func(string, string) error { return errors.New("rename blocked") }
	ids, err = s3.RecoverInterrupted(now)
	renameFile = oldRename
	if err != nil || len(ids) != 0 {
		t.Fatalf("RecoverInterrupted with failing status write = %v, %v", ids, err)
	}
}
