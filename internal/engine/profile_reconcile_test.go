package engine

import (
	"context"
	"testing"
)

func TestReconcileSkipsWhileDraining(t *testing.T) {
	eng, err := New(Config{RunID: "drain", RunConfig: loadCfg(t), Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	eng.Stop()
	eng.reconcile(context.Background(), 5)
	if users := eng.Users(); users.Spawned != 0 || users.Active != 0 {
		t.Fatalf("draining reconcile spawned VUs: %+v", users)
	}
}
