// Package api exposes the REST/SSE API and the embedded web UI.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"crestload/internal/control"
	"crestload/internal/model"
	"crestload/internal/version"
	"crestload/web"
)

// ScriptValidator validates raw script source without saving it.
type ScriptValidator func(scriptType model.ScriptType, content string) model.ValidationResult

// Compiler turns a stored script + run config into an executable runtime.
type Compiler func(script model.Script, cfg model.RunConfig) (control.Runtime, error)

// HostMonitor is the live host metrics provider used by the /host endpoints.
type HostMonitor interface {
	Current() (model.SystemSnapshot, bool)
	Series(limit int) []model.SystemPoint
	Subscribe() (<-chan model.SystemSnapshot, func())
	StaticInfo() model.HostInfo
}

// AboutInfo is returned by GET /api/v1/about.
type AboutInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	GoVersion string `json:"go_version"`
	UIVersion string `json:"ui_version"`
}

// SystemInfo is returned by GET /api/v1/system.
type SystemInfo struct {
	Hostname       string                   `json:"hostname"`
	OS             string                   `json:"os"`
	Arch           string                   `json:"arch"`
	CPUs           int                      `json:"cpus"`
	MemoryMB       uint64                   `json:"memory_mb,omitempty"`
	GoVersion      string                   `json:"go_version"`
	Limits         map[string]string        `json:"limits,omitempty"`
	Defaults       model.RunConfig          `json:"defaults"`
	MaxScriptBytes int64                    `json:"max_script_bytes"`
	Preflight      []model.PreflightWarning `json:"preflight,omitempty"`
	CPUModel       string                   `json:"cpu_model,omitempty"`
	UptimeSeconds  uint64                   `json:"uptime_seconds,omitempty"`
	Active         *model.Snapshot          `json:"active"`
}

// Options wires the server.
type Options struct {
	Manager        RunManager
	Store          ScriptStore
	Validate       ScriptValidator
	Compile        Compiler
	System         func() SystemInfo
	Environment    func() model.Environment
	Host           HostMonitor
	Logger         *slog.Logger
	MaxScriptBytes int64
	// WebFS overrides the embedded web assets; nil means web.Static. It exists
	// so tests can exercise embedded-asset failure handling.
	WebFS fs.FS
}

// Server implements http.Handler.
type Server struct {
	opts   Options
	mux    *http.ServeMux
	files  http.Handler
	static fs.FS
	index  []byte
	log    *slog.Logger
}

// New creates the API server.
func New(opts Options) (*Server, error) {
	if opts.Manager == nil || opts.Store == nil {
		return nil, errors.New("api: manager and store are required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.MaxScriptBytes <= 0 {
		opts.MaxScriptBytes = 2 << 20
	}
	root := fs.FS(web.Static)
	if opts.WebFS != nil {
		root = opts.WebFS
	}
	sub, err := fs.Sub(root, "static")
	if err != nil {
		return nil, fmt.Errorf("api: embedded web assets: %w", err)
	}
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return nil, fmt.Errorf("api: embedded index.html: %w", err)
	}
	s := &Server{
		opts:   opts,
		mux:    http.NewServeMux(),
		files:  http.FileServer(http.FS(sub)),
		static: sub,
		index:  index,
		log:    opts.Logger,
	}
	s.routes()
	return s, nil
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /api/v1/about", s.handleAbout)
	s.mux.HandleFunc("GET /api/v1/system", s.handleSystem)
	s.mux.HandleFunc("GET /api/v1/host", s.handleHost)
	s.mux.HandleFunc("GET /api/v1/host/stream", s.handleHostStream)

	s.mux.HandleFunc("GET /api/v1/scripts", s.handleListScripts)
	s.mux.HandleFunc("POST /api/v1/scripts", s.handleCreateScript)
	s.mux.HandleFunc("POST /api/v1/scripts/validate", s.handleValidateScript)
	s.mux.HandleFunc("GET /api/v1/scripts/{id}", s.handleGetScript)
	s.mux.HandleFunc("PUT /api/v1/scripts/{id}", s.handleUpdateScript)
	s.mux.HandleFunc("DELETE /api/v1/scripts/{id}", s.handleDeleteScript)

	s.mux.HandleFunc("GET /api/v1/runs", s.handleListRuns)
	s.mux.HandleFunc("POST /api/v1/runs", s.handleStartRun)
	s.mux.HandleFunc("GET /api/v1/runs/export.zip", s.handleExportRuns)
	s.mux.HandleFunc("GET /api/v1/runs/active", s.handleActiveRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}", s.handleGetRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/stream", s.handleStream)
	s.mux.HandleFunc("POST /api/v1/runs/{id}/stop", s.handleStopRun)
	s.mux.HandleFunc("POST /api/v1/runs/{id}/abort", s.handleAbortRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/report", s.handleGetReport)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/report.html", s.handleReportHTML)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/export.zip", s.handleExport)
	s.mux.HandleFunc("DELETE /api/v1/runs/{id}", s.handleDeleteRun)
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "unknown API endpoint")
	})
}

