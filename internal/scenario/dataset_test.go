package scenario

import (
	"strings"
	"testing"
)

func datasetScenario(datasets string) string {
	return `version: 2
defaults:
  base_url: "http://127.0.0.1:1"
datasets:
` + datasets + `
transactions:
  - name: browse
    steps:
      - endpoint: health
endpoints:
  - name: health
    protocol: http
    http: {path: /healthz}
`
}

func TestParseDatasets(t *testing.T) {
	source := datasetScenario(`  - {name: users, file: data/users.csv}
  - {name: orders, file: data/orders.csv, mode: per-vu, cycle: once}
  - {name: random_ids, file: ids.csv, mode: random}
`)
	scn, err := Parse([]byte(source))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(scn.Datasets) != 3 {
		t.Fatalf("datasets = %+v", scn.Datasets)
	}
	if scn.Summary.Datasets != 3 {
		t.Fatalf("summary datasets = %d", scn.Summary.Datasets)
	}
	first := scn.Datasets[0]
	if first.Mode != "shared" || first.Cycle != "loop" {
		t.Fatalf("defaults = %+v", first)
	}
	if second := scn.Datasets[1]; second.Mode != "per-vu" || second.Cycle != "once" {
		t.Fatalf("second = %+v", second)
	}
}

func TestParseDatasetErrors(t *testing.T) {
	cases := []struct{ name, datasets, want string }{
		{"missing file", "  - {name: users}", "path is required"},
		{"absolute", "  - {name: users, file: /etc/users.csv}", "relative"},
		{"escape", "  - {name: users, file: ../users.csv}", "escape"},
		{"bad name", "  - {name: 'bad name', file: users.csv}", "invalid dataset name"},
		{"dup name", "  - {name: users, file: a.csv}\n  - {name: users, file: b.csv}", "duplicate"},
		{"bad mode", "  - {name: users, file: a.csv, mode: seq}", "unsupported mode"},
		{"bad cycle", "  - {name: users, file: a.csv, cycle: forever}", "unsupported cycle"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := datasetScenario(tc.datasets)
			_, err := Parse([]byte(source))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCompileDatasetsLimitsAndNilEntry(t *testing.T) {
	b := &builder{}
	if got := b.compileDatasets(nil); got != nil {
		t.Fatalf("nil defs = %+v", got)
	}
	b = &builder{}
	b.compileDatasets([]*yamlDataset{nil})
	if len(b.errs) != 1 || !strings.Contains(b.errs[0].Message, "empty entry") {
		t.Fatalf("nil entry errs = %+v", b.errs)
	}
	b = &builder{}
	defs := make([]*yamlDataset, maxDatasets+1)
	for i := range defs {
		defs[i] = &yamlDataset{Name: "d" + strings.Repeat("x", i%3) + string(rune('a'+i%26)), File: "f.csv"}
	}
	b.compileDatasets(defs)
	if len(b.errs) != 1 || !strings.Contains(b.errs[0].Message, "too many datasets") {
		t.Fatalf("too many errs = %+v", b.errs)
	}
}
