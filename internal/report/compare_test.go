package report

import (
	"strings"
	"testing"

	"crestload/internal/model"
)

func compareReport() model.Report {
	return model.Report{
		SchemaVersion: model.ReportSchemaVersion,
		Snapshot: model.Snapshot{
			RunID:          "run_base",
			Status:         model.RunStatusCompleted,
			Script:         model.ScriptInfo{Name: "s", Hash: "sha256:abc"},
			Config:         model.RunConfig{Users: 10},
			ElapsedSeconds: 60,
			QPS:            model.Rate{Avg: 1000, FailureRate: 0.01},
			TPS:            model.Rate{Avg: 200},
			Latency:        model.LatencySnapshot{Request: model.Quantiles{P95MS: 50, P99MS: 80}},
		},
	}
}

func TestCompareNoRegressions(t *testing.T) {
	base := compareReport()
	next := compareReport()
	next.RunID = "run_new"
	next.QPS.Avg = 1100
	next.Latency.Request.P95MS = 45
	result := Compare(base, next, CompareOptions{})
	if !result.SameScript || len(result.Regressions) != 0 || result.Failed {
		t.Fatalf("result = %+v", result)
	}
	if result.QPS.DeltaPct != 10 || result.QPS.Regress {
		t.Fatalf("qps delta = %+v", result.QPS)
	}
	text := result.Text()
	if !strings.Contains(text, "no regressions detected") || !strings.Contains(text, "baseline: run_base") {
		t.Fatalf("text = %q", text)
	}
}

func TestCompareRegressions(t *testing.T) {
	base := compareReport()
	next := compareReport()
	next.RunID = "run_new"
	next.Script.Hash = "sha256:other"
	next.Config.Users = 20
	next.QPS.Avg = 700
	next.QPS.FailureRate = 0.5
	next.Latency.Request.P95MS = 100
	next.Latency.Request.P99MS = 200
	next.DroppedIterations = 100
	result := Compare(base, next, CompareOptions{MaxRegressPct: 5, FailOnRegression: true})
	if result.SameScript {
		t.Fatal("different script hashes compared as same")
	}
	if !result.Failed || len(result.Regressions) < 5 {
		t.Fatalf("result = %+v", result)
	}
	text := result.Text()
	for _, want := range []string{"warning:", "script hash differs", "user count differs", "regressions:"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text missing %q: %s", want, text)
		}
	}
	if !strings.Contains(text, "!") {
		t.Fatalf("text has no regression marker: %s", text)
	}
}

func TestCompareSkipsUserWarningWithProfiles(t *testing.T) {
	base := compareReport()
	base.Config.Profile = &model.LoadProfile{Executor: model.ExecutorConstantVUs, Stages: []model.Stage{{Target: 5, DurationSeconds: 10}}}
	next := compareReport()
	next.Config.Profile = base.Config.Profile
	next.Config.Users = 99
	result := Compare(base, next, CompareOptions{})
	for _, warning := range result.Warnings {
		if strings.Contains(warning, "user count") {
			t.Fatalf("unexpected user warning: %+v", result.Warnings)
		}
	}
}

func TestCompareZeroBaseline(t *testing.T) {
	base := model.Report{Snapshot: model.Snapshot{RunID: "a"}}
	next := model.Report{Snapshot: model.Snapshot{RunID: "b"}}
	result := Compare(base, next, CompareOptions{})
	if result.SameScript {
		t.Fatal("empty hashes compared as same script")
	}
	// zero vs zero is not a regression: the base==0 threshold is absolute 0.001.
	if result.P95RequestMS.Regress || result.QPS.Regress || result.Failed {
		t.Fatalf("zero delta reported as regression: %+v", result)
	}
	if result.QPS.DeltaPct != 0 {
		t.Fatalf("zero base delta pct = %v", result.QPS.DeltaPct)
	}
}
