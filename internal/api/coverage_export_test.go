package api

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crestload/internal/control"
	"crestload/internal/model"
)

func exportFixture() model.Report {
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return model.Report{SchemaVersion: 1, Snapshot: model.Snapshot{
		RunID: "run_1", Name: "export", Status: model.RunStatusCompleted, StartedAt: started,
		Requests: []model.RequestStats{{
			Name: "health", Total: 2, Success: 1, TargetErrors: 1, QPS: 1.5, QPSSuccess: 1,
			BytesIn: 10, BytesOut: 20,
			Quantiles: model.Quantiles{P50MS: 1, P90MS: 2, P95MS: 3, P99MS: 4, MaxMS: 5, AvgMS: 2.5, Count: 2},
		}},
		Transactions: []model.TransactionStats{{
			Name: "flow", Total: 1, Success: 1, TPS: 0.5, TPSSuccess: 0.5,
			Quantiles: model.Quantiles{P50MS: 3, P99MS: 6, MaxMS: 6, AvgMS: 3, Count: 1},
		}},
		Series: []model.SeriesPoint{{T: 1, QPS: 2.5, Users: 3}},
		Errors: []model.ErrorStat{{
			Class: "http", Side: "target", Message: "boom", Count: 1, Sample: "sample",
			FirstSeen: started, LastSeen: started.Add(time.Second),
		}},
		Thresholds: []model.ThresholdResult{{
			Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 10},
			Actual:    2.5, Passed: false, Reason: "qps 2.5 >= 10",
		}},
		StatusCodes: []model.StatusCodeStat{{Code: 200, Count: 1}, {Code: 500, Count: 1}},
		Latency: model.LatencySnapshot{
			Request:   model.Quantiles{P50MS: 1},
			Breakdown: &model.TimingBreakdown{TTFB: model.TimingPhase{P95MS: 3, AvgMS: 2, Count: 2}},
		},
	}}
}

// randomASCII returns printable pseudo-random text so compressed output stays
// large enough to reach the zip writer's underlying sink.
func randomASCII(n int, seed uint32) string {
	b := make([]byte, n)
	state := seed | 1
	for i := range b {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		b[i] = byte(33 + state%94)
	}
	return string(b)
}

// exportBigFixture produces enough rows that every CSV section and the report
// JSON each exceed the zip writer's 4 KiB buffer, so a byte-offset sweep can
// fail the writer from inside each section.
func exportBigFixture() model.Report {
	report := exportFixture()
	report.Requests, report.Transactions, report.Series, report.Errors = nil, nil, nil, nil
	for i := 0; i < 400; i++ {
		report.Requests = append(report.Requests, model.RequestStats{
			Name: fmt.Sprintf("request-%03d-%s", i, randomASCII(120, uint32(i+1))), Total: int64(i + 1), Success: int64(i),
			QPS: float64(i) * 1.5, QPSSuccess: float64(i), BytesIn: int64(i * 3), BytesOut: int64(i * 5),
			Quantiles: model.Quantiles{P50MS: float64(i), P90MS: float64(i + 1), P99MS: float64(i * 2), MaxMS: float64(i * 3), AvgMS: float64(i) / 2, Count: int64(i + 1)},
		})
		report.Transactions = append(report.Transactions, model.TransactionStats{
			Name: fmt.Sprintf("flow-%03d-%d", i, i*i*i), Total: int64(i + 1), TPS: float64(i) / 2, TPSSuccess: float64(i) / 3,
			Quantiles: model.Quantiles{P50MS: float64(i), P99MS: float64(i * 2), MaxMS: float64(i * 3), Count: int64(i + 1)},
		})
		report.Series = append(report.Series, model.SeriesPoint{T: i, QPS: float64(i) * 1.25, P95RequestMS: float64(i) / 3, Users: i % 10})
		report.Errors = append(report.Errors, model.ErrorStat{
			Class: fmt.Sprintf("class-%d", i), Side: "target", Message: fmt.Sprintf("error message %d", i),
			Count: int64(i + 1), FirstSeen: time.Unix(int64(i), 0).UTC(), LastSeen: time.Unix(int64(i+1), 0).UTC(),
		})
	}
	return report
}

func exportRequest(id string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/"+id+"/export.zip", nil)
	req.SetPathValue("id", id)
	return req
}

func exportServer(t *testing.T, report model.Report, reportErr error) *Server {
	t.Helper()
	return testServer(t, Options{Manager: &fakeManager{report: report, reportErr: reportErr}})
}

