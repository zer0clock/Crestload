package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"time"

	"crestload/internal/api"
	"crestload/internal/control"
	"crestload/internal/engine"
	"crestload/internal/health"
	"crestload/internal/hostmon"
	"crestload/internal/model"
	crestloadruntime "crestload/internal/runtime"
	"crestload/internal/scenario"
	"crestload/internal/store"
)

// Injectable package hooks. Production uses the real implementations; tests
// replace individual hooks to exercise error paths that a healthy machine can
// never trigger (and restore them immediately afterwards). The osExit hook lets
// tests cover main without terminating the test process.
var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
	osExit           = os.Exit
	getenv           = os.Getenv

	compile = compileScript

	// rawOptions is set by cmdRun before managerNew so the manager can hand the
	// optional raw sink to the engine; serve leaves it nil.
	rawOptions *engine.RawOptions

	storeNew           = store.New
	hostNew            = hostmon.New
	managerNew         = newManager
	apiNew             = api.New
	validateScript     = crestloadruntime.Validate
	parseScenario      = scenario.Parse
	engineNew          = engine.New
	marshalIndent      = json.MarshalIndent
	recoverInterrupted = func(st *store.Store, now time.Time) ([]string, error) {
		return st.RecoverInterrupted(now)
	}
	preflight = func(cfg model.RunConfig, dataDir string) []model.PreflightWarning {
		warnings := health.Preflight(cfg, dataDir)
		return append(warnings, hostmon.Preflight(dataDir)...)
	}
	// preflightWithDemand folds in the compiled scenario's socket footprint so
	// the port budget warns before an avoidable EADDRNOTAVAIL storm.
	preflightWithDemand = func(cfg model.RunConfig, dataDir string, demand model.SocketDemand) []model.PreflightWarning {
		warnings := health.PreflightWithDemand(cfg, dataDir, demand)
		return append(warnings, hostmon.Preflight(dataDir)...)
	}
	engineRun     = func(eng *engine.Engine, ctx context.Context) error { return eng.Run(ctx) }
	managerReport = func(mgr *control.Manager, runID string) (model.Report, error) {
		return mgr.Report(runID)
	}
	managerShutdown = func(mgr *control.Manager, ctx context.Context) error {
		return mgr.Shutdown(ctx)
	}
	serverShutdown = func(srv *http.Server, ctx context.Context) error { return srv.Shutdown(ctx) }
)

func compileScript(script model.Script, cfg model.RunConfig) (control.Runtime, error) {
	return crestloadruntime.Compile(script, cfg, getenv)
}
