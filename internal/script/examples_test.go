package script

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExamplesValidate keeps the shipped example scripts in sync with the
// runtime: every *.star under examples/ must pass registration validation.
func TestExamplesValidate(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("..", "..", "examples", "*.star"))
	if err != nil {
		t.Fatalf("glob examples: %v", err)
	}
	if len(matches) == 0 {
		t.Fatal("no example scripts found")
	}
	for _, path := range matches {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			res := Validate(string(src), Options{Filename: filepath.Base(path), BaseURL: "http://example.test"})
			if !res.Valid {
				var msgs []string
				for _, e := range res.Errors {
					msgs = append(msgs, e.Message)
				}
				t.Fatalf("%s is invalid: %s", path, strings.Join(msgs, "; "))
			}
			if res.Summary.Tasks == 0 {
				t.Errorf("%s registers no tasks", path)
			}
			for _, warning := range res.Warnings {
				t.Logf("%s warning: %s", filepath.Base(path), warning)
			}
		})
	}
}
