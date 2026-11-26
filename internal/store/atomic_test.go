package store

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failingTemp struct {
	name     string
	writeErr error
	syncErr  error
	closeErr error
	closed   bool
}

func (f *failingTemp) Name() string { return f.name }
func (f *failingTemp) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return len(p), nil
}
func (f *failingTemp) Sync() error { return f.syncErr }
func (f *failingTemp) Close() error {
	f.closed = true
	return f.closeErr
}

func TestWriteJSONAtomicMarshalFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.json")
	if err := writeJSONAtomic(path, math.NaN()); err == nil {
		t.Fatal("writeJSONAtomic(NaN) must fail")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file written despite marshal error: %v", err)
	}
}

func TestWriteJSONAtomicSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ok.json")
	if err := writeJSONAtomic(path, map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\"a\": 1") {
		t.Fatalf("unexpected atomic JSON: %s", data)
	}
}

func TestWriteAtomicCreateTempFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing", "file")
	if err := writeAtomic(missing, []byte("x")); err == nil {
		t.Fatal("writeAtomic in a missing directory must fail")
	}
}

func TestCommitTempFailurePaths(t *testing.T) {
	cases := []struct {
		name string
		temp *failingTemp
	}{
		{"write", &failingTemp{name: "tmp-a", writeErr: errors.New("write failed")}},
		{"sync", &failingTemp{name: "tmp-b", syncErr: errors.New("sync failed")}},
		{"close", &failingTemp{name: "tmp-c", closeErr: errors.New("close failed")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := commitTemp(tc.temp, filepath.Join(t.TempDir(), "target"), []byte("payload"))
			if err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("commitTemp error = %v, want %q failure", err, tc.name)
			}
			if !tc.temp.closed {
				t.Fatal("temp file was not closed on failure")
			}
		})
	}
}

func TestCommitTempSuccessCleansUp(t *testing.T) {
	dir := t.TempDir()
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "final.json")
	if err := commitTemp(tmp, target, []byte("{\"ok\":true}")); err != nil {
		t.Fatalf("commitTemp: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "{\"ok\":true}" {
		t.Fatalf("committed data = %q, %v", data, err)
	}
	if _, err := os.Stat(tmp.Name()); !os.IsNotExist(err) {
		t.Fatalf("temp file not cleaned up: %v", err)
	}
}

func TestWriteAtomicReplacesEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(target, []byte("payload")); err != nil {
		t.Fatalf("writeAtomic over empty dir: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "payload" {
		t.Fatalf("replaced content = %q, %v", data, err)
	}
}

func TestWriteAtomicRejectsNonEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "block"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(target, []byte("payload")); err == nil {
		t.Fatal("writeAtomic over a non-empty dir must fail")
	}
	if _, err := os.Stat(filepath.Join(target, "block")); err != nil {
		t.Fatalf("existing directory content was lost: %v", err)
	}
}
