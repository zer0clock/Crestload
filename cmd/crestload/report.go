package main

import (
	"fmt"
	"os"
	"path/filepath"

	"crestload/internal/model"
	crestloadreport "crestload/internal/report"
)

func printSnapshot(s model.Snapshot) {
	fmt.Fprintf(stdout, "[%6.1fs] users=%d qps=%7.1f tps=%7.1f fail=%5.2f%% p95=%.1fms health=%s\n",
		s.ElapsedSeconds, s.Users.Active, s.QPS.Current, s.TPS.Current, s.QPS.FailureRate*100,
		s.Latency.Request.P95MS, s.Generator.State)
	if sys := s.Generator.System; sys != nil {
		fmt.Fprintf(stdout, " host: cpu=%.0f%% mem=%.0f%%", sys.CPU.Total*100, sys.Memory.UsedPercent*100)
	}
	fmt.Fprintln(stdout)
}

func printFinal(report model.Report) {
	fmt.Fprintf(stdout, "status: %s   duration: %.1fs\n", report.Status, report.ElapsedSeconds)
	fmt.Fprintf(stdout, "QPS: avg=%.1f success=%.1f total=%d target_errors=%d generator_errors=%d\n",
		report.QPS.Avg, report.QPS.SuccessAvg, report.QPS.Total, report.QPS.TargetErrors, report.QPS.GeneratorErrors)
	fmt.Fprintf(stdout, "TPS: avg=%.1f success=%.1f total=%d target_errors=%d generator_errors=%d\n",
		report.TPS.Avg, report.TPS.SuccessAvg, report.TPS.Total, report.TPS.TargetErrors, report.TPS.GeneratorErrors)
	fmt.Fprintf(stdout, "latency ms: request p50=%.1f p95=%.1f p99=%.1f | transaction p50=%.1f p95=%.1f p99=%.1f\n",
		report.Latency.Request.P50MS, report.Latency.Request.P95MS, report.Latency.Request.P99MS,
		report.Latency.Transaction.P50MS, report.Latency.Transaction.P95MS, report.Latency.Transaction.P99MS)
	fmt.Fprintf(stdout, "generator: state=%s limited=%v cpu=%.0f%% gc=%.1f%% sched_p99=%.2fms\n",
		report.Generator.State, report.Quality.GeneratorLimited, report.Generator.CPU*100,
		report.Generator.GCCPU*100, report.Generator.SchedP99MS)
	if sys := report.Generator.System; sys != nil {
		fmt.Fprintf(stdout, "host: state=%s cpu=%.0f%% mem=%.0f%% (used %.0f/%.0f MB) disk=%.0f%% disk_io=%.1f/%.1f MB/s net=%.1f/%.1f MB/s\n",
			sys.Health, sys.CPU.Total*100, sys.Memory.UsedPercent*100, sys.Memory.UsedMB, sys.Memory.TotalMB,
			sys.DataDisk.UsedPercent*100, sys.DiskIO.ReadMBps, sys.DiskIO.WriteMBps, sys.NetIO.RecvMBps, sys.NetIO.SendMBps)
		for _, warning := range sys.Warnings {
			fmt.Fprintln(stdout, "host warning:", warning)
		}
	}
	for _, note := range report.Quality.Notes {
		fmt.Fprintln(stdout, "note:", note)
	}
	printThresholds(report)
	if len(report.Errors) == 0 {
		fmt.Fprintln(stdout, "errors: none")
	} else {
		for i, item := range report.Errors {
			if i >= 10 {
				break
			}
			fmt.Fprintf(stdout, "error: class=%-12s side=%-9s count=%-8d %s\n",
				item.Class, item.Side, item.Count, truncate(item.Message, 140))
		}
	}
}

// printThresholds prints the gate result table.
func printThresholds(report model.Report) {
	if len(report.Thresholds) == 0 {
		return
	}
	fmt.Fprintln(stdout, "thresholds:")
	for _, result := range report.Thresholds {
		status := "PASS"
		if !result.Passed {
			status = "FAIL"
		}
		fmt.Fprintf(stdout, "  %s %-32s actual=%.4f %s %.4f\n", status, result.Metric(), result.Actual, result.Op, result.Value)
	}
	if report.ThresholdAborted {
		fmt.Fprintln(stdout, "note: run was aborted by a failing threshold")
	}
}

// writeHTMLFile renders and writes a self-contained HTML report.
func writeHTMLFile(path string, report model.Report) error {
	data := crestloadreport.HTML(report)
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

// writeJUnitFile renders and writes a JUnit gate report.
func writeJUnitFile(path string, report model.Report) error {
	data := crestloadreport.JUnit(report)
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func writeReportFile(path string, report model.Report) error {
	data, err := marshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}
