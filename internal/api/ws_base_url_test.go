package api

import (
	"net/http"
	"testing"

	"crestload/internal/control"
	"crestload/internal/model"
)

func TestStartRunForwardsWSBaseURL(t *testing.T) {
	script := model.Script{ID: "scr_1", Name: "demo", Type: model.ScriptTypeYAML, Content: "version: 1"}
	mgr := &fakeManager{startSnap: model.Snapshot{RunID: "run_1", Status: model.RunStatusRunning}}
	s := testServer(t, Options{
		Manager: mgr,
		Store:   &fakeStore{scripts: map[string]model.Script{"scr_1": script}},
		Compile: func(model.Script, model.RunConfig) (control.Runtime, error) { return nil, nil },
	})
	rec := serveJSON(s, http.MethodPost, "/api/v1/runs", map[string]any{
		"script_id": "scr_1", "ws_base_url": "ws://127.0.0.1:9000",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start run = %d %s", rec.Code, rec.Body.String())
	}
	if mgr.lastConfig.WSBaseURL != "ws://127.0.0.1:9000" {
		t.Fatalf("WSBaseURL = %q", mgr.lastConfig.WSBaseURL)
	}
}
