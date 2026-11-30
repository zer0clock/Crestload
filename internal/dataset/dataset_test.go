package dataset

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func samplePool(t *testing.T, mode, cycle string) *Pool {
	t.Helper()
	rows := []Row{
		{"id": "1", "name": "a"},
		{"id": "2", "name": "b"},
		{"id": "3", "name": "c"},
	}
	pool, err := New("users", []string{"id", "name"}, rows, mode, cycle)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return pool
}

func TestNewValidation(t *testing.T) {
	rows := []Row{{"id": "1"}}
	cases := []struct {
		name    string
		columns []string
		rows    []Row
		mode    string
		cycle   string
		want    string
	}{
		{"missing name", nil, nil, "", "", "name is required"},
	}
	for _, tc := range cases {
		if _, err := New("", tc.columns, tc.rows, tc.mode, tc.cycle); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v", tc.name, err)
		}
	}
	if _, err := New("d", nil, nil, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "columns") {
		t.Fatalf("no columns err = %v", err)
	}
	if _, err := New("d", make([]string, MaxColumns+1), nil, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "columns") {
		t.Fatalf("too many columns err = %v", err)
	}
	if _, err := New("d", []string{"bad name"}, nil, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "invalid column") {
		t.Fatalf("bad column err = %v", err)
	}
	if _, err := New("d", []string{"id", "id"}, nil, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "duplicate column") {
		t.Fatalf("dup column err = %v", err)
	}
	tooMany := make([]Row, MaxRows+1)
	if _, err := New("d", []string{"id"}, tooMany, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "too many rows") {
		t.Fatalf("too many rows err = %v", err)
	}
	if _, err := New("d", []string{"id", "name"}, []Row{{"id": "1"}}, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "want 2") {
		t.Fatalf("short row err = %v", err)
	}
	longCell := strings.Repeat("x", MaxCellBytes+1)
	if _, err := New("d", []string{"id"}, []Row{{"id": longCell}}, "shared", "loop"); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("long cell err = %v", err)
	}
	if _, err := New("d", []string{"id"}, rows, "bogus", "loop"); err == nil || !strings.Contains(err.Error(), "unsupported mode") {
		t.Fatalf("bad mode err = %v", err)
	}
	if _, err := New("d", []string{"id"}, rows, "shared", "bogus"); err == nil || !strings.Contains(err.Error(), "unsupported cycle") {
		t.Fatalf("bad cycle err = %v", err)
	}
}

func TestPoolModes(t *testing.T) {
	shared := samplePool(t, "shared", "loop")
	for _, want := range []string{"1", "2", "3", "1"} {
		row, err := shared.Next(1)
		if err != nil || row["id"] != want {
			t.Fatalf("shared id = %v err %v want %s", row["id"], err, want)
		}
	}
	once := samplePool(t, "shared", "once")
	for i, want := range []string{"1", "2", "3", "3", "3"} {
		row, err := once.Next(1)
		if err != nil || row["id"] != want {
			t.Fatalf("once row %d = %v err %v want %s", i, row["id"], err, want)
		}
	}
	fail := samplePool(t, "shared", "fail")
	for i := 0; i < 3; i++ {
		if _, err := fail.Next(1); err != nil {
			t.Fatalf("fail mode row %d: %v", i, err)
		}
	}
	if _, err := fail.Next(1); !errors.Is(err, ErrExhausted) {
		t.Fatalf("fail mode err = %v", err)
	}
	unique := samplePool(t, "unique", "loop")
	for i := 0; i < 3; i++ {
		if _, err := unique.Next(1); err != nil {
			t.Fatalf("unique row %d: %v", i, err)
		}
	}
	if _, err := unique.Next(1); !errors.Is(err, ErrExhausted) {
		t.Fatalf("unique err = %v", err)
	}
	perVU := samplePool(t, "per-vu", "loop")
	row1, _ := perVU.Next(1)
	row1b, _ := perVU.Next(1)
	row2, _ := perVU.Next(2)
	if row1["id"] != "1" || row1b["id"] != "2" || row2["id"] != "1" {
		t.Fatalf("per-vu rows = %v %v %v", row1["id"], row1b["id"], row2["id"])
	}
	random := samplePool(t, "random", "loop")
	row, err := random.Next(9)
	if err != nil || row["id"] == "" {
		t.Fatalf("random row = %v err %v", row, err)
	}
	if got := random.Name(); got != "users" {
		t.Fatalf("name = %q", got)
	}
	if cols := random.Columns(); len(cols) != 2 || cols[0] != "id" {
		t.Fatalf("columns = %v", cols)
	}
	empty, err := New("empty", []string{"id"}, nil, "shared", "loop")
	if err != nil {
		t.Fatalf("empty New: %v", err)
	}
	if _, err := empty.Next(0); !errors.Is(err, ErrExhausted) {
		t.Fatalf("empty err = %v", err)
	}
}

