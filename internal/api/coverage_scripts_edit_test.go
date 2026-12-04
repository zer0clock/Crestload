package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/store"
)

func TestHandleUpdateScript(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	existing := model.Script{ID: "scr_1", Name: "old", Type: model.ScriptTypeYAML, Content: "old", CreatedAt: now}
	fakeSt := scriptStore()
	fakeSt.scripts["scr_1"] = existing
	s := testServer(t, Options{Store: fakeSt, Validate: validValidator})
	rec := serveJSON(s, http.MethodPut, "/api/v1/scripts/scr_1", map[string]any{"name": "new", "type": "yaml", "content": "version: 2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	body := decodeResponse(t, rec)
	if body["id"] != "scr_1" || body["name"] != "new" {
		t.Fatalf("updated script = %+v", body)
	}
	if !fakeSt.lastSaved.CreatedAt.Equal(now) || fakeSt.lastSaved.Name != "new" {
		t.Fatalf("saved update = %+v", fakeSt.lastSaved)
	}

	fakeSt.getScriptFn = func(string) (model.Script, error) { return model.Script{}, store.ErrNotFound }
	if rec := serve(s, http.MethodPut, "/api/v1/scripts/missing", []byte("{}")); rec.Code != http.StatusNotFound || responseErrorCode(t, rec) != "not_found" {
		t.Fatalf("update missing = %d %s", rec.Code, rec.Body.String())
	}
	fakeSt.getScriptFn = nil
	if rec := serve(s, http.MethodPut, "/api/v1/scripts/scr_1", []byte("{")); rec.Code != http.StatusBadRequest || responseErrorCode(t, rec) != "invalid_json" {
		t.Fatalf("update bad json = %d %s", rec.Code, rec.Body.String())
	}
	if rec := serveJSON(s, http.MethodPut, "/api/v1/scripts/scr_1", map[string]any{"name": "", "type": "yaml", "content": "v"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("update invalid script = %d %s", rec.Code, rec.Body.String())
	}
	fakeSt.saveScriptFn = func(model.Script) error { return errors.New("disk") }
	if rec := serveJSON(s, http.MethodPut, "/api/v1/scripts/scr_1", map[string]any{"name": "n", "type": "yaml", "content": "v"}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("update save error = %d %s", rec.Code, rec.Body.String())
	}
	calls := 0
	fakeSt.saveScriptFn = nil
	fakeSt.getScriptFn = func(string) (model.Script, error) {
		calls++
		if calls == 1 {
			return existing, nil
		}
		return model.Script{}, errors.New("read fail")
	}
	if rec := serveJSON(s, http.MethodPut, "/api/v1/scripts/scr_1", map[string]any{"name": "n", "type": "yaml", "content": "v"}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("update read-back error = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleValidateScript(t *testing.T) {
	s := testServer(t, Options{Validate: validValidator})
	body := decodeResponse(t, serveJSON(s, http.MethodPost, "/api/v1/scripts/validate", map[string]any{"type": "yaml", "content": "version: 1"}))
	if body["valid"] != true {
		t.Fatalf("valid script result = %+v", body)
	}
	summary, _ := body["summary"].(map[string]any)
	if summary["flows"] != float64(1) {
		t.Fatalf("validation summary = %+v", body["summary"])
	}

	body = decodeResponse(t, serveJSON(s, http.MethodPost, "/api/v1/scripts/validate", map[string]any{"type": "python", "content": "x"}))
	if body["valid"] != false || body["type"] != "" {
		t.Fatalf("unsupported type result = %+v", body)
	}
	errs, _ := body["errors"].([]any)
	if len(errs) != 1 || !strings.Contains(errs[0].(map[string]any)["message"].(string), "unsupported") {
		t.Fatalf("unsupported type errors = %+v", body["errors"])
	}

	s = testServer(t, Options{Validate: validValidator, MaxScriptBytes: 4})
	body = decodeResponse(t, serveJSON(s, http.MethodPost, "/api/v1/scripts/validate", map[string]any{"type": "yaml", "content": "12345"}))
	if body["valid"] != false {
		t.Fatalf("oversized script result = %+v", body)
	}
	if errs, _ := body["errors"].([]any); len(errs) != 1 || !strings.Contains(errs[0].(map[string]any)["message"].(string), "size limit") {
		t.Fatalf("oversized errors = %+v", body["errors"])
	}

	s = testServer(t, Options{})
	body = decodeResponse(t, serveJSON(s, http.MethodPost, "/api/v1/scripts/validate", map[string]any{"type": "yaml", "content": "v"}))
	if errs, _ := body["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["message"] != "validator unavailable" {
		t.Fatalf("nil validator = %+v", body)
	}
	if rec := serve(s, http.MethodPost, "/api/v1/scripts/validate", []byte("{")); rec.Code != http.StatusBadRequest {
		t.Fatalf("validate bad json = %d", rec.Code)
	}

	s = testServer(t, Options{Validate: invalidValidator})
	body = decodeResponse(t, serveJSON(s, http.MethodPost, "/api/v1/scripts/validate", map[string]any{"type": "yaml", "content": "v"}))
	if errs, _ := body["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["message"] != "bad flow" {
		t.Fatalf("invalid validator passthrough = %+v", body)
	}
}

func TestHandleCreateScriptReadBackFailure(t *testing.T) {
	fakeSt := &fakeStore{
		scripts:     map[string]model.Script{},
		getScriptFn: func(string) (model.Script, error) { return model.Script{}, errors.New("read fail") },
	}
	s := testServer(t, Options{Store: fakeSt, Validate: validValidator})
	if rec := serveJSON(s, http.MethodPost, "/api/v1/scripts", createPayload()); rec.Code != http.StatusInternalServerError || responseErrorCode(t, rec) != "store_error" {
		t.Fatalf("create read-back error = %d %s", rec.Code, rec.Body.String())
	}
}
