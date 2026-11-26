package store

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// renameFile and removeFile are seams over the OS calls in commitTemp so tests
// can exercise the atomic-replace failure paths deterministically.
var (
	renameFile = os.Rename
	removeFile = os.Remove
)

// writeJSONAtomic replaces path with the indented JSON encoding of v.
func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

// tempFile is the subset of *os.File used by the atomic write commit step.
type tempFile interface {
	Name() string
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

// writeAtomic writes data to path by creating a temp file in the same
// directory and renaming it into place, so readers never observe a partial file.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	return commitTemp(tmp, path, data)
}

// commitTemp flushes tmp and atomically renames it over path. On Windows the
// rename can fail when a stale file or directory still occupies path; that case
// removes the existing entry and retries once.
func commitTemp(tmp tempFile, path string, data []byte) error {
	tmpName := tmp.Name()
	defer removeFile(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := renameFile(tmpName, path); err != nil {
		if rmErr := removeFile(path); rmErr == nil {
			return renameFile(tmpName, path)
		}
		return err
	}
	return nil
}