func TestLoadCSV(t *testing.T) {
	columns, rows, err := LoadCSV(strings.NewReader("id,name\n1,a\n2,b\n"))
	if err != nil || len(columns) != 2 || len(rows) != 2 || rows[1]["name"] != "b" {
		t.Fatalf("LoadCSV = %v %v %v", columns, rows, err)
	}
	if _, _, err := LoadCSV(strings.NewReader("")); err == nil {
		t.Fatal("empty csv accepted")
	}
	tooManyHeader := strings.Repeat("c,", MaxColumns) + "c\n"
	if _, _, err := LoadCSV(strings.NewReader(tooManyHeader)); err == nil || !strings.Contains(err.Error(), "columns") {
		t.Fatalf("wide header err = %v", err)
	}
	if _, _, err := LoadCSV(strings.NewReader("id,name\n1\n")); err == nil || !strings.Contains(err.Error(), "fields") {
		t.Fatalf("ragged row err = %v", err)
	}
	if _, _, err := LoadCSV(strings.NewReader("id\n\"unterminated\n")); err == nil {
		t.Fatal("malformed csv accepted")
	}
	longCell := strings.Repeat("x", MaxCellBytes+1)
	if _, _, err := LoadCSV(strings.NewReader("id\n" + longCell + "\n")); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("long cell err = %v", err)
	}
	old := loadRowLimit
	loadRowLimit = 1
	defer func() { loadRowLimit = old }()
	if _, _, err := LoadCSV(strings.NewReader("id\n1\n2\n")); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("row limit err = %v", err)
	}
}

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "users.csv"), []byte("id,name\n1,a\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	columns, rows, err := LoadFile(dir, "users.csv")
	if err != nil || len(columns) != 2 || len(rows) != 1 {
		t.Fatalf("LoadFile = %v %v %v", columns, rows, err)
	}
	if _, _, err := LoadFile(dir, "missing.csv"); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, _, err := LoadFile(dir, "../outside.csv"); err == nil || !strings.Contains(err.Error(), "escape") {
		t.Fatalf("path escape err = %v", err)
	}
	old := loadFileLimit
	loadFileLimit = 4
	defer func() { loadFileLimit = old }()
	if _, _, err := LoadFile(dir, "users.csv"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("size limit err = %v", err)
	}
}

func TestCleanPath(t *testing.T) {
	if _, err := CleanPath(""); err == nil {
		t.Fatal("empty path accepted")
	}
	if _, err := CleanPath("/etc/passwd"); err == nil {
		t.Fatal("absolute unix path accepted")
	}
	if _, err := CleanPath("C:\\data.csv"); err == nil {
		t.Fatal("windows absolute path accepted")
	}
	if _, err := CleanPath("../secret.csv"); err == nil {
		t.Fatal("parent escape accepted")
	}
	if _, err := CleanPath("data/../../secret.csv"); err == nil {
		t.Fatal("nested escape accepted")
	}
	clean, err := CleanPath("data\\users.csv")
	if err != nil || clean != filepath.Join("data", "users.csv") {
		t.Fatalf("clean = %q err %v", clean, err)
	}
}
