package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"crestload/internal/control"
	"crestload/internal/model"
)

func TestHandleReportHTML(t *testing.T) {
	report := model.Report{SchemaVersion: model.ReportSchemaVersion, Snapshot: model.Snapshot{
		RunID: "run_1", Name: "shop", Status: model.RunStatusCompleted,
	}}
	rec := serve(runsServer(t, &fakeManager{report: report}), http.MethodGet, "/api/v1/runs/run_1/report.html", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("content type = %q", contentType)
	}
	if body := rec.Body.String(); !strings.Contains(body, "<!doctype html>") || !strings.Contains(body, "shop") {
		t.Fatalf("body = %.200s", body)
	}
	server := runsServer(t, &fakeManager{report: report})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/run_1/report.html", nil)
	req.SetPathValue("id", "run_1")
	server.handleReportHTML(&failingResponseWriter{header: http.Header{}}, req)

	mgr := &fakeManager{reportErr: control.ErrRunNotFound}
	rec = serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs/run_x/report.html", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing report status = %d", rec.Code)
	}
}