// ServeHTTP implements the embedded UI + API mux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w)
	defer func() {
		if rec := recover(); rec != nil {
			s.log.Error("api panic", "path", r.URL.Path, "panic", rec)
			writeError(w, http.StatusInternalServerError, "internal", "internal server error")
		}
	}()
	if r.URL.Path == "/metrics" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		s.handleMetrics(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Cache-Control", "no-store")
		s.mux.ServeHTTP(w, r)
		return
	}
	s.serveStatic(w, r)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	p := path.Clean(r.URL.Path)
	if p == "/" || p == "" {
		s.serveIndex(w)
		return
	}
	file := strings.TrimPrefix(p, "/")
	if f, err := s.filesOpen(file); err == nil {
		f.Close()
		s.files.ServeHTTP(w, r)
		return
	}
	// Hash routes fall back to the single page app.
	s.serveIndex(w)
}

func (s *Server) filesOpen(name string) (fs.File, error) {
	return s.static.Open(name)
}

func (s *Server) serveIndex(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(s.index)
}

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details any    `json:"details,omitempty"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeErrorDetails(w, status, code, message, nil)
}

func writeErrorDetails(w http.ResponseWriter, status int, code, message string, details any) {
	var body errorBody
	body.Error.Code = code
	body.Error.Message = message
	body.Error.Details = details
	writeJSON(w, status, body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	if err := enc.Encode(v); err != nil {
		// Headers are already written; nothing useful can be sent.
		return
	}
}

func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	if limit <= 0 {
		limit = 4 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	return true
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAbout(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, AboutInfo{
		Version: version.Version, Commit: version.Commit, BuildDate: version.BuildDate,
		GoVersion: version.GoVersion(), UIVersion: "1",
	})
}

func (s *Server) handleSystem(w http.ResponseWriter, _ *http.Request) {
	var info SystemInfo
	if s.opts.System != nil {
		info = s.opts.System()
	} else {
		host, _ := os.Hostname()
		info = SystemInfo{
			Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(),
			GoVersion: runtime.Version(), Defaults: model.DefaultRunConfig(),
			Limits: map[string]string{},
		}
	}
	info.Defaults = model.DefaultRunConfig()
	info.MaxScriptBytes = s.opts.MaxScriptBytes
	info.Active = s.opts.Manager.Active()
	writeJSON(w, http.StatusOK, info)
}

func parsePaging(r *http.Request) (limit, offset int) {
	limit = 50
	offset = 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			offset = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func detectScriptType(s string) (model.ScriptType, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yaml", "yml", "json":
		return model.ScriptTypeYAML, nil
	case "star", "starlark":
		return model.ScriptTypeStarlark, nil
	default:
		return "", fmt.Errorf("unsupported script type %q", s)
	}
}

var _ = time.Now
