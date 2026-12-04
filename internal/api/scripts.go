package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"crestload/internal/model"
	"crestload/internal/store"
)

type scriptRequest struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

func (s *Server) validateContent(t model.ScriptType, content string) model.ValidationResult {
	if s.opts.Validate == nil {
		return model.ValidationResult{Valid: false, Type: t, Errors: []model.ValidationError{{Message: "validator unavailable"}}}
	}
	return s.opts.Validate(t, content)
}

func (s *Server) handleListScripts(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePaging(r)
	items, err := s.opts.Store.ListScripts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	total := len(items)
	if offset >= len(items) {
		items = []model.ScriptMeta{}
	} else {
		end := offset + limit
		if end > len(items) {
			end = len(items)
		}
		items = items[offset:end]
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleGetScript(w http.ResponseWriter, r *http.Request) {
	script, err := s.opts.Store.GetScript(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, script)
}

func (s *Server) handleCreateScript(w http.ResponseWriter, r *http.Request) {
	var req scriptRequest
	if !s.decodeJSON(w, r, &req, s.opts.MaxScriptBytes+1<<20) {
		return
	}
	script, ok := s.buildScript(w, req, nil)
	if !ok {
		return
	}
	script.ID = store.NewScriptID()
	script.CreatedAt = time.Now().UTC()
	if err := s.opts.Store.SaveScript(script); err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	saved, err := s.opts.Store.GetScript(script.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateScript(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.opts.Store.GetScript(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var req scriptRequest
	if !s.decodeJSON(w, r, &req, s.opts.MaxScriptBytes+1<<20) {
		return
	}
	script, ok := s.buildScript(w, req, &existing)
	if !ok {
		return
	}
	script.ID = existing.ID
	script.CreatedAt = existing.CreatedAt
	if err := s.opts.Store.SaveScript(script); err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	saved, err := s.opts.Store.GetScript(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) buildScript(w http.ResponseWriter, req scriptRequest, existing *model.Script) (model.Script, bool) {
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_script", "name is required")
		return model.Script{}, false
	}
	if len(req.Name) > 120 {
		writeError(w, http.StatusBadRequest, "invalid_script", "name is too long")
		return model.Script{}, false
	}
	if len(req.Content) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_script", "content is required")
		return model.Script{}, false
	}
	if int64(len(req.Content)) > s.opts.MaxScriptBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "script_too_large", "script exceeds size limit")
		return model.Script{}, false
	}
	t, err := detectScriptType(req.Type)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_script", err.Error())
		return model.Script{}, false
	}
	result := s.validateContent(t, req.Content)
	if !result.Valid {
		writeErrorDetails(w, http.StatusBadRequest, "invalid_script", "script validation failed", result)
		return model.Script{}, false
	}
	script := model.Script{Name: strings.TrimSpace(req.Name), Type: t, Content: req.Content}
	if existing != nil && existing.ID != "" {
		script.ID = existing.ID
	}
	return script, true
}

func (s *Server) handleValidateScript(w http.ResponseWriter, r *http.Request) {
	var req scriptRequest
	if !s.decodeJSON(w, r, &req, s.opts.MaxScriptBytes+1<<20) {
		return
	}
	t, err := detectScriptType(req.Type)
	if err != nil {
		writeJSON(w, http.StatusOK, model.ValidationResult{Valid: false, Type: "", Errors: []model.ValidationError{{Message: err.Error()}}})
		return
	}
	if int64(len(req.Content)) > s.opts.MaxScriptBytes {
		writeJSON(w, http.StatusOK, model.ValidationResult{Valid: false, Type: t, Errors: []model.ValidationError{{Message: "script exceeds size limit"}}})
		return
	}
	writeJSON(w, http.StatusOK, s.validateContent(t, req.Content))
}

func (s *Server) handleDeleteScript(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Store.DeleteScript(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	writeError(w, http.StatusInternalServerError, "store_error", err.Error())
}
