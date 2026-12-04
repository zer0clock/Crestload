package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"crestload/internal/control"
	"crestload/internal/model"
	"crestload/internal/store"
)

// fakeManager is a programmable RunManager.
type fakeManager struct {
	active        *model.Snapshot
	startSnap     model.Snapshot
	startErr      error
	stopErr       error
	abortErr      error
	deleteErr     error
	report        model.Report
	reportErr     error
	reports       map[string]model.Report
	reportCalls   int
	snapshot      model.Snapshot
	snapshotErr   error
	snapshotLimit int
	listItems     []model.RunSummary
	listTotal     int
	listErr       error
	listLimit     int
	listOffset    int
	listFilter    model.RunListFilter
	subCh         chan model.Event
	subErr        error
	unsubCount    int
	startCalls    int
	lastConfig    model.RunConfig
	artifacts     map[string][]byte
	artifactsErr  error
}

func (f *fakeManager) Active() *model.Snapshot { return f.active }
func (f *fakeManager) Start(_ context.Context, cfg model.RunConfig, _ model.Script, _ control.Runtime) (model.Snapshot, error) {
	f.startCalls++
	f.lastConfig = cfg
	return f.startSnap, f.startErr
}
func (f *fakeManager) Stop(string) error   { return f.stopErr }
func (f *fakeManager) Abort(string) error  { return f.abortErr }
func (f *fakeManager) Delete(string) error { return f.deleteErr }
func (f *fakeManager) Report(id string) (model.Report, error) {
	f.reportCalls++
	if f.reports != nil {
		report, ok := f.reports[id]
		if !ok {
			return model.Report{}, control.ErrRunNotFound
		}
		return report, f.reportErr
	}
	return f.report, f.reportErr
}
func (f *fakeManager) Snapshot(_ string, limit int) (model.Snapshot, error) {
	f.snapshotLimit = limit
	return f.snapshot, f.snapshotErr
}
func (f *fakeManager) List(limit, offset int, filter model.RunListFilter) ([]model.RunSummary, int, error) {
	f.listLimit, f.listOffset, f.listFilter = limit, offset, filter
	return f.listItems, f.listTotal, f.listErr
}
func (f *fakeManager) Artifacts(string) (map[string][]byte, error) {
	return f.artifacts, f.artifactsErr
}

func (f *fakeManager) Subscribe(string) (<-chan model.Event, func(), error) {
	if f.subErr != nil {
		return nil, nil, f.subErr
	}
	return f.subCh, func() { f.unsubCount++ }, nil
}

// fakeStore is a programmable ScriptStore.
type fakeStore struct {
	scripts       map[string]model.Script
	getScriptFn   func(string) (model.Script, error)
	listScriptsFn func() ([]model.ScriptMeta, error)
	saveScriptFn  func(model.Script) error
	deleteFn      func(string) error
	lastSaved     model.Script
}

func (f *fakeStore) GetScript(id string) (model.Script, error) {
	if f.getScriptFn != nil {
		return f.getScriptFn(id)
	}
	script, ok := f.scripts[id]
	if !ok {
		return model.Script{}, store.ErrNotFound
	}
	return script, nil
}
func (f *fakeStore) ListScripts() ([]model.ScriptMeta, error) {
	if f.listScriptsFn != nil {
		return f.listScriptsFn()
	}
	out := make([]model.ScriptMeta, 0, len(f.scripts))
	for _, script := range f.scripts {
		out = append(out, script.Meta())
	}
	return out, nil
}
func (f *fakeStore) SaveScript(script model.Script) error {
	if f.saveScriptFn != nil {
		return f.saveScriptFn(script)
	}
	if f.scripts == nil {
		f.scripts = map[string]model.Script{}
	}
	f.scripts[script.ID] = script
	f.lastSaved = script
	return nil
}
func (f *fakeStore) DeleteScript(id string) error {
	if f.deleteFn != nil {
		return f.deleteFn(id)
	}
	if _, ok := f.scripts[id]; !ok {
		return store.ErrNotFound
	}
	delete(f.scripts, id)
	return nil
}

// fakeHost is a programmable HostMonitor.
type fakeHost struct {
	current    model.SystemSnapshot
	ok         bool
	series     []model.SystemPoint
	info       model.HostInfo
	ch         chan model.SystemSnapshot
	unsubCount int
}

func (f *fakeHost) Current() (model.SystemSnapshot, bool) { return f.current, f.ok }
func (f *fakeHost) Series(int) []model.SystemPoint        { return f.series }
func (f *fakeHost) Subscribe() (<-chan model.SystemSnapshot, func()) {
	return f.ch, func() { f.unsubCount++ }
}
func (f *fakeHost) StaticInfo() model.HostInfo { return f.info }

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func testServer(t *testing.T, opts Options) *Server {
	t.Helper()
	if opts.Manager == nil {
		opts.Manager = &fakeManager{}
	}
	if opts.Store == nil {
		opts.Store = &fakeStore{scripts: map[string]model.Script{}}
	}
	if opts.Logger == nil {
		opts.Logger = testLogger()
	}
	s, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func serve(s *Server, method, target string, body []byte) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func serveJSON(s *Server, method, target string, payload any) *httptest.ResponseRecorder {
	data, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return serve(s, method, target, data)
}

func decodeResponse(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return out
}

func responseErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code
}

// subErrFS is an fs.FS whose Sub always fails, so New's asset-bootstrap error
// path is reachable without touching the embedded assets.
type subErrFS struct{}

func (subErrFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }
func (subErrFS) Sub(string) (fs.FS, error)    { return nil, errors.New("sub broken") }

var errSink = errors.New("sink closed")

// failWriter is a ResponseWriter+Flusher that fails once a predicate or a byte
// budget is reached, so SSE and zip streaming error paths are reachable.
type failWriter struct {
	header  http.Header
	status  int
	body    bytes.Buffer
	failAt  int
	failOn  func([]byte) bool
	flushed bool
}

func newFailWriter(failAt int) *failWriter { return &failWriter{failAt: failAt} }
func (w *failWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}
func (w *failWriter) WriteHeader(code int) { w.status = code }
func (w *failWriter) Write(p []byte) (int, error) {
	if w.failOn != nil && w.failOn(p) {
		return 0, errSink
	}
	if w.failAt >= 0 && w.body.Len() >= w.failAt {
		return 0, errSink
	}
	return w.body.Write(p)
}
func (w *failWriter) Flush() { w.flushed = true }

// noFlushWriter hides http.Flusher so streaming-unsupported paths are reachable.
type noFlushWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *noFlushWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}
func (w *noFlushWriter) WriteHeader(code int)        { w.status = code }
func (w *noFlushWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

func runHandler(t *testing.T, handler func(http.ResponseWriter, *http.Request), rec http.ResponseWriter, req *http.Request) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		handler(rec, req)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("stream handler did not return")
	}
}
