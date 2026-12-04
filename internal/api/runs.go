package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"crestload/internal/control"
	"crestload/internal/model"
	"crestload/internal/store"
)

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePaging(r)
	items, total, err := s.opts.Manager.List(limit, offset, parseRunFilter(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if items == nil {
		items = []model.RunSummary{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func parseRunFilter(r *http.Request) model.RunListFilter {
	query := r.URL.Query()
	return model.RunListFilter{
		Status: strings.TrimSpace(query.Get("status")),
		Query:  strings.TrimSpace(query.Get("q")),
	}
}

func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var cfg model.RunConfig
	if !s.decodeJSON(w, r, &cfg, 4<<20) {
		return
	}
	if cfg.ScriptID == "" {
		writeError(w, http.StatusBadRequest, "invalid_run", "script_id is required")
		return
	}
	script, err := s.opts.Store.GetScript(cfg.ScriptID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	cfg.Normalize()
	if s.opts.Compile == nil {
		writeError(w, http.StatusInternalServerError, "compiler_unavailable", "script compiler unavailable")
		return
	}
	rt, err := s.opts.Compile(script, cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_script", err.Error())
		return
	}
	snap, err := s.opts.Manager.Start(r.Context(), cfg, script, rt)
	if err != nil {
		writeRunError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, snap)
}

func (s *Server) handleActiveRun(w http.ResponseWriter, _ *http.Request) {
	snap := s.opts.Manager.Active()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	limit := 600
	if v := r.URL.Query().Get("series"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			limit = n
		}
	}
	snap, err := s.opts.Manager.Snapshot(r.PathValue("id"), limit)
	if err != nil {
		writeRunError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleStopRun(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Manager.Stop(r.PathValue("id")); err != nil {
		writeRunError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAbortRun(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Manager.Abort(r.PathValue("id")); err != nil {
		writeRunError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteRun(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Manager.Delete(r.PathValue("id")); err != nil {
		writeRunError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetReport(w http.ResponseWriter, r *http.Request) {
	report, err := s.opts.Manager.Report(r.PathValue("id"))
	if err != nil {
		writeRunError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func writeRunError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, control.ErrRunActive):
		writeError(w, http.StatusConflict, "run_active", "a run is already active")
	case errors.Is(err, control.ErrRunNotFound):
		writeError(w, http.StatusNotFound, "run_not_found", "run not found")
	case errors.Is(err, control.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_run", err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "resource not found")
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}
