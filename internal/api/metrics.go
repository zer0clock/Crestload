package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"crestload/internal/model"
	"crestload/internal/version"
)

// handleMetrics exposes the active run and host metrics in Prometheus text
// format. It is intentionally low-cardinality: per-name request metrics are
// omitted, errors are capped at the top classes.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var b strings.Builder
	fmt.Fprintf(&b, "# HELP crestload_build_info Build information.\n")
	fmt.Fprintf(&b, "# TYPE crestload_build_info gauge\n")
	fmt.Fprintf(&b, "crestload_build_info{version=%q,go_version=%q} 1\n",
		labelValue(version.Version), labelValue(version.GoVersion()))

	if s.opts.Host != nil {
		if system, ok := s.opts.Host.Current(); ok {
			writeHostMetrics(&b, system)
		}
	}

	active := s.opts.Manager.Active()
	if active == nil {
		b.WriteString("crestload_run_active 0\n")
	} else {
		b.WriteString("crestload_run_active 1\n")
		writeRunMetrics(&b, *active)
	}
	if _, err := w.Write([]byte(b.String())); err != nil {
		s.log.Warn("write metrics", "error", err)
	}
}

func writeHostMetrics(b *strings.Builder, system model.SystemSnapshot) {
	fmt.Fprintf(b, "crestload_host_cpu_ratio %s\n", formatFloat(system.CPU.Total))
	fmt.Fprintf(b, "crestload_host_memory_used_ratio %s\n", formatFloat(system.Memory.UsedPercent))
	fmt.Fprintf(b, "crestload_host_disk_used_ratio %s\n", formatFloat(system.DataDisk.UsedPercent))
	fmt.Fprintf(b, "crestload_host_disk_read_mbps %s\n", formatFloat(system.DiskIO.ReadMBps))
	fmt.Fprintf(b, "crestload_host_disk_write_mbps %s\n", formatFloat(system.DiskIO.WriteMBps))
	fmt.Fprintf(b, "crestload_host_net_recv_mbps %s\n", formatFloat(system.NetIO.RecvMBps))
	fmt.Fprintf(b, "crestload_host_net_send_mbps %s\n", formatFloat(system.NetIO.SendMBps))
}

func writeRunMetrics(b *strings.Builder, snap model.Snapshot) {
	fmt.Fprintf(b, "crestload_run_info{run_id=%q,name=%q,script=%q} 1\n",
		labelValue(snap.RunID), labelValue(snap.Name), labelValue(snap.Script.Name))
	fmt.Fprintf(b, "crestload_qps_current %s\n", formatFloat(snap.QPS.Current))
	fmt.Fprintf(b, "crestload_qps_avg %s\n", formatFloat(snap.QPS.Avg))
	fmt.Fprintf(b, "crestload_qps_success_avg %s\n", formatFloat(snap.QPS.SuccessAvg))
	fmt.Fprintf(b, "crestload_tps_current %s\n", formatFloat(snap.TPS.Current))
	fmt.Fprintf(b, "crestload_tps_avg %s\n", formatFloat(snap.TPS.Avg))
	fmt.Fprintf(b, "crestload_failure_rate %s\n", formatFloat(snap.QPS.FailureRate))
	fmt.Fprintf(b, "crestload_request_duration_seconds{quantile=%q} %s\n", "0.5", formatFloat(snap.Latency.Request.P50MS/1000))
	fmt.Fprintf(b, "crestload_request_duration_seconds{quantile=%q} %s\n", "0.95", formatFloat(snap.Latency.Request.P95MS/1000))
	fmt.Fprintf(b, "crestload_request_duration_seconds{quantile=%q} %s\n", "0.99", formatFloat(snap.Latency.Request.P99MS/1000))
	fmt.Fprintf(b, "crestload_requests_total{outcome=%q} %d\n", "success", snap.QPS.Success)
	fmt.Fprintf(b, "crestload_requests_total{outcome=%q} %d\n", "target_error", snap.QPS.TargetErrors)
	fmt.Fprintf(b, "crestload_requests_total{outcome=%q} %d\n", "generator_error", snap.QPS.GeneratorErrors)
	fmt.Fprintf(b, "crestload_transactions_total{outcome=%q} %d\n", "success", snap.TPS.Success)
	fmt.Fprintf(b, "crestload_transactions_total{outcome=%q} %d\n", "target_error", snap.TPS.TargetErrors)
	fmt.Fprintf(b, "crestload_transactions_total{outcome=%q} %d\n", "generator_error", snap.TPS.GeneratorErrors)
	fmt.Fprintf(b, "crestload_users{state=%q} %d\n", "target", snap.Users.Target)
	fmt.Fprintf(b, "crestload_users{state=%q} %d\n", "active", snap.Users.Active)
	fmt.Fprintf(b, "crestload_users{state=%q} %d\n", "spawned", snap.Users.Spawned)
	fmt.Fprintf(b, "crestload_users{state=%q} %d\n", "stopped", snap.Users.Stopped)
	fmt.Fprintf(b, "crestload_scheduled_iterations_total %d\n", snap.ScheduledIterations)
	fmt.Fprintf(b, "crestload_dropped_iterations_total %d\n", snap.DroppedIterations)
	fmt.Fprintf(b, "crestload_generator_cpu_ratio %s\n", formatFloat(snap.Generator.CPU))
	fmt.Fprintf(b, "crestload_generator_gc_cpu_ratio %s\n", formatFloat(snap.Generator.GCCPU))
	fmt.Fprintf(b, "crestload_generator_sched_p99_seconds %s\n", formatFloat(snap.Generator.SchedP99MS/1000))
	limited := 0
	if snap.Quality.GeneratorLimited {
		limited = 1
	}
	fmt.Fprintf(b, "crestload_generator_limited %d\n", limited)
	for i, item := range snap.Errors {
		if i >= 10 {
			break
		}
		fmt.Fprintf(b, "crestload_errors_total{side=%q,class=%q} %d\n",
			labelValue(item.Side), labelValue(item.Class), item.Count)
	}
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'g', -1, 64)
}

// labelValue escapes a Prometheus label value.
func labelValue(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	value = strings.ReplaceAll(value, "\n", "\\n")
	return value
}
