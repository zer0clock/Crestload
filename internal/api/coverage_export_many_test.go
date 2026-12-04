package api

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"crestload/internal/model"
)

func bulkReports() map[string]model.Report {
	return map[string]model.Report{"run_a": exportFixture(), "run_b": exportFixture()}
}

func exportManyTarget(ids string) string {
	return "/api/v1/runs/export.zip?ids=" + ids
}

func TestHandleExportRuns(t *testing.T) {
	mgr := &fakeManager{reports: bulkReports(), artifacts: map[string][]byte{"summary.md": []byte("hello")}}
	rec := serve(testServer(t, Options{Manager: mgr}), http.MethodGet, exportManyTarget("run_a,,run_a,run_b"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk export = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("bulk content type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "crestload-runs.zip") {
		t.Fatalf("bulk disposition = %q", got)
	}
	if mgr.reportCalls != 2 {
		t.Fatalf("bulk report calls = %d, want 2 after dedupe", mgr.reportCalls)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("bulk zip: %v", err)
	}
	names := map[string]bool{}
	for _, file := range zr.File {
		names[file.Name] = true
	}
	for _, want := range []string{
		"run_a/report.json", "run_a/report.html", "run_a/requests.csv", "run_a/series.csv", "run_a/artifacts/summary.md",
		"run_b/report.json", "run_b/transactions.csv", "run_b/errors.csv",
	} {
		if !names[want] {
			t.Fatalf("bulk export missing %s", want)
		}
	}
	if entry := zipEntry(t, zr, "run_b/requests.csv"); !strings.Contains(entry, "health") {
		t.Fatalf("bulk requests.csv = %q", entry)
	}
	if entry := zipEntry(t, zr, "run_a/artifacts/summary.md"); entry != "hello" {
		t.Fatalf("bulk artifact = %q", entry)
	}
}

func TestHandleExportRunsErrors(t *testing.T) {
	s := testServer(t, Options{Manager: &fakeManager{reports: bulkReports()}})
	cases := []struct {
		target string
		status int
		code   string
	}{
		{exportManyTarget(""), http.StatusBadRequest, "invalid_ids"},
		{exportManyTarget("%2C%2C%20%2C"), http.StatusBadRequest, "invalid_ids"},
		{exportManyTarget("run_missing"), http.StatusNotFound, "run_not_found"},
	}
	for _, tc := range cases {
		rec := serve(s, http.MethodGet, tc.target, nil)
		if rec.Code != tc.status || responseErrorCode(t, rec) != tc.code {
			t.Fatalf("%s = %d %s", tc.target, rec.Code, rec.Body.String())
		}
	}

	ids := make([]string, maxBulkExportRuns+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("run_%03d", i)
	}
	rec := serve(s, http.MethodGet, exportManyTarget(strings.Join(ids, ",")), nil)
	if rec.Code != http.StatusBadRequest || responseErrorCode(t, rec) != "too_many_ids" {
		t.Fatalf("too many ids = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleExportRunsAtLimit(t *testing.T) {
	mgr := &fakeManager{report: exportFixture()}
	ids := make([]string, maxBulkExportRuns)
	for i := range ids {
		ids[i] = fmt.Sprintf("run_%03d", i)
	}
	rec := serve(testServer(t, Options{Manager: mgr}), http.MethodGet, exportManyTarget(strings.Join(ids, ",")), nil)
	if rec.Code != http.StatusOK || mgr.reportCalls != maxBulkExportRuns {
		t.Fatalf("limit export = %d calls=%d", rec.Code, mgr.reportCalls)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) == 0 {
		t.Fatalf("limit zip = %v files=%d", err, len(zr.File))
	}
}

func TestHandleExportRunsArtifactsWarning(t *testing.T) {
	mgr := &fakeManager{reports: bulkReports(), artifactsErr: errors.New("boom")}
	rec := serve(testServer(t, Options{Manager: mgr}), http.MethodGet, exportManyTarget("run_a"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("artifact warning export = %d %s", rec.Code, rec.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	if entry := zipEntry(t, zr, "run_a/report.json"); entry == "" {
		t.Fatal("artifact warning export lost report.json")
	}
}

func TestHandleExportRunsStopsOnWriteError(t *testing.T) {
	mgr := &fakeManager{reports: map[string]model.Report{"run_a": exportBigFixture(), "run_b": exportFixture()}}
	s := testServer(t, Options{Manager: mgr})
	req := func() *http.Request {
		return httptest.NewRequest(http.MethodGet, exportManyTarget("run_a,run_b"), nil)
	}
	full := &recordingWriter{}
	s.handleExportRuns(full, req())
	if len(full.starts) < 2 {
		t.Fatalf("bulk export produced %d writes", len(full.starts))
	}
	for _, start := range full.starts {
		w := newFailWriter(start)
		s.handleExportRuns(w, req())
		if !bytes.HasPrefix(full.body.Bytes(), w.body.Bytes()) {
			t.Fatalf("bulk export failing at %d wrote a non-prefix body", start)
		}
	}
}

func TestHandleExportRunsBadReport(t *testing.T) {
	report := exportFixture()
	report.QPS.Avg = math.NaN()
	s := testServer(t, Options{Manager: &fakeManager{report: report}})
	rec := httptest.NewRecorder()
	s.handleExportRuns(rec, httptest.NewRequest(http.MethodGet, exportManyTarget("run_a,run_b"), nil))
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) != 0 {
		t.Fatalf("bad report produced entries (err=%v, files=%d)", err, len(zr.File))
	}
}
