package model

import (
	"encoding/json"
	"testing"
)

// TestReportSchemaVersion pins the persisted report schema. Bumping it requires
// readers to keep accepting older documents, so v1 reports must still decode.
func TestReportSchemaVersion(t *testing.T) {
	if ReportSchemaVersion != 2 {
		t.Fatalf("ReportSchemaVersion = %d, want 2", ReportSchemaVersion)
	}
}

// TestLegacyV1ReportDecodes guards the "JSON only grows" contract: a report
// written by an older binary must decode without error and leave new optional
// fields at their zero values.
func TestLegacyV1ReportDecodes(t *testing.T) {
	legacy := `{
  "schema_version": 1,
  "environment": {"hostname": "h", "os": "windows", "arch": "amd64", "cpus": 8},
  "script_content": "version: 1",
  "run_id": "run_old",
  "status": "completed",
  "started_at": "2026-01-01T00:00:00Z",
  "qps": {"avg": 100},
  "latency": {"request": {"p95_ms": 10}},
  "quality": {"generator_limited": false, "health_state": "ok"}
}`
	var report Report
	if err := json.Unmarshal([]byte(legacy), &report); err != nil {
		t.Fatalf("decode legacy report: %v", err)
	}
	if report.SchemaVersion != 1 || report.RunID != "run_old" {
		t.Fatalf("schema/run = %d/%q", report.SchemaVersion, report.RunID)
	}
	if report.QPS.Avg != 100 || report.Latency.Request.P95MS != 10 {
		t.Fatalf("metrics not decoded: qps=%v p95=%v", report.QPS.Avg, report.Latency.Request.P95MS)
	}
}
