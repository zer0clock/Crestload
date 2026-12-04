package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/store"
)

func TestManagerSnapshotAndSubscription(t *testing.T) {
	mgr, _ := newTestManager(t)
	if mgr.Active() != nil {
		t.Fatal("fresh manager should be idle")
	}
	if _, err := mgr.Get("missing"); !errors.Is(err, ErrRunNotFound) && !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get missing = %v", err)
	}
	if err := mgr.Stop("missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Stop missing = %v", err)
	}
	if err := mgr.Abort("missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Abort missing = %v", err)
	}
	if _, _, err := mgr.Subscribe("missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("Subscribe missing = %v", err)
	}
	if err := mgr.Shutdown(context.Background()); err != nil {
		t.Fatalf("idle shutdown: %v", err)
	}

	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 100
	cfg.DurationSeconds = 1
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Snapshot(snap.RunID, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Report(snap.RunID); err != nil {
		t.Fatal(err)
	}
	ch, unsub, err := mgr.Subscribe(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	unsub()
	_ = ch
	time.Sleep(150 * time.Millisecond)
	if err := mgr.Delete(snap.RunID); !errors.Is(err, ErrRunActive) {
		t.Fatalf("Delete active = %v", err)
	}
	if err := mgr.Abort(snap.RunID); err != nil {
		t.Fatal(err)
	}
	waitInactive(t, mgr, 5*time.Second)
	if _, err := mgr.Get(snap.RunID); err != nil {
		t.Fatalf("Get persisted: %v", err)
	}
	if _, err := mgr.Snapshot(snap.RunID, 5); err != nil {
		t.Fatalf("Snapshot persisted: %v", err)
	}
}

func TestManagerShutdownActiveRun(t *testing.T) {
	mgr, _ := newTestManager(t)
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 100
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := mgr.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if mgr.Active() != nil {
		t.Fatal("manager still active after shutdown")
	}
	report, err := mgr.Report(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.RunStatusAborted {
		t.Fatalf("shutdown status = %s", report.Status)
	}
}

func TestManagerSystemMetricsAndPointEvents(t *testing.T) {
	mgr, _ := newTestManager(t)
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 100
	cfg.DurationSeconds = 1
	cfg.Normalize()
	snap, err := mgr.Start(context.Background(), cfg, model.Script{Name: "test", Type: model.ScriptTypeYAML, Content: "version: 1"}, fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Generator.System == nil {
		t.Fatal("initial snapshot has no system metrics")
	}
	ch, unsub, err := mgr.Subscribe(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()
	deadline := time.After(3 * time.Second)
	gotPoint := false
	for !gotPoint {
		select {
		case ev := <-ch:
			if ev.Type == "point" && ev.Point != nil {
				gotPoint = true
			}
		case <-deadline:
			t.Fatal("no realtime point event with system metrics")
		}
	}
	waitInactive(t, mgr, 5*time.Second)
	report, err := mgr.Report(snap.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Generator.System == nil {
		t.Fatal("final report has no system metrics")
	}
	if report.Generator.System.Memory.TotalMB != 16000 {
		t.Fatalf("system memory = %+v", report.Generator.System.Memory)
	}
}
