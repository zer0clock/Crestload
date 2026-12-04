package api

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crestload/internal/control"
	"crestload/internal/model"
)

func runStreamRequest(id string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/"+id+"/stream", nil)
	req.SetPathValue("id", id)
	return req
}

func snapshotManager(t *testing.T) *fakeManager {
	t.Helper()
	return &fakeManager{snapshot: model.Snapshot{RunID: "run_1", Status: model.RunStatusRunning}}
}

func TestStreamSnapshotError(t *testing.T) {
	mgr := &fakeManager{snapshotErr: control.ErrRunNotFound}
	rec := serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs/run_x/stream", nil)
	if rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "run_not_found" {
		t.Fatalf("stream missing run = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStreamUnsupported(t *testing.T) {
	mgr := snapshotManager(t)
	s := runsServer(t, mgr)
	w := &noFlushWriter{}
	s.handleStream(w, runStreamRequest("run_1"))
	if w.status != http.StatusInternalServerError {
		t.Fatalf("stream unsupported status = %d", w.status)
	}
}

func TestStreamInitialWriteError(t *testing.T) {
	mgr := snapshotManager(t)
	s := runsServer(t, mgr)
	w := newFailWriter(0)
	s.handleStream(w, runStreamRequest("run_1"))
	if !w.flushed {
		t.Fatal("stream never flushed headers")
	}
	if w.body.Len() != 0 {
		t.Fatalf("stream wrote body despite failing writer: %q", w.body.String())
	}
}

func TestStreamSubscribeErrorWritesDone(t *testing.T) {
	mgr := snapshotManager(t)
	mgr.subErr = control.ErrRunNotFound
	s := runsServer(t, mgr)
	rec := httptest.NewRecorder()
	runHandler(t, s.handleStream, rec, runStreamRequest("run_1"))
	body := rec.Body.String()
	if !strings.Contains(body, "event: done") || !strings.Contains(body, "run is not active") {
		t.Fatalf("done event body = %q", body)
	}
}

func TestStreamEventTypes(t *testing.T) {
	mgr := snapshotManager(t)
	ch := make(chan model.Event, 8)
	mgr.subCh = ch
	s := runsServer(t, mgr)
	ch <- model.Event{Type: "snapshot", Snapshot: &mgr.snapshot}
	ch <- model.Event{Type: "point", Point: &model.SeriesPoint{T: 1}}
	ch <- model.Event{Type: "state", Status: model.RunStatusStopping, Message: "stopping"}
	ch <- model.Event{Type: "custom", Message: "weird"}
	ch <- model.Event{Type: "done", RunID: "run_1", Status: model.RunStatusCompleted, Message: "finished"}
	close(ch)
	rec := httptest.NewRecorder()
	runHandler(t, s.handleStream, rec, runStreamRequest("run_1"))
	body := rec.Body.String()
	for _, event := range []string{"snapshot", "point", "state", "custom", "done"} {
		if !strings.Contains(body, "event: "+event) {
			t.Fatalf("stream event %q missing from %q", event, body)
		}
	}
	if mgr.unsubCount != 1 {
		t.Fatalf("stream unsubscribe calls = %d", mgr.unsubCount)
	}
}

func TestStreamChannelClosed(t *testing.T) {
	mgr := snapshotManager(t)
	ch := make(chan model.Event, 1)
	mgr.subCh = ch
	s := runsServer(t, mgr)
	ch <- model.Event{Type: "snapshot", Snapshot: &mgr.snapshot}
	close(ch)
	rec := httptest.NewRecorder()
	runHandler(t, s.handleStream, rec, runStreamRequest("run_1"))
	if !strings.Contains(rec.Body.String(), "event: snapshot") {
		t.Fatalf("stream body = %q", rec.Body.String())
	}
}

func TestStreamEventWriteError(t *testing.T) {
	mgr := snapshotManager(t)
	ch := make(chan model.Event, 2)
	mgr.subCh = ch
	s := runsServer(t, mgr)
	ch <- model.Event{Type: "point", Point: &model.SeriesPoint{T: 1}}
	w := newFailWriter(-1)
	w.failOn = func(p []byte) bool { return strings.Contains(string(p), "event: point") }
	runHandler(t, s.handleStream, w, runStreamRequest("run_1"))
	if !w.flushed {
		t.Fatal("stream never flushed")
	}
}

func TestStreamHeartbeatError(t *testing.T) {
	shortenHeartbeat(t)
	mgr := snapshotManager(t)
	mgr.subCh = make(chan model.Event)
	s := runsServer(t, mgr)
	w := newFailWriter(-1)
	w.failOn = func(p []byte) bool { return strings.Contains(string(p), ": ping") }
	runHandler(t, s.handleStream, w, runStreamRequest("run_1"))
	if !w.flushed || mgr.unsubCount != 1 {
		t.Fatalf("stream heartbeat failure flushed=%v unsub=%d", w.flushed, mgr.unsubCount)
	}
}

func TestStreamHeartbeatFlush(t *testing.T) {
	shortenHeartbeat(t)
	mgr := snapshotManager(t)
	mgr.subCh = make(chan model.Event)
	s := runsServer(t, mgr)
	ctx, cancel := context.WithCancel(context.Background())
	req := runStreamRequest("run_1").WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleStream(rec, req)
		close(done)
	}()
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not return")
	}
	if !strings.Contains(rec.Body.String(), ": ping") {
		t.Fatalf("stream heartbeat missing: %q", rec.Body.String())
	}
}

func TestStreamContextDone(t *testing.T) {
	mgr := snapshotManager(t)
	mgr.subCh = make(chan model.Event)
	s := runsServer(t, mgr)
	ctx, cancel := context.WithCancel(context.Background())
	req := runStreamRequest("run_1").WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleStream(rec, req)
		close(done)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream ignored context cancellation")
	}
	if mgr.unsubCount != 1 {
		t.Fatalf("stream unsubscribe calls = %d", mgr.unsubCount)
	}
}

func TestSSEDataAndWriteErrors(t *testing.T) {
	event := model.Event{Type: "custom", Message: "weird"}
	if data, ok := sseData(event).(model.Event); !ok || data.Message != "weird" {
		t.Fatalf("sseData(unknown) = %#v", sseData(event))
	}
	if data, ok := sseData(model.Event{Type: "state", Status: model.RunStatusStopping, Message: "stop"}).(map[string]any); !ok || data["status"] != model.RunStatusStopping {
		t.Fatalf("sseData(state) = %#v", sseData(model.Event{Type: "state"}))
	}
	if err := writeSSE(newFailWriter(0), "x", 1, map[string]bool{"ok": true}); err == nil {
		t.Fatal("writeSSE must surface write errors")
	}
	if err := writeSSE(httptest.NewRecorder(), "x", 1, math.NaN()); err == nil {
		t.Fatal("writeSSE must surface marshal errors")
	}
}
