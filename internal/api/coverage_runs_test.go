package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"crestload/internal/control"
	"crestload/internal/model"
	"crestload/internal/store"
)

func runsServer(t *testing.T, mgr *fakeManager) *Server {
	t.Helper()
	return testServer(t, Options{Manager: mgr})
}

func TestHandleListRuns(t *testing.T) {
	mgr := &fakeManager{listErr: errors.New("db down")}
	rec := serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs?limit=5&offset=2", nil)
	if rec.Code != http.StatusInternalServerError || responseErrorCode(t, rec) != "store_error" {
		t.Fatalf("list error = %d %s", rec.Code, rec.Body.String())
	}
	if mgr.listLimit != 5 || mgr.listOffset != 2 {
		t.Fatalf("list paging = %d,%d", mgr.listLimit, mgr.listOffset)
	}

	mgr = &fakeManager{listItems: nil, listTotal: 0}
	rec = serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty list = %d %s", rec.Code, rec.Body.String())
	}

	mgr = &fakeManager{listItems: []model.RunSummary{{RunID: "run_1", Status: model.RunStatusCompleted}}, listTotal: 1}
	body := decodeResponse(t, serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs", nil))
	if body["total"] != float64(1) {
		t.Fatalf("list total = %v", body["total"])
	}
}

