package store

import (
	"os"
	"path/filepath"
	"testing"

	"crestload/internal/model"
)

func TestListRunsFilter(t *testing.T) {
	s, root := newTestStore(t)
	records := []RunRecord{
		testRunRecord("run_a", model.RunStatusCompleted),
		testRunRecord("run_b", model.RunStatusAborted),
		testRunRecord("run_c", model.RunStatusCompleted),
	}
	records[0].Name = "Alpha Smoke"
	records[1].Name = "beta soak"
	records[2].Name = "gamma"
	records[2].Script.Name = "checkout-flow"
	for _, rec := range records {
		if err := s.CreateRun(rec, "v"); err != nil {
			t.Fatal(err)
		}
	}

	if !(model.RunListFilter{}).Empty() || !(model.RunListFilter{Query: "  "}).Empty() {
		t.Fatal("blank filters must be empty")
	}
	if (model.RunListFilter{Status: "completed"}).Empty() {
		t.Fatal("status filter must not be empty")
	}

	// A whitespace-only query falls back to the unfiltered listing.
	items, total, err := s.ListRuns(10, 0, model.RunListFilter{Query: "   "})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("blank query = %d/%d, %v", len(items), total, err)
	}

	// Status matching is exact and case-insensitive; newest first.
	items, total, err = s.ListRuns(10, 0, model.RunListFilter{Status: "COMPLETED"})
	if err != nil || total != 2 || len(items) != 2 || items[0].RunID != "run_c" || items[1].RunID != "run_a" {
		t.Fatalf("status filter = %+v/%d, %v", items, total, err)
	}

	// Query matches name, run id and script name, case-insensitively.
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"alpha", 1}, {"BETA", 1}, {"run_c", 1}, {"CHECKOUT", 1}, {"demo", 2}, {"zzz", 0},
	} {
		items, total, err = s.ListRuns(10, 0, model.RunListFilter{Query: tc.query})
		if err != nil || total != tc.want || len(items) != tc.want {
			t.Fatalf("query %q = %d/%d, %v", tc.query, len(items), total, err)
		}
	}

	// Pagination applies after filtering: offset 1 of two matches.
	items, total, err = s.ListRuns(1, 1, model.RunListFilter{Status: "completed"})
	if err != nil || total != 2 || len(items) != 1 || items[0].RunID != "run_a" {
		t.Fatalf("filtered page = %+v/%d, %v", items, total, err)
	}
	items, total, err = s.ListRuns(10, 5, model.RunListFilter{Status: "completed"})
	if err != nil || total != 2 || len(items) != 0 {
		t.Fatalf("filtered offset past end = %d/%d, %v", len(items), total, err)
	}

	// Runs without metadata are skipped when a filter is active.
	if err := os.MkdirAll(filepath.Join(root, "runs", "run_dead"), 0o755); err != nil {
		t.Fatal(err)
	}
	if items, total, err = s.ListRuns(10, 0, model.RunListFilter{Query: "dead"}); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("broken meta filter = %d/%d, %v", len(items), total, err)
	}

	// A broken runs dir still surfaces the read error.
	s2, root2 := newTestStore(t)
	if err := os.RemoveAll(filepath.Join(root2, "runs")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "runs"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s2.ListRuns(10, 0, model.RunListFilter{Status: "completed"}); err == nil {
		t.Fatal("filtered ListRuns with a broken runs dir must fail")
	}
}
