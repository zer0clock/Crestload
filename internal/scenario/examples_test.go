package scenario

import (
	"path/filepath"
	"testing"
)

func TestExamplesParse(t *testing.T) {
	files, err := filepath.Glob("../../examples/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	jsonFiles, err := filepath.Glob("../../examples/*.scenario.json")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, jsonFiles...)
	if len(files) == 0 {
		t.Fatal("no example scenarios found")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			scn, err := LoadFile(file)
			if err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			if scn.Summary.Requests == 0 {
				t.Fatalf("%s: no requests", file)
			}
		})
	}
}
