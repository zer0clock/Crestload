package control

import (
	"os"
	"runtime"
	"time"

	"crestload/internal/model"
	"crestload/internal/version"
)

func (m *Manager) environment(started time.Time) model.Environment {
	if m.deps.Environment != nil {
		env := m.deps.Environment()
		env.StartedAt = started
		return env
	}
	host, _ := os.Hostname()
	return model.Environment{
		Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH,
		CPUs: runtime.NumCPU(), GoVersion: runtime.Version(),
		CrestloadVersion: version.Version, StartedAt: started,
	}
}

func qualityNotes(warnings []model.PreflightWarning) []string {
	notes := make([]string, 0, len(warnings))
	for _, w := range warnings {
		if w.Level == "warn" || w.Level == "critical" {
			notes = append(notes, w.Message)
		}
	}
	return notes
}
