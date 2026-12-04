package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"crestload/internal/model"
)

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, err := s.opts.Manager.Snapshot(id, 600)
	if err != nil {
		writeRunError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unsupported", "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	seq := int64(0)
	if err := writeSSE(w, "snapshot", 0, snap); err != nil {
		return
	}
	flusher.Flush()

	ch, unsub, err := s.opts.Manager.Subscribe(id)
	if err != nil {
		_ = writeSSE(w, "done", 1, map[string]any{"run_id": id, "status": snap.Status, "message": "run is not active"})
		flusher.Flush()
		return
	}
	defer unsub()

	heartbeat := time.NewTicker(sseHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			seq++
			data := sseData(ev)
			if err := writeSSE(w, ev.Type, seq, data); err != nil {
				return
			}
			flusher.Flush()
			if ev.Type == "done" {
				return
			}
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// sseHeartbeat is the keep-alive interval for both SSE endpoints. It is a
// variable so tests can shorten it instead of waiting 15 seconds.
var sseHeartbeat = 15 * time.Second

// sseData converts a live run event into the JSON payload of one SSE frame.
// Unknown event types are forwarded verbatim so new event kinds stay visible.
func sseData(ev model.Event) any {
	switch ev.Type {
	case "snapshot":
		return ev.Snapshot
	case "point":
		return ev.Point
	case "state":
		return map[string]any{"status": ev.Status, "message": ev.Message}
	case "done":
		return map[string]any{"run_id": ev.RunID, "status": ev.Status, "message": ev.Message}
	}
	return ev
}

func writeSSE(w io.Writer, event string, id int64, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\nid: %d\ndata: %s\n\n", event, id, payload); err != nil {
		return err
	}
	return nil
}
