package control

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/model"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testManager(evaluate func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult) *Manager {
	m, err := New(Deps{
		NewCollector:       func(CollectorOptions) Collector { return newFakeCollector() },
		NewHealth:          func(HealthOptions) HealthMonitor { return fakeHealth{} },
		EvaluateThresholds: evaluate,
		Logger:             quietLogger(),
	})
	if err != nil {
		panic(err)
	}
	return m
}

func testEngine(t *testing.T) *engine.Engine {
	t.Helper()
	eng, err := engine.New(engine.Config{Factory: fakeFactory{}, Recorder: newFakeCollector(), Logger: quietLogger()})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	return eng
}

func newThresholdRunState(t *testing.T, thresholds []model.Threshold) *runState {
	t.Helper()
	return &runState{
		id:         "run_t",
		cfg:        model.DefaultRunConfig(),
		startedAt:  time.Now().Add(-20 * time.Second),
		eng:        testEngine(t),
		thresholds: thresholds,
	}
}

func TestMergeThresholds(t *testing.T) {
	if got := mergeThresholds(nil, nil); got != nil {
		t.Fatalf("merge nil = %+v", got)
	}
	scenario := []model.Threshold{{Stat: "qps", Op: "gte", Value: 1}}
	run := []model.Threshold{{Stat: "tps", Op: "gte", Value: 2}}
	merged := mergeThresholds(scenario, run)
	if len(merged) != 2 || merged[0].Stat != "qps" || merged[1].Stat != "tps" {
		t.Fatalf("merged = %+v", merged)
	}
	if got := mergeThresholds(scenario, nil); len(got) != 1 {
		t.Fatalf("scenario only = %+v", got)
	}
	if got := mergeThresholds(nil, run); len(got) != 1 {
		t.Fatalf("run only = %+v", got)
	}
}

func TestAbortOnThresholdsSkipsWhenUnevaluable(t *testing.T) {
	if testManager(nil).abortOnThresholds(newThresholdRunState(t, nil), &model.Snapshot{}, time.Now()) {
		t.Fatal("nil evaluator aborted")
	}
	failing := []model.Threshold{{Stat: "qps", Op: "gte", Value: 9999, AbortOnFail: true}}
	st := newThresholdRunState(t, failing)
	st.thresholdAborted = true
	if testManager(func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return nil
	}).abortOnThresholds(st, &model.Snapshot{}, time.Now()) {
		t.Fatal("already aborted run aborted again")
	}
	noAbortable := []model.Threshold{{Stat: "qps", Op: "gte", Value: 9999}}
	if testManager(func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return nil
	}).abortOnThresholds(newThresholdRunState(t, noAbortable), &model.Snapshot{}, time.Now()) {
		t.Fatal("non-abort threshold aborted")
	}
	passing := func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return []model.ThresholdResult{{Threshold: failing[0], Passed: true}}
	}
	if testManager(passing).abortOnThresholds(newThresholdRunState(t, failing), &model.Snapshot{}, time.Now()) {
		t.Fatal("passing threshold aborted")
	}
	delayed := []model.Threshold{{Stat: "qps", Op: "gte", Value: 9999, AbortOnFail: true, DelayAbortEvalSeconds: 600}}
	withinDelay := func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return []model.ThresholdResult{{Threshold: delayed[0], Passed: false}}
	}
	if testManager(withinDelay).abortOnThresholds(newThresholdRunState(t, delayed), &model.Snapshot{}, time.Now()) {
		t.Fatal("aborted before delay")
	}
}

func TestAbortOnThresholdsStopsEngine(t *testing.T) {
	threshold := model.Threshold{Stat: "qps", Op: "gte", Value: 9999, AbortOnFail: true}
	st := newThresholdRunState(t, []model.Threshold{threshold})
	snap := model.Snapshot{Status: model.RunStatusRunning}
	evaluate := func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return []model.ThresholdResult{{Threshold: threshold, Actual: 1, Passed: false, Reason: "too low"}}
	}
	m := testManager(evaluate)
	if !m.abortOnThresholds(st, &snap, time.Now()) {
		t.Fatal("abort not triggered")
	}
	if !st.thresholdAborted || len(st.thresholdResults) != 1 || !st.thresholdResults[0].Aborted {
		t.Fatalf("state = aborted %v results %+v", st.thresholdAborted, st.thresholdResults)
	}
	if !snap.ThresholdAborted || len(snap.Thresholds) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(snap.Quality.Notes) != 1 || snap.Quality.Notes[0] == "" {
		t.Fatalf("notes = %+v", snap.Quality.Notes)
	}
}

func TestFinalizeThresholds(t *testing.T) {
	threshold := model.Threshold{Stat: "qps", Op: "gte", Value: 10, AbortOnFail: true}
	st := newThresholdRunState(t, nil)
	snap := model.Snapshot{}
	testManager(nil).finalizeThresholds(st, &snap, time.Now())
	if snap.Thresholds != nil {
		t.Fatal("nil evaluator wrote results")
	}
	st.thresholds = nil
	testManager(func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return []model.ThresholdResult{{Threshold: threshold}}
	}).finalizeThresholds(st, &snap, time.Now())
	if snap.Thresholds != nil {
		t.Fatal("empty thresholds wrote results")
	}
	st = newThresholdRunState(t, []model.Threshold{threshold})
	evaluate := func(model.Snapshot, []model.Threshold, time.Time) []model.ThresholdResult {
		return []model.ThresholdResult{
			{Threshold: threshold, Passed: false, Reason: "low"},
			{Threshold: model.Threshold{Stat: "tps", Op: "gte", Value: 1}, Passed: true},
		}
	}
	testManager(evaluate).finalizeThresholds(st, &snap, time.Now())
	if len(snap.Thresholds) != 2 || snap.Thresholds[0].Aborted {
		t.Fatalf("results = %+v", snap.Thresholds)
	}
	st.thresholdAborted = true
	testManager(evaluate).finalizeThresholds(st, &snap, time.Now())
	if !snap.Thresholds[0].Aborted {
		t.Fatalf("aborted flag missing: %+v", snap.Thresholds)
	}
	if snap.Thresholds[1].Aborted {
		t.Fatalf("passing threshold marked aborted: %+v", snap.Thresholds)
	}
	if len(st.thresholdResults) != 2 {
		t.Fatalf("state results = %d", len(st.thresholdResults))
	}
}
