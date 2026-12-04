package control

import (
	"time"

	"crestload/internal/model"
)

func (m *Manager) attachHost(gen *model.GeneratorSnapshot) {
	if m.deps.Host == nil {
		return
	}
	if sys, ok := m.deps.Host(); ok {
		gen.System = &sys
	}
}

func (m *Manager) buildSnapshot(st *runState, now time.Time, includeSeries bool) model.Snapshot {
	snap := st.collector.Snapshot(now, includeSeries)
	snap.RunID = st.id
	snap.Name = st.name
	snap.Status = st.getStatus()
	snap.StartedAt = st.startedAt
	snap.FinishedAt = st.finishedAt
	snap.ElapsedSeconds = now.Sub(st.startedAt).Seconds()
	snap.Config = st.cfg.Redacted()
	snap.Script = st.info
	snap.Users = st.eng.Users()
	snap.Preflight = st.preflight
	snap.Thresholds = st.thresholdResults
	snap.ThresholdAborted = st.thresholdAborted
	if snap.Quality.HealthState == "" {
		snap.Quality.HealthState = st.health.State()
	}
	if snap.Quality.HealthState == "" {
		snap.Quality.HealthState = model.HealthOK
	}
	snap.Quality.GeneratorLimited = snap.Quality.GeneratorLimited || st.health.Limited()
	if len(snap.Quality.Notes) == 0 {
		snap.Quality.Notes = qualityNotes(st.preflight)
	}
	return snap
}

func (m *Manager) updateSnapshot(st *runState, snap model.Snapshot) {
	st.snapshot.Store(snap)
}
