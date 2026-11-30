package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// artifactsDir holds add_summary output for one run.
func (s *Store) artifactsDir(id string) string { return filepath.Join(s.runDir(id), "artifacts") }

// WriteArtifact stores one summary artifact inside the run directory.
func (s *Store) WriteArtifact(id, name string, data []byte) error {
	if err := checkID(id); err != nil {
		return err
	}
	if err := validateArtifactName(name); err != nil {
		return err
	}
	dir := s.artifactsDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, name), data)
}

// ReadArtifacts returns the stored summary artifacts (empty when none).
func (s *Store) ReadArtifacts(id string) (map[string][]byte, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	entries, err := readArtifactsDir(s.artifactsDir(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := readArtifactFile(filepath.Join(s.artifactsDir(id), entry.Name()))
		if err != nil {
			return nil, err
		}
		out[entry.Name()] = data
	}
	return out, nil
}

// readArtifactsDir/readArtifactFile are injectable so tests can exercise errors.
var readArtifactsDir = os.ReadDir

// readArtifactFile is injectable so tests can exercise read failures.
var readArtifactFile = os.ReadFile

// validateArtifactName rejects path traversal and empty names.
func validateArtifactName(name string) error {
	if name == "" || len(name) > 128 {
		return errors.New("invalid artifact name")
	}
	if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		return errors.New("artifact name must be a plain file name")
	}
	return nil
}
