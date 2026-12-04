package report

import (
	"encoding/xml"
	"strings"
	"testing"

	"crestload/internal/model"
)

func sampleReport(status model.RunStatus) model.Report {
	return model.Report{
		SchemaVersion: model.ReportSchemaVersion,
		Snapshot: model.Snapshot{
			RunID:          "run_1",
			Status:         status,
			ElapsedSeconds: 12.5,
			QPS:            model.Rate{Avg: 100},
			TPS:            model.Rate{Avg: 40},
			Latency:        model.LatencySnapshot{Request: model.Quantiles{P95MS: 30}},
			Quality:        model.Quality{Notes: []string{"note one"}},
		},
	}
}

func TestJUnitPassedRun(t *testing.T) {
	report := sampleReport(model.RunStatusCompleted)
	report.Thresholds = []model.ThresholdResult{
		{Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 10}, Actual: 100, Passed: true},
	}
	data := JUnit(report)
	text := string(data)
	if !strings.HasPrefix(text, xml.Header) {
		t.Fatalf("missing xml header: %q", text[:40])
	}
	var suite junitTestSuite
	if err := xml.Unmarshal(data, &suite); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if suite.Tests != 2 || suite.Failures != 0 {
		t.Fatalf("tests/failures = %d/%d", suite.Tests, suite.Failures)
	}
	if suite.TestCases[0].Name != "run.completed" || suite.TestCases[1].Name != "qps" {
		t.Fatalf("cases = %+v", suite.TestCases)
	}
	if suite.Properties[0].Value != "run_1" {
		t.Fatalf("properties = %+v", suite.Properties)
	}
}

func TestJUnitFailedThresholdAndRun(t *testing.T) {
	report := sampleReport(model.RunStatusAborted)
	report.Thresholds = []model.ThresholdResult{
		{Threshold: model.Threshold{Stat: "qps", Op: "gte", Value: 1000}, Actual: 100, Passed: false, Reason: "qps below"},
	}
	data := JUnit(report)
	var suite junitTestSuite
	if err := xml.Unmarshal(data, &suite); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if suite.Tests != 2 || suite.Failures != 2 {
		t.Fatalf("tests/failures = %d/%d", suite.Tests, suite.Failures)
	}
	if !strings.Contains(string(data), "run status: aborted") {
		t.Fatalf("missing run failure message: %s", data)
	}
	if !strings.Contains(string(data), "qps below") {
		t.Fatalf("missing threshold failure message: %s", data)
	}
	if !strings.Contains(string(data), "note one") {
		t.Fatalf("missing quality note in body: %s", data)
	}
}