func TestHandleStartRunErrors(t *testing.T) {
	script := model.Script{ID: "scr_1", Name: "demo", Type: model.ScriptTypeYAML, Content: "version: 1"}
	newStore := func() *fakeStore { return &fakeStore{scripts: map[string]model.Script{"scr_1": script}} }
	okCompile := func(model.Script, model.RunConfig) (control.Runtime, error) { return nil, nil }

	cases := []struct {
		name       string
		mgr        *fakeManager
		store      *fakeStore
		compile    Compiler
		payload    any
		raw        string
		wantStatus int
		wantCode   string
	}{
		{"bad json", &fakeManager{}, newStore(), okCompile, nil, "{", 400, "invalid_json"},
		{"unknown field", &fakeManager{}, newStore(), okCompile, map[string]any{"script_id": "scr_1", "bogus": 1}, "", 400, "invalid_json"},
		{"missing script", &fakeManager{}, newStore(), okCompile, map[string]any{}, "", 400, "invalid_run"},
		{"store not found", &fakeManager{}, &fakeStore{getScriptFn: func(string) (model.Script, error) { return model.Script{}, store.ErrNotFound }}, okCompile, map[string]any{"script_id": "scr_x"}, "", 404, "not_found"},
		{"store error", &fakeManager{}, &fakeStore{getScriptFn: func(string) (model.Script, error) { return model.Script{}, errors.New("disk gone") }}, okCompile, map[string]any{"script_id": "scr_x"}, "", 500, "store_error"},
		{"compiler nil", &fakeManager{}, newStore(), nil, map[string]any{"script_id": "scr_1"}, "", 500, "compiler_unavailable"},
		{"compile error", &fakeManager{}, newStore(), func(model.Script, model.RunConfig) (control.Runtime, error) { return nil, errors.New("bad yaml") }, map[string]any{"script_id": "scr_1"}, "", 400, "invalid_script"},
		{"run active", &fakeManager{startErr: control.ErrRunActive}, newStore(), okCompile, map[string]any{"script_id": "scr_1"}, "", 409, "run_active"},
		{"run missing", &fakeManager{startErr: control.ErrRunNotFound}, newStore(), okCompile, map[string]any{"script_id": "scr_1"}, "", 404, "run_not_found"},
		{"invalid run", &fakeManager{startErr: control.ErrInvalid}, newStore(), okCompile, map[string]any{"script_id": "scr_1"}, "", 400, "invalid_run"},
		{"internal", &fakeManager{startErr: errors.New("boom")}, newStore(), okCompile, map[string]any{"script_id": "scr_1"}, "", 500, "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t, Options{Manager: tc.mgr, Store: tc.store, Compile: tc.compile})
			var rec *httptest.ResponseRecorder
			if tc.raw != "" {
				rec = serve(s, http.MethodPost, "/api/v1/runs", []byte(tc.raw))
			} else {
				rec = serveJSON(s, http.MethodPost, "/api/v1/runs", tc.payload)
			}
			if rec.Code != tc.wantStatus || responseErrorCode(t, rec) != tc.wantCode {
				t.Fatalf("%s = %d %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	mgr := &fakeManager{startSnap: model.Snapshot{RunID: "run_new", Status: model.RunStatusRunning}}
	s := testServer(t, Options{Manager: mgr, Store: newStore(), Compile: okCompile})
	rec := serveJSON(s, http.MethodPost, "/api/v1/runs", map[string]any{"script_id": "scr_1", "users": 2})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start run = %d %s", rec.Code, rec.Body.String())
	}
	if mgr.startCalls != 1 {
		t.Fatalf("manager Start calls = %d", mgr.startCalls)
	}
	if body := decodeResponse(t, rec); body["run_id"] != "run_new" {
		t.Fatalf("start body = %+v", body)
	}
}

func TestHandleActiveRun(t *testing.T) {
	rec := serve(runsServer(t, &fakeManager{}), http.MethodGet, "/api/v1/runs/active", nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "null" {
		t.Fatalf("active run idle = %d %q", rec.Code, rec.Body.String())
	}
	active := model.Snapshot{RunID: "run_live", Status: model.RunStatusRunning}
	body := decodeResponse(t, serve(runsServer(t, &fakeManager{active: &active}), http.MethodGet, "/api/v1/runs/active", nil))
	if body["run_id"] != "run_live" {
		t.Fatalf("active run = %+v", body)
	}
}

func TestHandleGetRunSeriesLimit(t *testing.T) {
	mgr := &fakeManager{snapshot: model.Snapshot{RunID: "run_1", Status: model.RunStatusRunning}}
	s := runsServer(t, mgr)
	if rec := serve(s, http.MethodGet, "/api/v1/runs/run_1", nil); rec.Code != http.StatusOK || mgr.snapshotLimit != 600 {
		t.Fatalf("get run default = %d limit=%d", rec.Code, mgr.snapshotLimit)
	}
	if rec := serve(s, http.MethodGet, "/api/v1/runs/run_1?series=7", nil); rec.Code != http.StatusOK || mgr.snapshotLimit != 7 {
		t.Fatalf("get run series = %d limit=%d", rec.Code, mgr.snapshotLimit)
	}
	if rec := serve(s, http.MethodGet, "/api/v1/runs/run_1?series=abc", nil); rec.Code != http.StatusOK || mgr.snapshotLimit != 600 {
		t.Fatalf("get run bad series = %d limit=%d", rec.Code, mgr.snapshotLimit)
	}
	mgr.snapshotErr = control.ErrRunNotFound
	if rec := serve(s, http.MethodGet, "/api/v1/runs/run_x", nil); rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "run_not_found" {
		t.Fatalf("get missing run = %d %s", rec.Code, rec.Body.String())
	}
	mgr.snapshotErr = store.ErrNotFound
	if rec := serve(s, http.MethodGet, "/api/v1/runs/run_x", nil); rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "not_found" {
		t.Fatalf("get persisted-missing = %d %s", rec.Code, rec.Body.String())
	}
	mgr.snapshotErr = errors.New("boom")
	if rec := serve(s, http.MethodGet, "/api/v1/runs/run_x", nil); rec.Code != http.StatusInternalServerError || responseErrorCode(t, rec) != "internal" {
		t.Fatalf("get run internal = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleRunActions(t *testing.T) {
	mgr := &fakeManager{}
	s := runsServer(t, mgr)
	for _, action := range []string{"stop", "abort"} {
		rec := serve(s, http.MethodPost, "/api/v1/runs/run_1/"+action, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("%s = %d %s", action, rec.Code, rec.Body.String())
		}
	}
	if rec := serve(s, http.MethodDelete, "/api/v1/runs/run_1", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	mgr.stopErr = control.ErrRunNotFound
	if rec := serve(s, http.MethodPost, "/api/v1/runs/run_1/stop", nil); rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "run_not_found" {
		t.Fatalf("stop missing = %d %s", rec.Code, rec.Body.String())
	}
	mgr.abortErr = errors.New("boom")
	if rec := serve(s, http.MethodPost, "/api/v1/runs/run_1/abort", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("abort internal = %d %s", rec.Code, rec.Body.String())
	}
	mgr.deleteErr = control.ErrRunActive
	if rec := serve(s, http.MethodDelete, "/api/v1/runs/run_1", nil); rec.Code != http.StatusConflict || responseErrorCode(t, rec) != "run_active" {
		t.Fatalf("delete active = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGetReport(t *testing.T) {
	report := model.Report{SchemaVersion: 1, Snapshot: model.Snapshot{RunID: "run_1", Status: model.RunStatusCompleted}}
	body := decodeResponse(t, serve(runsServer(t, &fakeManager{report: report}), http.MethodGet, "/api/v1/runs/run_1/report", nil))
	if body["run_id"] != "run_1" || body["schema_version"] != float64(1) {
		t.Fatalf("report = %+v", body)
	}
	mgr := &fakeManager{reportErr: control.ErrRunNotFound}
	rec := serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs/run_1/report", nil)
	if rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "run_not_found" {
		t.Fatalf("report missing = %d %s", rec.Code, rec.Body.String())
	}
}
