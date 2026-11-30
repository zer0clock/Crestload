package api

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"gostress/internal/model"
	gostressreport "gostress/internal/report"
)

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	report, err := s.opts.Manager.Report(id)
	if err != nil {
		writeRunError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+".zip"))
	zw := zip.NewWriter(w)
	defer zw.Close()

	reportJSON, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		s.log.Error("marshal report", "run_id", id, "error", err)
		return
	}
	if err := writeZipFile(zw, "report.json", reportJSON); err != nil {
		s.log.Error("write zip report", "run_id", id, "error", err)
		return
	}
	if err := writeZipFile(zw, "report.html", gostressreport.HTML(report)); err != nil {
		s.log.Error("write report.html", "run_id", id, "error", err)
		return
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
	if err := writeZipCSV(zw, "requests.csv", requestHeader, requestRows); err != nil {
		s.log.Error("write requests.csv", "error", err)
		return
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
	if err := writeZipCSV(zw, "transactions.csv", txHeader, txRows); err != nil {
		s.log.Error("write transactions.csv", "error", err)
		return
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
	if err := writeZipCSV(zw, "series.csv", seriesHeader, seriesRows); err != nil {
		s.log.Error("write series.csv", "error", err)
		return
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
	if err := writeZipCSV(zw, "thresholds.csv", thresholdHeader, thresholdRows); err != nil {
		s.log.Error("write thresholds.csv", "error", err)
		return
	}
	junit := gostressreport.JUnit(report)
	if err := writeZipFile(zw, "report.junit.xml", junit); err != nil {
		s.log.Error("write report.junit.xml", "run_id", id, "error", err)
		return
	}

	statusHeader := []string{"code", "count"}
	statusRows := make([][]string, 0, len(report.StatusCodes))
	for _, item := range report.StatusCodes {
		statusRows = append(statusRows, []string{strconv.Itoa(item.Code), strconv.FormatInt(item.Count, 10)})
	}
	if err := writeZipCSV(zw, "status_codes.csv", statusHeader, statusRows); err != nil {
		s.log.Error("write status_codes.csv", "error", err)
		return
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
	if err := writeZipCSV(zw, "timing.csv", timingHeader, timingRows); err != nil {
		s.log.Error("write timing.csv", "error", err)
		return
	}

	artifacts, err := s.opts.Manager.Artifacts(id)
	if err != nil {
		s.log.Warn("read artifacts", "run_id", id, "error", err)
	}
	names := make([]string, 0, len(artifacts))
	for name := range artifacts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writeZipFile(zw, "artifacts/"+name, artifacts[name]); err != nil {
			s.log.Error("write artifact", "run_id", id, "name", name, "error", err)
			return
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
	if err := writeZipCSV(zw, "errors.csv", errHeader, errRows); err != nil {
		s.log.Error("write errors.csv", "error", err)
		return
	}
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
