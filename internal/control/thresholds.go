package control

import (
	"time"

	"crestload/internal/model"
)

// mergeThresholds merges scenario-level thresholds (first) with run-level
// thresholds. Duplicates are intentionally kept: both are user assertions.
func mergeThresholds(scenario, run []model.Threshold) []model.Threshold {
	if len(scenario) == 0 && len(run) == 0 {
		return nil
	}
	out := make([]model.Threshold, 0, len(scenario)+len(run))
	out = append(out, scenario...)
	out = append(out, run...)
	return out
}

// abortOnThresholds evaluates abort_on_fail thresholds and gracefully stops the
// engine when one fails after its delay. It mutates snap so the abort is visible
// in the same live snapshot and publishes a threshold event.
func (m *Manager) abortOnThresholds(st *runState, snap *model.Snapshot, now time.Time) bool {
	if m.deps.EvaluateThresholds == nil || st.thresholdAborted || len(st.thresholds) == 0 {
		return false
	}
	abortable := make([]model.Threshold, 0, len(st.thresholds))
	for _, threshold := range st.thresholds {
		if threshold.AbortOnFail {
			abortable = append(abortable, threshold)
		}
	}
	if len(abortable) == 0 {
		return false
	}
	elapsed := now.Sub(st.startedAt)
	var failed []model.ThresholdResult
	for _, result := range m.deps.EvaluateThresholds(*snap, abortable, now) {
		if result.Passed {
			continue
		}
		delay := time.Duration(result.Threshold.DelayAbortEvalSeconds) * time.Second
		if elapsed < delay {
			continue
		}
		result.Aborted = true
		failed = append(failed, result)
	}
	if len(failed) == 0 {
		return false
	}
	st.thresholdAborted = true
	st.thresholdResults = failed
	snap.ThresholdAborted = true
	snap.Thresholds = failed
	snap.Quality.Notes = append(snap.Quality.Notes, "run aborted by threshold: "+failed[0].Metric())
	m.publish(st, model.Event{Type: "threshold", RunID: st.id, Thresholds: failed, Message: "threshold failed: " + failed[0].Metric()})
	st.eng.Stop()
	return true
}

// finalizeThresholds evaluates every threshold against the final snapshot.
func (m *Manager) finalizeThresholds(st *runState, snap *model.Snapshot, now time.Time) {
	if m.deps.EvaluateThresholds == nil || len(st.thresholds) == 0 {
		return
	}
	results := m.deps.EvaluateThresholds(*snap, st.thresholds, now)
	if st.thresholdAborted {
		for i := range results {
			if results[i].Passed || !results[i].Threshold.AbortOnFail {
				continue
			}
			results[i].Aborted = true
		}
	}
	st.thresholdResults = results
	snap.Thresholds = results
}
