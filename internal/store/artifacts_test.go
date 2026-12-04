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

func TestWriteAndReadArtifacts(t *testing.T) {
	st, err0 := New(t.TempDir())
	if err0 != nil {
		t.Fatalf("store: %v", err0)
	}
	rec := RunRecord{SchemaVersion: 1, RunID: "run_art", Status: model.RunStatusRunning, StartedAt: time.Now()}
	if err := st.CreateRun(rec, "version: 1"); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := st.WriteArtifact("run_art", "summary.md", []byte("hello")); err != nil {
		t.Fatalf("WriteArtifact: %v", err)
	}
	artifacts, err := st.ReadArtifacts("run_art")
	if err != nil || string(artifacts["summary.md"]) != "hello" {
		t.Fatalf("artifacts = %v %v", artifacts, err)
	}
	if err := st.WriteArtifact("run_art", "../escape", []byte("x")); err == nil {
		t.Fatal("path traversal artifact accepted")
	}
	if err := st.WriteArtifact("bad id", "x", []byte("x")); err == nil {
		t.Fatal("invalid run id accepted")
	}
	if _, err := st.ReadArtifacts("bad id"); err == nil {
		t.Fatal("invalid run id read accepted")
	}
	if err := st.DeleteRun("run_art"); err != nil {
		t.Fatalf("DeleteRun: %v", err)
	}
	artifacts, err = st.ReadArtifacts("run_art")
	if err != nil || artifacts != nil {
		t.Fatalf("artifacts after delete = %v %v", artifacts, err)
	}
}

func TestArtifactErrors(t *testing.T) {
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	rec := RunRecord{SchemaVersion: 1, RunID: "run_err", Status: model.RunStatusRunning, StartedAt: time.Now()}
	if err := st.CreateRun(rec, "v"); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := st.WriteArtifact("run_err", strings.Repeat("x", 129), []byte("x")); err == nil {
		t.Fatal("long artifact name accepted")
	}
	if err := os.MkdirAll(filepath.Join(st.artifactsDir("run_err"), "nested"), 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	artifacts, err := st.ReadArtifacts("run_err")
	if err != nil || len(artifacts) != 0 {
		t.Fatalf("nested dir artifacts = %v %v", artifacts, err)
	}
	oldDir := readArtifactsDir
	readArtifactsDir = func(string) ([]os.DirEntry, error) { return nil, errors.New("readdir boom") }
	defer func() { readArtifactsDir = oldDir }()
	if _, err := st.ReadArtifacts("run_err"); err == nil {
		t.Fatal("readdir error ignored")
	}
	readArtifactsDir = oldDir
	oldRead := readArtifactFile
	readArtifactFile = func(string) ([]byte, error) { return nil, errors.New("read boom") }
	defer func() { readArtifactFile = oldRead }()
	if err := st.WriteArtifact("run_err", "ok.txt", []byte("x")); err != nil {
		t.Fatalf("WriteArtifact: %v", err)
	}
	if _, err := st.ReadArtifacts("run_err"); err == nil {
		t.Fatal("read failure ignored")
	}
	readArtifactFile = oldRead
	blocked := st.artifactsDir("run_blocked")
	if err := os.MkdirAll(filepath.Dir(blocked), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatalf("block: %v", err)
	}
	rec2 := RunRecord{SchemaVersion: 1, RunID: "run_blocked", Status: model.RunStatusRunning, StartedAt: time.Now()}
	if err := st.CreateRun(rec2, "v"); err != nil {
		t.Fatalf("CreateRun2: %v", err)
	}
	if err := st.WriteArtifact("run_blocked", "a.txt", []byte("x")); err == nil {
		t.Fatal("mkdir over file accepted")
	}
}

func TestReadArtifactsMissing(t *testing.T) {
	st, err0 := New(t.TempDir())
	if err0 != nil {
		t.Fatalf("store: %v", err0)
	}
	rec := RunRecord{SchemaVersion: 1, RunID: "run_none", Status: model.RunStatusRunning, StartedAt: time.Now()}
	if err := st.CreateRun(rec, "v"); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	artifacts, err := st.ReadArtifacts("run_none")
	if err != nil || artifacts != nil {
		t.Fatalf("missing artifacts = %v %v", artifacts, err)
	}
}
