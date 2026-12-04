package api

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"crestload/internal/model"
)

func TestNewValidationAndDefaults(t *testing.T) {
	if _, err := New(Options{}); err == nil || !strings.Contains(err.Error(), "manager and store") {
		t.Fatalf("New(empty) error = %v", err)
	}
	if _, err := New(Options{Manager: &fakeManager{}}); err == nil {
		t.Fatal("New without store must fail")
	}
	if _, err := New(Options{Manager: &fakeManager{}, Store: &fakeStore{}, WebFS: subErrFS{}}); err == nil || !strings.Contains(err.Error(), "web assets") {
		t.Fatalf("New(broken asset fs) error = %v", err)
	}
	noIndex := fstest.MapFS{"static/other.txt": &fstest.MapFile{Data: []byte("x")}}
	if _, err := New(Options{Manager: &fakeManager{}, Store: &fakeStore{}, WebFS: noIndex}); err == nil || !strings.Contains(err.Error(), "index.html") {
		t.Fatalf("New(missing index) error = %v", err)
	}
	s, err := New(Options{Manager: &fakeManager{}, Store: &fakeStore{}})
	if err != nil {
		t.Fatal(err)
	}
	if s.opts.MaxScriptBytes != 2<<20 {
		t.Fatalf("default max script bytes = %d", s.opts.MaxScriptBytes)
	}
	if s.opts.Logger == nil {
		t.Fatal("default logger not applied")
	}
}

func TestStaticHandler(t *testing.T) {
	s := testServer(t, Options{})
	index := serve(s, http.MethodGet, "/", nil)
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "<html") {
		t.Fatalf("GET / = %d %q", index.Code, index.Body.String())
	}
	if index.Header().Get("Content-Security-Policy") == "" || index.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers missing: %v", index.Header())
	}
	if index.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("static cache control = %q", index.Header().Get("Cache-Control"))
	}
	indexHTML := serve(s, http.MethodGet, "/index.html", nil)
	if indexHTML.Code != http.StatusMovedPermanently || indexHTML.Header().Get("Location") != "./" {
		t.Fatalf("GET /index.html = %d location=%q", indexHTML.Code, indexHTML.Header().Get("Location"))
	}
	js := serve(s, http.MethodGet, "/js/app.js", nil)
	if js.Code != http.StatusOK || !strings.Contains(js.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("GET /js/app.js = %d content-type=%q", js.Code, js.Header().Get("Content-Type"))
	}
	spa := serve(s, http.MethodGet, "/runs/run_1", nil)
	if spa.Code != http.StatusOK || spa.Body.String() != index.Body.String() {
		t.Fatalf("SPA fallback = %d", spa.Code)
	}
	head := serve(s, http.MethodHead, "/js/app.js", nil)
	if head.Code != http.StatusOK {
		t.Fatalf("HEAD /js/app.js = %d", head.Code)
	}
	notAllowed := serve(s, http.MethodPost, "/", []byte("x"))
	if notAllowed.Code != http.StatusMethodNotAllowed || responseErrorCode(t, notAllowed) != "method_not_allowed" {
		t.Fatalf("POST / = %d %s", notAllowed.Code, notAllowed.Body.String())
	}
	unknownAPI := serve(s, http.MethodGet, "/api/v1/nope", nil)
	if unknownAPI.Code != http.StatusNotFound || responseErrorCode(t, unknownAPI) != "not_found" {
		t.Fatalf("unknown API = %d %s", unknownAPI.Code, unknownAPI.Body.String())
	}
	if unknownAPI.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("api cache control = %q", unknownAPI.Header().Get("Cache-Control"))
	}
}

