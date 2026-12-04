package engine

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/model"
	"crestload/internal/scenario"
)

type fakeRecorder struct {
	mu           sync.Mutex
	requests     map[string]int64
	reqOutcome   map[model.Outcome]int64
	transactions map[string]int64
	txOutcome    map[model.Outcome]int64
	errors       map[string]int64
	users        model.UsersSnapshot
}

func newFakeRecorder() *fakeRecorder {
	return &fakeRecorder{
		requests:     map[string]int64{},
		reqOutcome:   map[model.Outcome]int64{},
		transactions: map[string]int64{},
		txOutcome:    map[model.Outcome]int64{},
		errors:       map[string]int64{},
	}
}

func (f *fakeRecorder) RecordRequest(name string, outcome model.Outcome, _ time.Duration, _, _ int64, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests[name]++
	f.reqOutcome[outcome]++
}
func (f *fakeRecorder) RecordTransaction(name string, outcome model.Outcome, _ time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transactions[name]++
	f.txOutcome[outcome]++
}
func (f *fakeRecorder) RecordError(class, _, _, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errors[class]++
}
func (f *fakeRecorder) SetUsers(u model.UsersSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users = u
}
func (f *fakeRecorder) count() (int64, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var reqs, txs int64
	for _, v := range f.requests {
		reqs += v
	}
	for _, v := range f.transactions {
		txs += v
	}
	return reqs, txs
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestYAMLEngineFlow(t *testing.T) {
	var mu sync.Mutex
	logins, products, orders := 0, 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/login":
			logins++
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"token":"abc"}`)
		case "/products":
			if r.Header.Get("Authorization") != "Bearer abc" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			products++
			fmt.Fprint(w, `{"items":[{"id":"p1"}]}`)
		case "/orders":
			orders++
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := fmt.Sprintf(`
version: 1
name: engine-test
defaults:
  base_url: %s
  timeout_ms: 2000
flows:
  - name: buy
    weight: 1
    steps:
      - request:
          name: login
          method: POST
          path: /login
          body: '{"user":"u"}'
          expect: {status: 200}
          extract:
            token: {json: "token", required: true}
      - transaction:
          name: buy-tx
          steps:
            - request:
                name: products
                method: GET
                path: /products
                headers:
                  Authorization: "Bearer {{token}}"
                expect: {status: 200}
            - request:
                name: order
                method: POST
                path: /orders
                expect: {status: 201}
`, srv.URL)
	scn, err := scenario.Parse([]byte(src))
	if err != nil {
		t.Fatalf("scenario: %v", err)
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = 5
	cfg.SpawnRate = 50
	cfg.DurationSeconds = 1
	cfg.Seed = 42
	cfg.Normalize()
	rec := newFakeRecorder()
	factory := NewYAMLFactory(scn, cfg, nil, "run-test", srv.URL)
	eng, err := New(Config{
		RunID: "run-test", RunConfig: cfg, Factory: factory, Recorder: rec,
		Logger: testLogger(), BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	reqs, txs := rec.count()
	if reqs < 6 || txs < 2 {
		t.Fatalf("too few requests/transactions: req=%d tx=%d", reqs, txs)
	}
	if rec.reqOutcome[model.OutcomeSuccess] == 0 || rec.reqOutcome[model.OutcomeTargetError] != 0 {
		t.Fatalf("unexpected request outcomes: %+v", rec.reqOutcome)
	}
	if rec.txOutcome[model.OutcomeSuccess] == 0 || rec.transactions["flow:buy"] != 0 {
		t.Fatalf("unexpected transactions: %+v flow=%d", rec.transactions, rec.transactions["flow:buy"])
	}
	if rec.users.Target != 5 || rec.users.Spawned != 5 {
		t.Fatalf("unexpected users: %+v", rec.users)
	}
	mu.Lock()
	defer mu.Unlock()
	if logins == 0 || products == 0 || orders == 0 {
		t.Fatalf("handlers not all called: login=%d products=%d orders=%d", logins, products, orders)
	}
}

func TestYAMLTargetErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	src := fmt.Sprintf(`
version: 1
defaults:
  base_url: %s
  timeout_ms: 1000
flows:
  - name: fail-flow
    steps:
      - request:
          name: fail
          method: GET
          path: /fail
          expect: {status: 200}
`, srv.URL)
	scn, err := scenario.Parse([]byte(src))
	if err != nil {
		t.Fatalf("scenario: %v", err)
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 100
	cfg.DurationSeconds = 1
	cfg.Seed = 7
	cfg.Normalize()
	rec := newFakeRecorder()
	eng, err := New(Config{
		RunID: "run-fail", RunConfig: cfg, Factory: NewYAMLFactory(scn, cfg, nil, "run-fail", srv.URL),
		Recorder: rec, Logger: testLogger(), BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	_ = eng.Run(context.Background())
	if rec.reqOutcome[model.OutcomeTargetError] == 0 {
		t.Fatalf("expected target errors, got %+v", rec.reqOutcome)
	}
	if rec.txOutcome[model.OutcomeTargetError] == 0 || rec.transactions["flow:fail-flow"] == 0 {
		t.Fatalf("expected failed auto transaction, got %+v", rec.transactions)
	}
	if rec.errors["status"] == 0 {
		t.Fatalf("expected status error stat: %+v", rec.errors)
	}
}

func TestCookiesPersistAcrossRequests(t *testing.T) {
	var loginCalls, meCalls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			loginCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/"})
			fmt.Fprint(w, `{"ok":true}`)
		case "/me":
			meCalls.Add(1)
			cookie, err := r.Cookie("sid")
			if err != nil || cookie.Value != "abc" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"user":"demo"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	src := fmt.Sprintf(`
version: 1
defaults:
  base_url: %s
flows:
  - name: session
    steps:
      - request:
          name: login
          method: GET
          path: /login
          expect: {status: 200}
      - request:
          name: me
          method: GET
          path: /me
          expect: {status: 200}
`, srv.URL)
	scn, err := scenario.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultRunConfig()
	cfg.Users = 2
	cfg.SpawnRate = 50
	cfg.DurationSeconds = 1
	cfg.Seed = 3
	cfg.Normalize()
	rec := newFakeRecorder()
	eng, err := New(Config{
		RunID: "run-cookie", RunConfig: cfg, Factory: NewYAMLFactory(scn, cfg, nil, "run-cookie", srv.URL),
		Recorder: rec, Logger: testLogger(), BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.reqOutcome[model.OutcomeTargetError] != 0 {
		t.Fatalf("cookie flow had target errors: %+v (me calls=%d)", rec.reqOutcome, meCalls.Load())
	}
	if loginCalls.Load() == 0 || meCalls.Load() == 0 {
		t.Fatalf("handlers not called: login=%d me=%d", loginCalls.Load(), meCalls.Load())
	}
}
