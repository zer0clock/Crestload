package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestCompileWithDatasets(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "users.csv"), []byte("id,name\n1,alice\n2,bob\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	content := `version: 2
datasets:
  - {name: users, file: data/users.csv, mode: per-vu}
endpoints:
  - name: health
    protocol: http
    http: {path: /healthz}
transactions:
  - name: browse
    steps:
      - endpoint: health
`
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	compiled, err := CompileWithBase(model.Script{Name: "d", Type: model.ScriptTypeYAML, Content: content}, cfg, nil, dir)
	if err != nil {
		t.Fatalf("CompileWithBase: %v", err)
	}
	pools := compiled.datasetPools()
	if len(pools) != 1 || pools[0].Name() != "users" {
		t.Fatalf("pools = %+v", pools)
	}
	if _, err := pools[0].Next(1); err != nil {
		t.Fatalf("next: %v", err)
	}
}

func TestCompileDatasetErrors(t *testing.T) {
	dir := t.TempDir()
	base := `version: 2
datasets:
  - {name: users, file: missing.csv}
endpoints:
  - name: health
    protocol: http
    http: {path: /healthz}
transactions:
  - name: browse
    steps:
      - endpoint: health
`
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	if _, err := CompileWithBase(model.Script{Name: "d", Type: model.ScriptTypeYAML, Content: base}, cfg, nil, dir); err == nil || !strings.Contains(err.Error(), "dataset") {
		t.Fatalf("missing dataset err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.csv"), []byte("id,name\n1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	bad := strings.Replace(base, "missing.csv", "bad.csv", 1)
	if _, err := CompileWithBase(model.Script{Name: "d", Type: model.ScriptTypeYAML, Content: bad}, cfg, nil, dir); err == nil {
		t.Fatal("malformed dataset accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "dup.csv"), []byte("id,id\n1,2\n"), 0o644); err != nil {
		t.Fatalf("write dup: %v", err)
	}
	dup := strings.Replace(base, "missing.csv", "dup.csv", 1)
	if _, err := CompileWithBase(model.Script{Name: "d", Type: model.ScriptTypeYAML, Content: dup}, cfg, nil, dir); err == nil || !strings.Contains(err.Error(), "duplicate column") {
		t.Fatalf("duplicate column err = %v", err)
	}
}