func TestHandleExportErrors(t *testing.T) {
	mgr := &fakeManager{reportErr: control.ErrRunNotFound}
	rec := serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs/run_x/export.zip", nil)
	if rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "run_not_found" {
		t.Fatalf("export missing run = %d %s", rec.Code, rec.Body.String())
	}

	report := exportBigFixture()
	report.QPS.Avg = math.NaN()
	s := exportServer(t, report, nil)
	w := httptest.NewRecorder()
	s.handleExport(w, exportRequest("run_1"))
	if w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("export content type = %q", w.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(zr.File) != 0 {
		t.Fatalf("marshal failure produced entries (err=%v, files=%d)", err, len(zr.File))
	}
}

func TestHandleExportSuccess(t *testing.T) {
	s := exportServer(t, exportFixture(), nil)
	rec := httptest.NewRecorder()
	s.handleExport(rec, exportRequest("run_1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d", rec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("export zip: %v", err)
	}
	names := map[string]bool{}
	for _, file := range zr.File {
		names[file.Name] = true
	}
	for _, want := range []string{"report.json", "report.html", "requests.csv", "transactions.csv", "series.csv", "errors.csv", "thresholds.csv", "report.junit.xml", "status_codes.csv", "timing.csv"} {
		if !names[want] {
			t.Fatalf("export missing %s: %v", want, names)
		}
	}
	if csv := zipEntry(t, zr, "requests.csv"); !strings.Contains(csv, "health") || !strings.Contains(csv, "2.50") {
		t.Fatalf("requests.csv = %q", csv)
	}
	if csv := zipEntry(t, zr, "errors.csv"); !strings.Contains(csv, "boom") || !strings.Contains(csv, "sample") {
		t.Fatalf("errors.csv = %q", csv)
	}
	if csv := zipEntry(t, zr, "thresholds.csv"); !strings.Contains(csv, "qps") || !strings.Contains(csv, "false") {
		t.Fatalf("thresholds.csv = %q", csv)
	}
	if report := zipEntry(t, zr, "report.json"); !strings.Contains(report, `"schema_version": 1`) {
		t.Fatalf("report.json = %q", report)
	}
}

// incompressible builds pseudo-random bytes so the deflate output exceeds the
// zip writer's internal buffer and actually reaches the underlying sink.
func incompressible(n int) []byte {
	out := make([]byte, n)
	state := uint32(0x9e3779b9)
	for i := range out {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		out[i] = byte(state >> 24)
	}
	return out
}

func zipEntry(t *testing.T, zr *zip.Reader, name string) string {
	t.Helper()
	for _, file := range zr.File {
		if file.Name != name {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		defer rc.Close()
		data, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(data)
	}
	return ""
}

// recordingWriter records the byte offset at which each underlying write starts.
type recordingWriter struct {
	header http.Header
	body   bytes.Buffer
	starts []int
}

func (w *recordingWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}
func (w *recordingWriter) WriteHeader(int) {}
func (w *recordingWriter) Write(p []byte) (int, error) {
	w.starts = append(w.starts, w.body.Len())
	return w.body.Write(p)
}
func (w *recordingWriter) Flush() {}

func TestHandleExportSectionWriteFailures(t *testing.T) {
	s := testServer(t, Options{Manager: &fakeManager{report: exportBigFixture(), artifacts: map[string][]byte{"summary.md": []byte("hello")}}})
	rec := &recordingWriter{}
	s.handleExport(rec, exportRequest("run_1"))
	full := rec.body.Bytes()
	if len(rec.starts) < 5 {
		t.Fatalf("export produced only %d underlying writes", len(rec.starts))
	}
	for _, start := range rec.starts {
		w := newFailWriter(start)
		s.handleExport(w, exportRequest("run_1"))
		body := w.body.Bytes()
		if len(body) != start || !bytes.HasPrefix(full, body) {
			t.Fatalf("export failing at %d produced %d bytes (prefix=%v)", start, len(body), bytes.HasPrefix(full, body))
		}
	}
}

func TestWriteZipHelperErrors(t *testing.T) {
	sink := newFailWriter(0)
	zw := zip.NewWriter(sink)
	if err := writeZipFile(zw, "big", incompressible(100000)); err == nil {
		t.Fatal("writeZipFile must report a write error")
	}
	if err := writeZipFile(zw, "second", []byte("data")); err == nil {
		t.Fatal("writeZipFile must report a Create error after sink failure")
	}
	if err := writeZipCSV(zw, "y", []string{"h"}, nil); err == nil {
		t.Fatal("writeZipCSV must report a Create error after sink failure")
	}

	// An oversized header forces the CSV buffer to reach the failing zip sink
	// while the header itself is being written.
	headerFail := newFailWriter(0)
	if err := writeZipCSV(zip.NewWriter(headerFail), "x", []string{string(incompressible(200000))}, nil); err == nil {
		t.Fatal("writeZipCSV must report a header write error")
	}
	// The same with a huge first row keeps the failure inside the row loop.
	rowFail := newFailWriter(0)
	if err := writeZipCSV(zip.NewWriter(rowFail), "x", []string{"a", "b"}, [][]string{{string(incompressible(200000)), "v"}}); err == nil {
		t.Fatal("writeZipCSV must report a row write error")
	}
}

func TestHandleExportArtifacts(t *testing.T) {
	mgr := &fakeManager{report: exportFixture(), artifacts: map[string][]byte{"summary.md": []byte("hello")}}
	s := testServer(t, Options{Manager: mgr})
	rec := httptest.NewRecorder()
	s.handleExport(rec, exportRequest("run_1"))
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	if entry := zipEntry(t, zr, "artifacts/summary.md"); entry != "hello" {
		t.Fatalf("artifact entry = %q", entry)
	}
	failing := &fakeManager{report: exportFixture(), artifactsErr: errors.New("boom")}
	rec = httptest.NewRecorder()
	testServer(t, Options{Manager: failing}).handleExport(rec, exportRequest("run_1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("artifact error status = %d", rec.Code)
	}
}
