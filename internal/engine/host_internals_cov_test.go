package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestCookiesApplyAndSave(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Cookie"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	rec := newDeepRecorder()
	eng := newCovEngine(t, cfg, rec)
	h := newVUHost(eng, 1)
	hostName := "127.0.0.1"
	h.cookies[hostName] = map[string]string{"b": "2", "a": "1"}
	if resp := h.Do(context.Background(), &exec.HTTPRequest{URL: srv.URL + "/one"}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("first request outcome = %s", resp.Outcome)
	}
	if resp := h.Do(context.Background(), &exec.HTTPRequest{URL: srv.URL + "/two", Headers: map[string]string{"Cookie": "explicit=1"}}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("second request outcome = %s", resp.Outcome)
	}
	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "a=1; b=2" || got[1] != "explicit=1" {
		t.Fatalf("cookie headers = %v", got)
	}
	h.applyCookies(&http.Request{})

	resp := &http.Response{
		Header:  http.Header{"Set-Cookie": {"sid=abc; Path=/", "=bad; Path=/"}},
		Request: &http.Request{URL: &url.URL{Scheme: "http", Host: "example.test"}},
	}
	h.saveCookies(resp)
	if got := h.cookies["example.test"]["sid"]; got != "abc" {
		t.Fatalf("saved cookie = %q", got)
	}
	if _, ok := h.cookies["example.test"][""]; ok {
		t.Fatal("cookie with empty name was stored")
	}
	h.saveCookies(nil)
	h.saveCookies(&http.Response{})
}

func TestTransactionAndErrorRecording(t *testing.T) {
	cfg := loadCfg(t)
	rec := newDeepRecorder()
	eng := newCovEngine(t, cfg, rec)
	h := newVUHost(eng, 2)
	ctx := context.Background()
	if err := h.BeginTransaction(ctx, "buy"); err != nil {
		t.Fatal(err)
	}
	if err := h.BeginTransaction(ctx, "nested"); err == nil {
		t.Fatal("nested transaction accepted")
	}
	h.RecordAutoTransaction(ctx, "flow:ignored", time.Now(), model.OutcomeSuccess)
	if _, txs, _ := rec.snapshot(); len(txs) != 0 {
		t.Fatalf("auto transaction recorded while explicit open: %+v", txs)
	}
	h.EndTransaction(ctx, model.OutcomeSuccess)
	h.EndTransaction(ctx, model.OutcomeSuccess)
	if _, txs, _ := rec.snapshot(); len(txs) != 1 || txs[0].name != "buy" {
		t.Fatalf("transactions = %+v", txs)
	}
	h.RecordAutoTransaction(ctx, "flow:auto", time.Now(), model.OutcomeTargetError)
	if _, txs, _ := rec.snapshot(); len(txs) != 2 || txs[1].name != "flow:auto" {
		t.Fatalf("auto transaction not recorded: %+v", txs)
	}
	if h.TransactionsStarted() != 1 {
		t.Fatalf("TransactionsStarted = %d", h.TransactionsStarted())
	}
	h.RecordScriptError(ctx, "", errors.New("boom"))
	h.RecordScriptError(ctx, "custom", errors.New("custom boom"))
	h.Logf(ctx, "hello %s", "world")
	_, _, errs := rec.snapshot()
	if len(errs) != 2 || errs[0].class != "script" || errs[0].side != "scenario" || errs[1].class != "custom" {
		t.Fatalf("errors = %+v", errs)
	}
	if got := eng.scriptLogs.Load(); got != 3 {
		t.Fatalf("script log count = %d, want 3", got)
	}
}

func TestRecordErrorSidesAndTruncation(t *testing.T) {
	cfg := loadCfg(t)
	rec := newDeepRecorder()
	eng := newCovEngine(t, cfg, rec)
	h := newVUHost(eng, 1)
	h.recordError("local_socket", model.OutcomeGeneratorError, strings.Repeat("m", 2000), "sample")
	h.recordError("status", model.OutcomeTargetError, "short", "")
	_, _, errs := rec.snapshot()
	if len(errs) != 2 {
		t.Fatalf("errors = %+v", errs)
	}
	if errs[0].side != "generator" || errs[0].class != "local_socket" {
		t.Fatalf("generator error = %+v", errs[0])
	}
	if len(errs[0].message) != 1027 || !strings.HasSuffix(errs[0].message, "...") {
		t.Fatalf("message not truncated: len=%d", len(errs[0].message))
	}
	if errs[1].side != "target" {
		t.Fatalf("target error = %+v", errs[1])
	}
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

type dataErrReader struct {
	data []byte
	err  error
}

func (r *dataErrReader) Read(p []byte) (int, error) {
	if len(r.data) > 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	return 0, r.err
}

func TestReadResponseBodyErrorPaths(t *testing.T) {
	if _, _, _, err := readResponseBody(errReader{err: errors.New("read boom")}, true, 10); err == nil || err.Error() != "read boom" {
		t.Fatalf("read error = %v", err)
	}
	body, n, truncated, err := readResponseBody(&dataErrReader{data: []byte("abcdefg"), err: errors.New("tail boom")}, true, 3)
	if err == nil || err.Error() != "tail boom" {
		t.Fatalf("copy error = %v", err)
	}
	if string(body) != "abc" || n != 7 || !truncated {
		t.Fatalf("body=%q n=%d truncated=%v", body, n, truncated)
	}
}

func TestDeriveNameBranches(t *testing.T) {
	cases := []struct{ method, raw, want string }{
		{"GET", "", "GET /"},
		{"GET", "?q=1", "GET /"},
		{"GET", "relative/path", "GET relative/path"},
		{"GET", "http://host", "GET /"},
		{"POST", "http://host/a/b?x=1#frag", "POST /a/b"},
	}
	for _, tc := range cases {
		if got := deriveName(tc.method, tc.raw); got != tc.want {
			t.Fatalf("deriveName(%q,%q) = %q, want %q", tc.method, tc.raw, got, tc.want)
		}
	}
}
