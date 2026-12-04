package control

import (
	"sort"

	"crestload/internal/model"
)

// collectArtifacts runs the summary hook and stores its files beside the report.
func (m *Manager) collectArtifacts(st *runState, report *model.Report) {
	if st.rt == nil || m.deps.Store == nil {
		return
	}
	artifacts, err := st.rt.RenderSummary()
	if err != nil {
		m.log.Warn("summary hook failed", "run_id", st.id, "error", err)
		report.Quality.Notes = append(report.Quality.Notes, "summary hook failed: "+err.Error())
		return
	}
	if len(artifacts) == 0 {
		return
	}
	names := make([]string, 0, len(artifacts))
	for name, content := range artifacts {
		if err := m.deps.Store.WriteArtifact(st.id, name, []byte(content)); err != nil {
			m.log.Warn("write artifact failed", "run_id", st.id, "name", name, "error", err)
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	report.Artifacts = names
}

// Artifacts returns the stored summary artifacts for a run.
func (m *Manager) Artifacts(runID string) (map[string][]byte, error) {
	if m.deps.Store == nil {
		return nil, nil
	}
	return m.deps.Store.ReadArtifacts(runID)
}
