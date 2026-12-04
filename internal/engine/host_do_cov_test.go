package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

var errCheckFailed = errors.New("plain check failure")

func TestHostDoSuccessDerivedName(t *testing.T) {
	var userAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("{\"ok\":true}"))
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, cfg, rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/items?x=1", Body: []byte("payload"),
	})
	if resp.Outcome != model.OutcomeSuccess || resp.Status != http.StatusOK || resp.ErrorClass != "" {
		t.Fatalf("response = %+v", resp)
	}
	if resp.BytesIn != int64(len("{\"ok\":true}")) || resp.BytesOut != int64(len("payload")) {
		t.Fatalf("bytes in/out = %d/%d", resp.BytesIn, resp.BytesOut)
	}
	if resp.Body != nil {
		t.Fatalf("uncaptured body = %q, want nil", resp.Body)
	}
	if !strings.HasPrefix(userAgent, "crestload/") {
		t.Fatalf("user agent = %q", userAgent)
	}
	reqs, _, errs := rec.snapshot()
	if len(reqs) != 1 || reqs[0].name != "GET /items" || len(errs) != 0 {
		t.Fatalf("recorded reqs=%+v errs=%+v", reqs, errs)
	}
}

func TestHostDoInvalidURL(t *testing.T) {
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: "http://[::1"})
	if resp.Outcome != model.OutcomeTargetError || resp.Err == nil || resp.ErrorClass != "scenario" {
		t.Fatalf("response = %+v", resp)
	}
	reqs, _, errs := rec.snapshot()
	if len(reqs) != 0 {
		t.Fatalf("request recorded for malformed URL: %+v", reqs)
	}
	if len(errs) != 1 || errs[0].class != "scenario" {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestHostDoCanceledContextIsSuccess(t *testing.T) {
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp := h.Do(ctx, &exec.HTTPRequest{Method: http.MethodGet, URL: "http://example.test/slow"})
	if resp.Outcome != model.OutcomeSuccess || resp.Err != nil {
		t.Fatalf("canceled request response = %+v", resp)
	}
	reqs, _, errs := rec.snapshot()
	if len(reqs) != 0 || len(errs) != 0 {
		t.Fatalf("canceled request recorded: reqs=%+v errs=%+v", reqs, errs)
	}
}

func TestHostDoNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: url + "/down"})
	if resp.Outcome != model.OutcomeTargetError || resp.Err == nil || resp.ErrorClass == "" {
		t.Fatalf("network error response = %+v", resp)
	}
	if resp.ErrorClass != "conn_refused" && resp.ErrorClass != "network" {
		t.Fatalf("error class = %q", resp.ErrorClass)
	}
	reqs, _, errs := rec.snapshot()
	if len(reqs) != 1 || reqs[0].outcome != model.OutcomeTargetError {
		t.Fatalf("request record = %+v", reqs)
	}
	if len(errs) != 1 || errs[0].class != resp.ErrorClass || errs[0].side != "target" {
		t.Fatalf("error record = %+v", errs)
	}
}

func TestHostDoResponseReadError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("short"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	defer srv.Close()
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/broken", CaptureBody: true,
	})
	if resp.Outcome != model.OutcomeTargetError || resp.Err == nil {
		t.Fatalf("truncated response = %+v", resp)
	}
	if resp.ErrorClass != "reset" {
		t.Fatalf("error class = %q, want reset", resp.ErrorClass)
	}
	_, _, errs := rec.snapshot()
	if len(errs) != 1 || errs[0].class != "reset" {
		t.Fatalf("error records = %+v", errs)
	}
}

func TestHostDoCanceledDuringBodyRead(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	resp := h.Do(ctx, &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/slow-body", CaptureBody: true,
	})
	if resp.Outcome != model.OutcomeSuccess || resp.Err != nil {
		t.Fatalf("cancelled body read response = %+v", resp)
	}
	if len(rec.errs) != 0 {
		t.Fatalf("cancellation recorded as error: %+v", rec.errs)
	}
}

func TestHostDoCheckFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("{\"tok\":\"abc\"}"))
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, cfg, rec), 1)
	ctx := context.Background()

	plain := h.Do(ctx, &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/plain", CaptureBody: true,
		Check: func(*exec.HTTPResponse) error { return errCheckFailed },
	})
	if plain.Outcome != model.OutcomeTargetError || plain.ErrorClass != "check" || plain.Err != errCheckFailed {
		t.Fatalf("plain check response = %+v", plain)
	}
	_, _, errs := rec.snapshot()
	if len(errs) != 1 || errs[0].class != "check" || !strings.Contains(errs[0].message, "plain check failure") {
		t.Fatalf("plain check errors = %+v", errs)
	}

	asserted := h.Do(ctx, &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/assert", CaptureBody: true,
		Check: func(*exec.HTTPResponse) error {
			return &scenario.CheckError{Class: "assertion", Message: "unexpected payload"}
		},
	})
	if asserted.Outcome != model.OutcomeTargetError || asserted.ErrorClass != "assertion" {
		t.Fatalf("assertion response = %+v", asserted)
	}

	step := &scenario.RequestStep{
		Name: "extract",
		Extractors: []scenario.Extractor{
			{Name: "tok", Kind: scenario.ExtractJSON, Expr: "tok", Required: true},
		},
	}
	vars := map[string]string{}
	ok := h.Do(ctx, &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/ok", CaptureBody: true,
		Check: func(resp *exec.HTTPResponse) error { return step.Check(resp, vars) },
	})
	if ok.Outcome != model.OutcomeSuccess {
		t.Fatalf("check success response = %+v", ok)
	}
	if vars["tok"] != "abc" {
		t.Fatalf("extracted vars = %+v", vars)
	}
}

func TestHostDoStatusAndBodyTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fail":
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("server-error"))
		default:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("abcdef"))
		}
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	rec := newDeepRecorder()
	h := newVUHost(newCovEngine(t, cfg, rec), 1)
	ctx := context.Background()

	failed := h.Do(ctx, &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/fail"})
	if failed.Outcome != model.OutcomeTargetError || failed.ErrorClass != "status" || failed.Err != nil {
		t.Fatalf("status failure response = %+v", failed)
	}
	_, _, errs := rec.snapshot()
	if len(errs) != 1 || errs[0].class != "status" || !strings.Contains(errs[0].message, "status 500") {
		t.Fatalf("status errors = %+v", errs)
	}

	big := h.Do(ctx, &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/body", CaptureBody: true, MaxBodyBytes: 2,
	})
	if big.Outcome != model.OutcomeSuccess || string(big.Body) != "ab" || big.BytesIn != 6 {
		t.Fatalf("truncated body response = %+v body=%q bytesIn=%d", big, big.Body, big.BytesIn)
	}

	allowed := h.Do(ctx, &exec.HTTPRequest{
		Method: http.MethodGet, URL: srv.URL + "/fail", ExpectedStatus: []int{500},
	})
	if allowed.Outcome != model.OutcomeSuccess || allowed.Status != http.StatusInternalServerError {
		t.Fatalf("expected status response = %+v", allowed)
	}
}
