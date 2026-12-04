package api

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"crestload/internal/model"
	crestloadreport "crestload/internal/report"
)

// maxBulkExportRuns bounds one multi-run export request.
const maxBulkExportRuns = 100

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	report, err := s.opts.Manager.Report(id)
	if err != nil {
		writeRunError(w, err)
		return
	}
	artifacts := s.loadArtifacts(id)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+".zip"))
	zw := zip.NewWriter(w)
	defer zw.Close()
	s.writeRunExport(zw, report, artifacts, "")
}

// handleExportRuns streams one zip that keeps every selected run in its own
// directory. Every report is loaded before the first byte is written, so a
// missing run still yields a JSON error instead of a truncated zip.
func (s *Server) handleExportRuns(w http.ResponseWriter, r *http.Request) {
	ids := parseExportIDs(r.URL.Query().Get("ids"))
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_ids", "ids is required")
		return
	}
	if len(ids) > maxBulkExportRuns {
		writeError(w, http.StatusBadRequest, "too_many_ids", fmt.Sprintf("at most %d runs per export", maxBulkExportRuns))
		return
	}
	reports := make([]model.Report, 0, len(ids))
	for _, id := range ids {
		report, err := s.opts.Manager.Report(id)
		if err != nil {
			writeRunError(w, err)
			return
		}
		reports = append(reports, report)
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="crestload-runs.zip"`)
	zw := zip.NewWriter(w)
	defer zw.Close()
	for i, id := range ids {
		if err := s.writeRunExport(zw, reports[i], s.loadArtifacts(id), id+"/"); err != nil {
			return
		}
	}
}

// loadArtifacts reads the summary-hook files. A failure only warrants a
// warning: the core report export is still useful without them.
func (s *Server) loadArtifacts(id string) map[string][]byte {
	artifacts, err := s.opts.Manager.Artifacts(id)
	if err != nil {
		s.log.Warn("read artifacts", "run_id", id, "error", err)
	}
	return artifacts
}

func parseExportIDs(raw string) []string {
	seen := make(map[string]bool, 4)
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (s *Server) writeRunExport(zw *zip.Writer, report model.Report, artifacts map[string][]byte, prefix string) error {
	id := report.RunID
	reportJSON, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		s.log.Error("marshal report", "run_id", id, "error", err)
		return err
	}
	if err := writeZipFile(zw, prefix+"report.json", reportJSON); err != nil {
		s.log.Error("write zip report", "run_id", id, "error", err)
		return err
	}
	if err := writeZipFile(zw, prefix+"report.html", crestloadreport.HTML(report)); err != nil {
		s.log.Error("write report.html", "run_id", id, "error", err)
		return err
	}

	requestHeader := []string{"name", "total", "success", "target_errors", "generator_errors", "qps", "qps_success", "p50_ms", "p90_ms", "p95_ms", "p99_ms", "max_ms", "avg_ms", "bytes_in", "bytes_out"}
	requestRows := make([][]string, 0, len(report.Requests))
	for _, item := range report.Requests {
		requestRows = append(requestRows, []string{
			item.Name,
			strconv.FormatInt(item.Total, 10),
			strconv.FormatInt(item.Success, 10),
			strconv.FormatInt(item.TargetErrors, 10),
			strconv.FormatInt(item.GeneratorErrors, 10),
			f64(item.QPS), f64(item.QPSSuccess),
			f64(item.P50MS), f64(item.P90MS), f64(item.P95MS), f64(item.P99MS), f64(item.MaxMS), f64(item.AvgMS),
			strconv.FormatInt(item.BytesIn, 10), strconv.FormatInt(item.BytesOut, 10),
		})
	}
	if err := writeZipCSV(zw, prefix+"requests.csv", requestHeader, requestRows); err != nil {
		s.log.Error("write requests.csv", "error", err)
		return err
	}

	txHeader := []string{"name", "total", "success", "target_errors", "generator_errors", "tps", "tps_success", "p50_ms", "p90_ms", "p95_ms", "p99_ms", "max_ms", "avg_ms"}
	txRows := make([][]string, 0, len(report.Transactions))
	for _, item := range report.Transactions {
		txRows = append(txRows, []string{
			item.Name,
			strconv.FormatInt(item.Total, 10),
			strconv.FormatInt(item.Success, 10),
			strconv.FormatInt(item.TargetErrors, 10),
			strconv.FormatInt(item.GeneratorErrors, 10),
			f64(item.TPS), f64(item.TPSSuccess),
			f64(item.P50MS), f64(item.P90MS), f64(item.P95MS), f64(item.P99MS), f64(item.MaxMS), f64(item.AvgMS),
		})
	}
	if err := writeZipCSV(zw, prefix+"transactions.csv", txHeader, txRows); err != nil {
		s.log.Error("write transactions.csv", "error", err)
		return err
	}

	seriesHeader := []string{"t", "qps", "qps_success", "tps", "tps_success", "target_errors", "generator_errors", "p95_request_ms", "p95_transaction_ms", "users", "cpu", "gc_cpu", "sched_p99_ms"}
	seriesRows := make([][]string, 0, len(report.Series))
	for _, item := range report.Series {
		seriesRows = append(seriesRows, []string{
			strconv.Itoa(item.T), f64(item.QPS), f64(item.QPSuccess), f64(item.TPS), f64(item.TPSSuccess),
			strconv.FormatInt(item.TargetErrors, 10), strconv.FormatInt(item.GeneratorErrors, 10),
			f64(item.P95RequestMS), f64(item.P95TransactionMS), strconv.Itoa(item.Users),
			f64(item.CPU), f64(item.GCCPU), f64(item.SchedP99MS),
		})
	}
	if err := writeZipCSV(zw, prefix+"series.csv", seriesHeader, seriesRows); err != nil {
		s.log.Error("write series.csv", "error", err)
		return err
	}

	thresholdHeader := []string{"metric", "scope", "name", "stat", "op", "value", "actual", "passed", "aborted", "reason"}
	thresholdRows := make([][]string, 0, len(report.Thresholds))
	for _, item := range report.Thresholds {
		thresholdRows = append(thresholdRows, []string{
			item.Metric(), item.Scope, item.Name, item.Stat, item.Op,
			f64(item.Value), f64(item.Actual), strconv.FormatBool(item.Passed),
			strconv.FormatBool(item.Aborted), item.Reason,
		})
	}
	if err := writeZipCSV(zw, prefix+"thresholds.csv", thresholdHeader, thresholdRows); err != nil {
		s.log.Error("write thresholds.csv", "error", err)
		return err
	}
	junit := crestloadreport.JUnit(report)
	if err := writeZipFile(zw, prefix+"report.junit.xml", junit); err != nil {
		s.log.Error("write report.junit.xml", "run_id", id, "error", err)
		return err
	}

	statusHeader := []string{"code", "count"}
	statusRows := make([][]string, 0, len(report.StatusCodes))
	for _, item := range report.StatusCodes {
		statusRows = append(statusRows, []string{strconv.Itoa(item.Code), strconv.FormatInt(item.Count, 10)})
	}
	if err := writeZipCSV(zw, prefix+"status_codes.csv", statusHeader, statusRows); err != nil {
		s.log.Error("write status_codes.csv", "error", err)
		return err
	}

	timingHeader := []string{"phase", "p95_ms", "avg_ms", "count"}
	timingRows := make([][]string, 0, 5)
	if breakdown := report.Latency.Breakdown; breakdown != nil {
		phases := []struct {
			name  string
			phase model.TimingPhase
		}{
			{"dns", breakdown.DNS},
			{"connect", breakdown.Connect},
			{"tls", breakdown.TLS},
			{"ttfb", breakdown.TTFB},
			{"transfer", breakdown.Transfer},
		}
		for _, item := range phases {
			timingRows = append(timingRows, []string{
				item.name, f64(item.phase.P95MS), f64(item.phase.AvgMS), strconv.FormatInt(item.phase.Count, 10),
			})
		}
	}
	if err := writeZipCSV(zw, prefix+"timing.csv", timingHeader, timingRows); err != nil {
		s.log.Error("write timing.csv", "error", err)
		return err
	}

	names := make([]string, 0, len(artifacts))
	for name := range artifacts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writeZipFile(zw, prefix+"artifacts/"+name, artifacts[name]); err != nil {
			s.log.Error("write artifact", "run_id", id, "name", name, "error", err)
			return err
		}
	}

	errHeader := []string{"class", "side", "message", "count", "sample", "first_seen", "last_seen"}
	errRows := make([][]string, 0, len(report.Errors))
	for _, item := range report.Errors {
		errRows = append(errRows, []string{
			item.Class, item.Side, item.Message, strconv.FormatInt(item.Count, 10), item.Sample,
			item.FirstSeen.Format("2006-01-02T15:04:05.000Z07:00"), item.LastSeen.Format("2006-01-02T15:04:05.000Z07:00"),
		})
	}
	if err := writeZipCSV(zw, prefix+"errors.csv", errHeader, errRows); err != nil {
		s.log.Error("write errors.csv", "error", err)
		return err
	}
	return nil
}

func writeZipFile(zw *zip.Writer, name string, data []byte) error {
	f, err := zw.Create(name)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	return zw.Flush()
}

func writeZipCSV(zw *zip.Writer, name string, header []string, rows [][]string) error {
	f, err := zw.Create(name)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(f)
	_ = cw.Write(header)
	for _, row := range rows {
		_ = cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	return zw.Flush()
}

func f64(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
