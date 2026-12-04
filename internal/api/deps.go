package api

import (
	"context"

	"crestload/internal/control"
	"crestload/internal/model"
)

// RunManager is the run lifecycle surface the HTTP API depends on. It is an
// interface so handlers can be tested with deterministic fakes; the production
// implementation is *control.Manager.
type RunManager interface {
	Active() *model.Snapshot
	Start(ctx context.Context, cfg model.RunConfig, script model.Script, rt control.Runtime) (model.Snapshot, error)
	Stop(runID string) error
	Abort(runID string) error
	Delete(runID string) error
	Report(runID string) (model.Report, error)
	Snapshot(runID string, seriesLimit int) (model.Snapshot, error)
	List(limit, offset int, filter model.RunListFilter) ([]model.RunSummary, int, error)
	Subscribe(runID string) (<-chan model.Event, func(), error)
	// Artifacts returns summary-hook files stored for a run.
	Artifacts(runID string) (map[string][]byte, error)
}

// ScriptStore is the scenario persistence surface the HTTP API depends on.
// The production implementation is *store.Store.
type ScriptStore interface {
	GetScript(id string) (model.Script, error)
	ListScripts() ([]model.ScriptMeta, error)
	SaveScript(script model.Script) error
	DeleteScript(id string) error
}
