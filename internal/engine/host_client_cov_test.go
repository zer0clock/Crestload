package engine

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/model"
)

type hostReqRecord struct {
	name     string
	outcome  model.Outcome
	bytesIn  int64
	bytesOut int64
	class    string
}

type hostTxRecord struct {
	name    string
	outcome model.Outcome
}

type hostErrRecord struct {
	class   string
	side    string
	message string
	sample  string
}

type deepRecorder struct {
	mu    sync.Mutex
	reqs  []hostReqRecord
	txs   []hostTxRecord
	errs  []hostErrRecord
	users model.UsersSnapshot
}

func newDeepRecorder() *deepRecorder { return &deepRecorder{} }

func (r *deepRecorder) RecordRequest(name string, outcome model.Outcome, _ time.Duration, bytesIn, bytesOut int64, class string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, hostReqRecord{name: name, outcome: outcome, bytesIn: bytesIn, bytesOut: bytesOut, class: class})
}

func (r *deepRecorder) RecordTransaction(name string, outcome model.Outcome, _ time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.txs = append(r.txs, hostTxRecord{name: name, outcome: outcome})
}

func (r *deepRecorder) RecordError(class, side, message, sample string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errs = append(r.errs, hostErrRecord{class: class, side: side, message: message, sample: sample})
}

func (r *deepRecorder) SetUsers(u model.UsersSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users = u
}

func (r *deepRecorder) snapshot() ([]hostReqRecord, []hostTxRecord, []hostErrRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	reqs := append([]hostReqRecord(nil), r.reqs...)
	txs := append([]hostTxRecord(nil), r.txs...)
	errs := append([]hostErrRecord(nil), r.errs...)
	return reqs, txs, errs
}

func newCovEngine(t *testing.T, cfg model.RunConfig, rec Recorder) *Engine {
	t.Helper()
	eng, err := New(Config{RunID: "cov", RunConfig: cfg, Factory: idleFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return eng
}

func TestHTTPClientRedirectPolicy(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	probe := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)

	noFollow := model.DefaultRunConfig()
	noFollow.HTTP.FollowRedirects = false
	noFollow.Normalize()
	stubborn, err := newHTTPClient(noFollow)
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := stubborn.CheckRedirect(probe, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("disabled redirect policy error = %v, want ErrUseLastResponse", err)
	}
	resp, err := stubborn.Get(srv.URL + "/start")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302 without follow", resp.StatusCode)
	}
	resp.Body.Close()
	if hits.Load() != 0 {
		t.Fatalf("redirect was followed %d times", hits.Load())
	}

	follow := model.DefaultRunConfig()
	follow.HTTP.FollowRedirects = true
	follow.Normalize()
	follower, err := newHTTPClient(follow)
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := follower.CheckRedirect(probe, nil); err != nil {
		t.Fatalf("first redirect rejected: %v", err)
	}
	if err := follower.CheckRedirect(probe, make([]*http.Request, 10)); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("redirect loop error = %v, want 10-redirect guard", err)
	}
	resp, err = follower.Get(srv.URL + "/start")
	if err != nil {
		t.Fatalf("Get with follow: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || hits.Load() != 1 {
		t.Fatalf("status = %d hits = %d, want 200/1", resp.StatusCode, hits.Load())
	}
}

func TestNewVUHostCopiesVariables(t *testing.T) {
	cfg := loadCfg(t)
	cfg.Variables = map[string]string{"region": "eu", "token": "abc"}
	eng := newCovEngine(t, cfg, newDeepRecorder())
	h := newVUHost(eng, 5)
	if got := h.Vars(); got["region"] != "eu" || got["token"] != "abc" {
		t.Fatalf("vars = %+v", got)
	}
	h.Vars()["region"] = "us"
	if cfg.Variables["region"] != "eu" {
		t.Fatalf("VU vars alias run config: %+v", cfg.Variables)
	}
	if h.VUID() != 5 || h.Iteration() != 0 || h.BaseURL() != cfg.BaseURL {
		t.Fatalf("host identity: %d %d %q", h.VUID(), h.Iteration(), h.BaseURL())
	}
}
