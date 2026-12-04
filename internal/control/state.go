package control

import (
	"context"
	"sync/atomic"
	"time"

	"crestload/internal/engine"
	"crestload/internal/model"
)

// runState is the mutable state of one active run. It lives in its own file so
// the manager lifecycle stays focused on orchestration.
type runState struct {
	id         string
	name       string
	cfg        model.RunConfig
	script     model.Script
	info       model.ScriptInfo
	baseURL    string
	startedAt  time.Time
	finishedAt *time.Time
	status     model.RunStatus
	collector  Collector
	health     HealthMonitor
	eng        *engine.Engine
	rt         Runtime
	preflight  []model.PreflightWarning
	target     *targetSampler
	content    string

	thresholds       []model.Threshold
	thresholdResults []model.ThresholdResult
	thresholdAborted bool

	statusVal atomic.Value // model.RunStatus
	snapshot  atomic.Value // model.Snapshot
	cancel    context.CancelFunc
	done      chan struct{}
	err       error
}

func (st *runState) setStatus(s model.RunStatus) { st.statusVal.Store(s) }

func (st *runState) getStatus() model.RunStatus {
	if v := st.statusVal.Load(); v != nil {
		return v.(model.RunStatus)
	}
	return ""
}
