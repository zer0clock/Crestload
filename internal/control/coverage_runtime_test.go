package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/exec"
	"crestload/internal/model"
)

type blockingFactory struct{ release chan struct{} }

func (f blockingFactory) NewVU(int, exec.Host) (engine.Executor, error) {
	return &blockingExecutor{release: f.release}, nil
}

type blockingExecutor struct{ release chan struct{} }

func (e *blockingExecutor) Start(context.Context) error { return nil }
func (e *blockingExecutor) Iterate(context.Context) error {
	<-e.release
	return nil
}
func (e *blockingExecutor) Stop(context.Context) {}

type seriesCollector struct {
	*fakeCollector
	series []model.SeriesPoint
}

func (c *seriesCollector) Series() []model.SeriesPoint { return c.series }

func startBlockedRun(t *testing.T, mgr *Manager) (model.Snapshot, chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	cfg := quickConfig()
	snap, err := mgr.Start(context.Background(), cfg,
		model.Script{ID: "scr_x", Name: "blocked", Type: model.ScriptTypeYAML, Content: "v"},
		stubRuntime{baseURL: "http://127.0.0.1:1", factory: blockingFactory{release: release}})
	if err != nil {
		t.Fatal(err)
	}
	// Let the engine spawn the blocking VU so abort cannot finish instantly.
	time.Sleep(250 * time.Millisecond)
	return snap, release
}

func TestManagerWithoutStore(t *testing.T) {
	preflightDataDir := "unset"
	mgr, _ := newConfiguredManager(t, func(d *Deps) {
		d.Store = nil
		d.Host = nil
		d.Environment = nil
		d.Preflight = func(_ model.RunConfig, dataDir string) []model.PreflightWarning {
			preflightDataDir = dataDir
			return nil
		}
	})
	cfg := quickConfig()
	snap, err := mgr.Start(context.Background(), cfg,
		model.Script{ID: "scr_x", Name: "nostore", Type: model.ScriptTypeYAML, Content: "v"},
		stubRuntime{baseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if preflightDataDir != "" {
		t.Fatalf("preflight data dir without store = %q, want empty", preflightDataDir)
	}
	report, err := mgr.Report(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Environment.Hostname == "" {
		t.Fatalf("active report environment = %+v", report.Environment)
	}
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
	if items, total, err := mgr.List(10, 0, model.RunListFilter{}); err != nil || items != nil || total != 0 {
		t.Fatalf("List without store = %v/%d, %v", items, total, err)
	}
	if err := mgr.Delete("run_x"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Delete without store = %v", err)
	}
	if _, err := mgr.Get("run_x"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Get without store = %v", err)
	}
	if _, err := mgr.Snapshot("run_x", 0); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Snapshot without store = %v", err)
	}
	if _, err := mgr.Report("run_x"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Report without store = %v", err)
	}
}

func TestShutdownContextExpired(t *testing.T) {
	mgr, _ := newConfiguredManager(t, nil)
	snap, release := startBlockedRun(t, mgr)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mgr.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Shutdown with canceled context = %v", err)
	}
	close(release)
	waitInactive(t, mgr, 5*time.Second)
	if err := mgr.Stop(snap.RunID); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("stopped run is gone, Stop = %v", err)
	}
}

func TestAbortGraceFinishesBlockedRun(t *testing.T) {
	oldGrace := abortGrace
	abortGrace = 30 * time.Millisecond
	defer func() { abortGrace = oldGrace }()
	mgr, st := newConfiguredManager(t, nil)
	snap, release := startBlockedRun(t, mgr)
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 2*time.Second)
	report, err := st.GetReport(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.RunStatusAborted {
		t.Fatalf("report status after grace abort = %s", report.Status)
	}
	close(release)
	waitInactive(t, mgr, 5*time.Second)
}

func TestSnapshotLiveSeriesLimit(t *testing.T) {
	collector := &seriesCollector{
		fakeCollector: newFakeCollector(),
		series:        []model.SeriesPoint{{T: 1}, {T: 2}, {T: 3}},
	}
	mgr, _ := newConfiguredManager(t, func(d *Deps) {
		d.NewCollector = func(CollectorOptions) Collector { return collector }
	})
	cfg := quickConfig()
	snap, err := mgr.Start(context.Background(), cfg,
		model.Script{ID: "scr_x", Name: "series", Type: model.ScriptTypeYAML, Content: "v"},
		stubRuntime{baseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	limited, err := mgr.Snapshot(snap.RunID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited.Series) != 1 || limited.Series[0].T != 3 {
		t.Fatalf("live limited series = %+v", limited.Series)
	}
	full, err := mgr.Snapshot(snap.RunID, 0)
	if err != nil || len(full.Series) != 3 {
		t.Fatalf("live full series = %d, %v", len(full.Series), err)
	}
	live, err := mgr.Get(snap.RunID)
	if err != nil || live.RunID != snap.RunID {
		t.Fatalf("Get live = %+v, %v", live, err)
	}
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
}