func TestServeHTTPPanicRecovery(t *testing.T) {
	s := testServer(t, Options{System: func() SystemInfo { panic("system boom") }})
	rec := serve(s, http.MethodGet, "/api/v1/system", nil)
	if rec.Code != http.StatusInternalServerError || responseErrorCode(t, rec) != "internal" {
		t.Fatalf("panic recovery = %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandleSystemDefaultsAndOverrides(t *testing.T) {
	s := testServer(t, Options{})
	body := decodeResponse(t, serve(s, http.MethodGet, "/api/v1/system", nil))
	if body["hostname"] == "" || body["os"] == "" || body["go_version"] == "" {
		t.Fatalf("system info = %+v", body)
	}
	defaults, _ := body["defaults"].(map[string]any)
	if defaults["users"] != float64(100) {
		t.Fatalf("system defaults = %+v", body["defaults"])
	}
	if body["max_script_bytes"] != float64(2<<20) {
		t.Fatalf("max_script_bytes = %v", body["max_script_bytes"])
	}
	if body["active"] != nil {
		t.Fatalf("active without run = %v", body["active"])
	}

	active := model.Snapshot{RunID: "run_live", Status: model.RunStatusRunning}
	mgr := &fakeManager{active: &active}
	s = testServer(t, Options{Manager: mgr, System: func() SystemInfo {
		return SystemInfo{Hostname: "custom-host", CPUs: 4, CPUModel: "Test CPU"}
	}})
	body = decodeResponse(t, serve(s, http.MethodGet, "/api/v1/system", nil))
	if body["hostname"] != "custom-host" || body["cpu_model"] != "Test CPU" {
		t.Fatalf("system override = %+v", body)
	}
	if snap, _ := body["active"].(map[string]any); snap["run_id"] != "run_live" {
		t.Fatalf("system active = %+v", body["active"])
	}
}

func TestParsePaging(t *testing.T) {
	cases := []struct {
		target string
		limit  int
		offset int
	}{
		{"/x", 50, 0},
		{"/x?limit=abc&offset=xyz", 50, 0},
		{"/x?limit=0&offset=-3", 1, 0},
		{"/x?limit=999&offset=2", 200, 2},
		{"/x?limit=5&offset=1", 5, 1},
	}
	for _, tc := range cases {
		limit, offset := parsePaging(httptest.NewRequest(http.MethodGet, tc.target, nil))
		if limit != tc.limit || offset != tc.offset {
			t.Fatalf("parsePaging(%q) = %d,%d want %d,%d", tc.target, limit, offset, tc.limit, tc.offset)
		}
	}
}

func TestDetectScriptType(t *testing.T) {
	cases := map[string]model.ScriptType{
		"yaml": model.ScriptTypeYAML, "YML": model.ScriptTypeYAML, "json": model.ScriptTypeYAML,
		" star ": model.ScriptTypeStarlark, "Starlark": model.ScriptTypeStarlark, "STAR": model.ScriptTypeStarlark,
	}
	for input, want := range cases {
		got, err := detectScriptType(input)
		if err != nil || got != want {
			t.Fatalf("detectScriptType(%q) = %q, %v", input, got, err)
		}
	}
	if _, err := detectScriptType("python"); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("detectScriptType(python) error = %v", err)
	}
}

func TestWriteJSONEncodeFailure(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusTeapot, math.NaN())
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body after encode error = %q", rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("content type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestDecodeJSONLimitsAndErrors(t *testing.T) {
	s := testServer(t, Options{})
	var dst struct {
		Name string `json:"name"`
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":"ok"}`))
	if !s.decodeJSON(rec, req, &dst, 0) || dst.Name != "ok" {
		t.Fatalf("decodeJSON(limit 0) = %+v", dst)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":`))
	if s.decodeJSON(rec, req, &dst, 1024) {
		t.Fatal("invalid JSON accepted")
	}
	if rec.Code != http.StatusBadRequest || responseErrorCode(t, rec) != "invalid_json" {
		t.Fatalf("invalid JSON = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"unknown":1}`))
	if s.decodeJSON(rec, req, &dst, 1024) {
		t.Fatal("unknown field accepted")
	}
}

func TestSystemEnvironmentFallback(t *testing.T) {
	host := &fakeHost{info: model.HostInfo{
		Hostname: "fake-host", OS: "windows", Arch: "amd64", CPUCores: 8,
		CPUModel: "Test CPU", MemoryTotalMB: 16384, KernelVersion: "10.0", UptimeSeconds: 42,
	}}
	s := testServer(t, Options{Host: host})
	env := s.systemEnvironment()
	if env.Hostname != "fake-host" || env.OS != "windows" || env.Arch != "amd64" || env.CPUs != 8 {
		t.Fatalf("fallback environment = %+v", env)
	}
	if env.CPUModel != "Test CPU" || env.MemoryTotalMB != 16384 || env.KernelVersion != "10.0" || env.UptimeSeconds != 42 {
		t.Fatalf("fallback environment metrics = %+v", env)
	}
	if env.StartedAt.IsZero() || time.Since(env.StartedAt) > time.Minute {
		t.Fatalf("fallback StartedAt = %v", env.StartedAt)
	}
}
