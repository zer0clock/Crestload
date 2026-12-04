package store

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func writeBlockedDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "block"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCreateRunDefaultsAndFailures(t *testing.T) {
	s, root := newTestStore(t)
	id := NewRunID()
	if err := s.CreateRun(RunRecord{RunID: id}, "version: 1\n"); err != nil {
		t.Fatal(err)
	}
	rec, err := s.GetRunMeta(id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.SchemaVersion != 1 || rec.StartedAt.IsZero() || rec.RunID != id {
		t.Fatalf("CreateRun defaults not applied: %+v", rec)
	}
	if data, err := os.ReadFile(filepath.Join(root, "runs", id, "script.txt")); err != nil || string(data) != "version: 1\n" {
		t.Fatalf("script snapshot = %q, %v", data, err)
	}

	blockedID := NewRunID()
	if err := os.WriteFile(filepath.Join(root, "runs", blockedID), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateRun(RunRecord{RunID: blockedID}, "v"); err == nil {
		t.Fatal("CreateRun with a file occupying the run dir must fail")
	}

	scriptID := NewRunID()
	writeBlockedDir(t, filepath.Join(root, "runs", scriptID, "script.txt"))
	if err := s.CreateRun(RunRecord{RunID: scriptID}, "v"); err == nil {
		t.Fatal("CreateRun with a blocked script snapshot must fail")
	}

	metaID := NewRunID()
	writeBlockedDir(t, filepath.Join(root, "runs", metaID, "meta.json"))
	if err := s.CreateRun(RunRecord{RunID: metaID}, "v"); err == nil {
		t.Fatal("CreateRun with a blocked meta file must fail")
	}
}

func TestGetRunMetaErrors(t *testing.T) {
	s, root := newTestStore(t)
	if _, err := s.GetRunMeta(NewRunID()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetRunMeta(missing) error = %v", err)
	}
	corruptID := NewRunID()
	if err := os.MkdirAll(filepath.Join(root, "runs", corruptID), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "runs", corruptID, "meta.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetRunMeta(corruptID); err == nil {
		t.Fatal("GetRunMeta(corrupt) must fail")
	}
	dirID := NewRunID()
	if err := os.MkdirAll(filepath.Join(root, "runs", dirID, "meta.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetRunMeta(dirID); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("GetRunMeta(dir meta) error = %v", err)
	}
}

func TestUpdateRunStatusFailure(t *testing.T) {
	s, _ := newTestStore(t)
	if err := s.UpdateRunStatus(NewRunID(), model.RunStatusCompleted, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateRunStatus(missing) error = %v", err)
	}
	id := NewRunID()
	if err := s.CreateRun(testRunRecord(id, model.RunStatusRunning), "v"); err != nil {
		t.Fatal(err)
	}
	oldRename := renameFile
	renameFile = func(string, string) error { return errors.New("rename blocked") }
	defer func() { renameFile = oldRename }()
	finished := time.Now().UTC()
	if err := s.UpdateRunStatus(id, model.RunStatusCompleted, &finished); err == nil {
		t.Fatal("UpdateRunStatus must surface the atomic write failure")
	}
}

func TestAppendSnapshotErrors(t *testing.T) {
	s, _ := newTestStore(t)
	if err := s.AppendSnapshot(model.Snapshot{RunID: NewRunID()}); err == nil {
		t.Fatal("AppendSnapshot without a run dir must fail")
	}
	bad := model.Snapshot{RunID: NewRunID()}
	bad.QPS.Avg = math.NaN()
	if err := s.AppendSnapshot(bad); err == nil || !strings.Contains(err.Error(), "NaN") {
		t.Fatalf("AppendSnapshot(NaN) error = %v", err)
	}
}

func TestFinishRunErrors(t *testing.T) {
	s, root := newTestStore(t)
	if err := s.FinishRun(model.Report{Snapshot: model.Snapshot{RunID: NewRunID()}}); err == nil {
		t.Fatal("FinishRun for a missing run must fail")
	}
	id := NewRunID()
	if err := s.CreateRun(testRunRecord(id, model.RunStatusRunning), "v"); err != nil {
		t.Fatal(err)
	}
	writeBlockedDir(t, filepath.Join(root, "runs", id, "report.json"))
	if err := s.FinishRun(model.Report{Snapshot: model.Snapshot{RunID: id}}); err == nil {
		t.Fatal("FinishRun with a blocked report must fail")
	}
	// A stored report whose metadata disappeared fails at the status update.
	metaGoneID := NewRunID()
	if err := s.CreateRun(testRunRecord(metaGoneID, model.RunStatusRunning), "v"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "runs", metaGoneID, "meta.json")); err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC()
	if err := s.FinishRun(model.Report{Snapshot: model.Snapshot{
		RunID: metaGoneID, Status: model.RunStatusCompleted, FinishedAt: &finished,
	}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FinishRun without meta error = %v", err)
	}
}

func TestGetReportErrors(t *testing.T) {
	s, root := newTestStore(t)
	if _, err := s.GetReport(NewRunID()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetReport(missing) error = %v", err)
	}
	id := NewRunID()
	if err := os.MkdirAll(filepath.Join(root, "runs", id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "runs", id, "report.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetReport(id); err == nil {
		t.Fatal("GetReport(corrupt) must fail")
	}
	dirID := NewRunID()
	if err := os.MkdirAll(filepath.Join(root, "runs", dirID, "report.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetReport(dirID); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("GetReport(dir) error = %v", err)
	}
}

func TestLatestSnapshotPrecedence(t *testing.T) {
	s, root := newTestStore(t)
	reportID := NewRunID()
	if err := s.CreateRun(testRunRecord(reportID, model.RunStatusRunning), "v"); err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC()
	report := model.Report{SchemaVersion: 1, Snapshot: model.Snapshot{
		RunID: reportID, Status: model.RunStatusCompleted, FinishedAt: &finished,
		QPS: model.Rate{Avg: 9}, Series: []model.SeriesPoint{{T: 1}, {T: 2}},
	}}
	if err := s.FinishRun(report); err != nil {
		t.Fatal(err)
	}
	snap, err := s.LatestSnapshot(reportID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != model.RunStatusCompleted || snap.QPS.Avg != 9 || len(snap.Series) != 2 {
		t.Fatalf("LatestSnapshot(report) = %+v", snap)
	}

	snapID := NewRunID()
	if err := s.CreateRun(testRunRecord(snapID, model.RunStatusRunning), "v"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendSnapshot(model.Snapshot{RunID: snapID, Status: model.RunStatusRunning, QPS: model.Rate{Avg: 3}}); err != nil {
		t.Fatal(err)
	}
	appendLine(t, filepath.Join(root, "runs", snapID, "snapshots.ndjson"), "{not json\n")
	appendLine(t, filepath.Join(root, "runs", snapID, "snapshots.ndjson"), "{\"run_id\":\""+snapID+"\",\"qps\":{\"avg\":4.5}}\n")
	latest, err := s.LatestSnapshot(snapID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.QPS.Avg != 4.5 {
		t.Fatalf("LatestSnapshot must skip corrupt lines: %+v", latest)
	}

	metaID := NewRunID()
	if err := s.CreateRun(RunRecord{RunID: metaID, Name: "meta-only", Status: model.RunStatusInterrupted,
		Config: model.RunConfig{Users: 4}, Script: model.ScriptInfo{Name: "s"}}, "v"); err != nil {
		t.Fatal(err)
	}
	metaSnap, err := s.LatestSnapshot(metaID)
	if err != nil {
		t.Fatal(err)
	}
	if metaSnap.RunID != metaID || metaSnap.Name != "meta-only" || metaSnap.Config.Users != 4 || metaSnap.Status != model.RunStatusInterrupted {
		t.Fatalf("LatestSnapshot(meta) = %+v", metaSnap)
	}
	if _, err := s.LatestSnapshot(NewRunID()); err == nil {
		t.Fatal("LatestSnapshot for a missing run must fail")
	}
}

func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
