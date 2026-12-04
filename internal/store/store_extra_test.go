package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatalf("New(%q): %v", root, err)
	}
	return s, root
}

func testScript(id string) model.Script {
	return model.Script{ID: id, Name: "demo-" + id, Type: model.ScriptTypeYAML, Content: "version: 1\n"}
}

func testRunRecord(id string, status model.RunStatus) RunRecord {
	return RunRecord{
		RunID: id, Name: "run-" + id, Status: status,
		StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Config:    model.RunConfig{Users: 7},
		Script:    model.ScriptInfo{ID: "scr_1", Name: "demo", Type: model.ScriptTypeYAML, Hash: "sha256:x"},
	}
}

func TestNewValidationAndRoot(t *testing.T) {
	if _, err := New(""); err == nil || !strings.Contains(err.Error(), "empty data dir") {
		t.Fatalf("New(\"\") error = %v", err)
	}
	blocked := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(blocked); err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Fatalf("New(file) error = %v", err)
	}
	s, root := newTestStore(t)
	if s.Root() != root {
		t.Fatalf("Root = %q, want %q", s.Root(), root)
	}
	for _, sub := range []string{"scripts", "runs", "tmp"} {
		info, err := os.Stat(filepath.Join(root, sub))
		if err != nil || !info.IsDir() {
			t.Fatalf("data subdir %q missing: %v", sub, err)
		}
	}
}

func TestInvalidIDsRejected(t *testing.T) {
	s, _ := newTestStore(t)
	bad := []string{"", "..", "a/b", "x y", "dir..name", strings.Repeat("a", 81)}
	for _, id := range bad {
		if err := s.SaveScript(testScript(id)); err == nil {
			t.Fatalf("SaveScript(%q) accepted an invalid id", id)
		}
		if _, err := s.GetScript(id); err == nil {
			t.Fatalf("GetScript(%q) accepted an invalid id", id)
		}
		if err := s.DeleteScript(id); err == nil {
			t.Fatalf("DeleteScript(%q) accepted an invalid id", id)
		}
		if err := s.CreateRun(RunRecord{RunID: id}, "v"); err == nil {
			t.Fatalf("CreateRun(%q) accepted an invalid id", id)
		}
		if _, err := s.GetRunMeta(id); err == nil {
			t.Fatalf("GetRunMeta(%q) accepted an invalid id", id)
		}
		if err := s.UpdateRunStatus(id, model.RunStatusCompleted, nil); err == nil {
			t.Fatalf("UpdateRunStatus(%q) accepted an invalid id", id)
		}
		if err := s.AppendSnapshot(model.Snapshot{RunID: id}); err == nil {
			t.Fatalf("AppendSnapshot(%q) accepted an invalid id", id)
		}
		if err := s.FinishRun(model.Report{Snapshot: model.Snapshot{RunID: id}}); err == nil {
			t.Fatalf("FinishRun(%q) accepted an invalid id", id)
		}
		if _, err := s.GetReport(id); err == nil {
			t.Fatalf("GetReport(%q) accepted an invalid id", id)
		}
		if err := s.DeleteRun(id); err == nil {
			t.Fatalf("DeleteRun(%q) accepted an invalid id", id)
		}
	}
}

func TestSaveScriptRequiresFields(t *testing.T) {
	s, _ := newTestStore(t)
	missing := []model.Script{
		{ID: NewScriptID()},
		{ID: NewScriptID(), Name: "n"},
		{ID: NewScriptID(), Name: "n", Type: model.ScriptTypeYAML},
		{ID: NewScriptID(), Type: model.ScriptTypeYAML, Content: "x"},
	}
	for _, script := range missing {
		if err := s.SaveScript(script); err == nil || !strings.Contains(err.Error(), "required") {
			t.Fatalf("SaveScript(%+v) error = %v", script, err)
		}
	}
}

func TestSaveScriptWriteFailure(t *testing.T) {
	s, root := newTestStore(t)
	id := NewScriptID()
	blockDir := filepath.Join(root, "scripts", id+".json")
	if err := os.MkdirAll(blockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blockDir, "block"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveScript(testScript(id)); err == nil {
		t.Fatal("SaveScript over a non-empty directory must fail")
	}
}

func TestScriptReadAndDeleteErrors(t *testing.T) {
	s, root := newTestStore(t)
	corruptID := NewScriptID()
	if err := os.WriteFile(filepath.Join(root, "scripts", corruptID+".json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetScript(corruptID); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("GetScript(corrupt) error = %v", err)
	}
	dirID := NewScriptID()
	if err := os.MkdirAll(filepath.Join(root, "scripts", dirID+".json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetScript(dirID); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("GetScript(dir) error = %v", err)
	}
	if err := s.DeleteScript(NewScriptID()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteScript(missing) error = %v", err)
	}
}

func TestListScriptsSkipsAndSorts(t *testing.T) {
	s, root := newTestStore(t)
	first := testScript(NewScriptID())
	if err := s.SaveScript(first); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	second := testScript(NewScriptID())
	if err := s.SaveScript(second); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts", "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "bad.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListScripts()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("ListScripts len = %d, want 2: %+v", len(list), list)
	}
	if list[0].ID != second.ID || list[1].ID != first.ID {
		t.Fatalf("ListScripts order = %q,%q want %q,%q", list[0].ID, list[1].ID, second.ID, first.ID)
	}
	if list[0].Hash == "" || list[0].UpdatedAt.IsZero() {
		t.Fatalf("script meta incomplete: %+v", list[0])
	}

	s2, root2 := newTestStore(t)
	if err := os.RemoveAll(filepath.Join(root2, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "scripts"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.ListScripts(); err == nil {
		t.Fatal("ListScripts with a broken scripts dir must fail")
	}
}

func TestNewIDsAndHash(t *testing.T) {
	date := time.Now().Format("20060102")
	scriptID := NewScriptID()
	if !strings.HasPrefix(scriptID, "scr_"+date+"_") || len(scriptID) != len("scr_")+8+1+12 {
		t.Fatalf("NewScriptID = %q", scriptID)
	}
	if other := NewScriptID(); other == scriptID {
		t.Fatalf("NewScriptID repeated %q", scriptID)
	}
	runID := NewRunID()
	if !strings.HasPrefix(runID, "run_"+date+"_") || len(runID) != len("run_")+8+1+6+1+10 {
		t.Fatalf("NewRunID = %q", runID)
	}
	want := "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got := HashContent("hello"); got != want {
		t.Fatalf("HashContent = %q, want %q", got, want)
	}
}
