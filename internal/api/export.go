package api

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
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
	_, err = f.Write(data)
	return err
}

func writeZipCSV(zw *zip.Writer, name string, header []string, rows [][]string) error {
	f, err := zw.Create(name)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(f)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func f64(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
