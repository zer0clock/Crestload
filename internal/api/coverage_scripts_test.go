package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
)

func validValidator(t model.ScriptType, _ string) model.ValidationResult {
	return model.ValidationResult{Valid: true, Type: t, Summary: model.ValidationSummary{Flows: 1}}
}

func invalidValidator(model.ScriptType, string) model.ValidationResult {
	return model.ValidationResult{Valid: false, Errors: []model.ValidationError{{Line: 1, Message: "bad flow"}}}
}

func scriptStore() *fakeStore {
	return &fakeStore{scripts: map[string]model.Script{}}
}

func createPayload() map[string]any {
	return map[string]any{"name": "demo", "type": "yaml", "content": "version: 1"}
}

func TestHandleListScripts(t *testing.T) {
	metas := []model.ScriptMeta{
		{ID: "scr_a", Name: "a"}, {ID: "scr_b", Name: "b"}, {ID: "scr_c", Name: "c"},
	}
	fakeSt := &fakeStore{listScriptsFn: func() ([]model.ScriptMeta, error) { return metas, nil }}
	s := testServer(t, Options{Store: fakeSt})
	body := decodeResponse(t, serve(s, http.MethodGet, "/api/v1/scripts?limit=1&offset=1", nil))
	items, _ := body["items"].([]any)
	if body["total"] != float64(3) || len(items) != 1 {
		t.Fatalf("paged scripts = %+v", body)
	}
	body = decodeResponse(t, serve(s, http.MethodGet, "/api/v1/scripts?offset=99", nil))
	if items, _ := body["items"].([]any); len(items) != 0 {
		t.Fatalf("offset past end = %+v", body)
	}
	body = decodeResponse(t, serve(s, http.MethodGet, "/api/v1/scripts?limit=999", nil))
	if items, _ := body["items"].([]any); len(items) != 3 {
		t.Fatalf("limit clamp = %d", len(items))
	}

	fakeSt = &fakeStore{listScriptsFn: func() ([]model.ScriptMeta, error) { return nil, errors.New("boom") }}
	rec := serve(testServer(t, Options{Store: fakeSt}), http.MethodGet, "/api/v1/scripts", nil)
	if rec.Code != http.StatusInternalServerError || responseErrorCode(t, rec) != "store_error" {
		t.Fatalf("list store error = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGetAndDeleteScript(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fakeSt := scriptStore()
	fakeSt.scripts["scr_1"] = model.Script{ID: "scr_1", Name: "demo", Type: model.ScriptTypeYAML, Content: "v", CreatedAt: now}
	s := testServer(t, Options{Store: fakeSt})
	body := decodeResponse(t, serve(s, http.MethodGet, "/api/v1/scripts/scr_1", nil))
	if body["id"] != "scr_1" || body["content"] != "v" {
		t.Fatalf("get script = %+v", body)
	}
	if rec := serve(s, http.MethodGet, "/api/v1/scripts/missing", nil); rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "not_found" {
		t.Fatalf("get missing script = %d %s", rec.Code, rec.Body.String())
	}
	fakeSt.getScriptFn = func(string) (model.Script, error) { return model.Script{}, errors.New("disk") }
	if rec := serve(s, http.MethodGet, "/api/v1/scripts/scr_1", nil); rec.Code != http.StatusInternalServerError || responseErrorCode(t, rec) != "store_error" {
		t.Fatalf("get script store error = %d %s", rec.Code, rec.Body.String())
	}
	fakeSt.getScriptFn = nil
	if rec := serve(s, http.MethodDelete, "/api/v1/scripts/scr_1", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete script = %d %s", rec.Code, rec.Body.String())
	}
	fakeSt.deleteFn = func(string) error { return errors.New("locked") }
	if rec := serve(s, http.MethodDelete, "/api/v1/scripts/scr_1", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete script error = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleCreateScriptErrors(t *testing.T) {
	cases := []struct {
		name       string
		store      ScriptStore
		validate   ScriptValidator
		payload    any
		raw        string
		maxBytes   int64
		wantStatus int
		wantCode   string
	}{
		{"bad json", scriptStore(), validValidator, nil, "{", 0, 400, "invalid_json"},
		{"empty name", scriptStore(), validValidator, map[string]any{"name": " ", "type": "yaml", "content": "v"}, "", 0, 400, "invalid_script"},
		{"long name", scriptStore(), validValidator, map[string]any{"name": strings.Repeat("n", 121), "type": "yaml", "content": "v"}, "", 0, 400, "invalid_script"},
		{"no content", scriptStore(), validValidator, map[string]any{"name": "n", "type": "yaml", "content": ""}, "", 0, 400, "invalid_script"},
		{"too large", scriptStore(), validValidator, map[string]any{"name": "n", "type": "yaml", "content": "12345"}, "", 4, 413, "script_too_large"},
		{"bad type", scriptStore(), validValidator, map[string]any{"name": "n", "type": "python", "content": "v"}, "", 0, 400, "invalid_script"},
		{"invalid content", scriptStore(), invalidValidator, createPayload(), "", 0, 400, "invalid_script"},
		{"validator nil", scriptStore(), nil, createPayload(), "", 0, 400, "invalid_script"},
		{"save error", &fakeStore{saveScriptFn: func(model.Script) error { return errors.New("disk full") }}, validValidator, createPayload(), "", 0, 500, "store_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t, Options{Store: tc.store, Validate: tc.validate, MaxScriptBytes: tc.maxBytes})
			var rec = serveJSON(s, http.MethodPost, "/api/v1/scripts", tc.payload)
			if tc.raw != "" {
				rec = serve(s, http.MethodPost, "/api/v1/scripts", []byte(tc.raw))
			}
			if rec.Code != tc.wantStatus || responseErrorCode(t, rec) != tc.wantCode {
				t.Fatalf("%s = %d %s", tc.name, rec.Code, rec.Body.String())
			}
			if tc.name == "invalid content" && !strings.Contains(rec.Body.String(), `"details"`) {
				t.Fatalf("validation details missing: %s", rec.Body.String())
			}
		})
	}
}

func TestHandleCreateScriptSuccess(t *testing.T) {
	fakeSt := scriptStore()
	s := testServer(t, Options{Store: fakeSt, Validate: validValidator})
	rec := serveJSON(s, http.MethodPost, "/api/v1/scripts", createPayload())
	if rec.Code != http.StatusCreated {
		t.Fatalf("create script = %d %s", rec.Code, rec.Body.String())
	}
	body := decodeResponse(t, rec)
	id, _ := body["id"].(string)
	if !strings.HasPrefix(id, "scr_") || fakeSt.lastSaved.ID != id {
		t.Fatalf("created script = %+v saved=%+v", body, fakeSt.lastSaved)
	}
	if body["name"] != "demo" || body["type"] != "yaml" {
		t.Fatalf("created script metadata = %+v", body)
	}
}
