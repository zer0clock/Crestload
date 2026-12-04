package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

type phaseRecorder struct {
	mu       sync.Mutex
	statuses []int
	timed    int
	dns      time.Duration
	connect  time.Duration
	tls      time.Duration
	ttfb     time.Duration
	transfer time.Duration
}

func (r *phaseRecorder) RecordRequest(string, model.Outcome, time.Duration, int64, int64, string) {}
func (r *phaseRecorder) RecordTransaction(string, model.Outcome, time.Duration)                   {}
func (r *phaseRecorder) RecordError(string, string, string, string)                               {}
func (r *phaseRecorder) SetUsers(model.UsersSnapshot)                                             {}

func (r *phaseRecorder) RecordStatus(code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statuses = append(r.statuses, code)
}

func (r *phaseRecorder) RecordTiming(dns, connect, tls, ttfb, transfer time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.timed++
	r.dns += dns
	r.connect += connect
	r.tls += tls
	r.ttfb += ttfb
	r.transfer += transfer
}

func (r *phaseRecorder) snapshot() (statuses []int, timed int, ttfb time.Duration, tls time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int(nil), r.statuses...), r.timed, r.ttfb, r.tls
}

func TestHostRecordsStatusAndTiming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	rec := &phaseRecorder{}
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/ok"})
	if resp.Outcome != model.OutcomeSuccess || resp.Status != http.StatusCreated {
		t.Fatalf("response = %+v", resp)
	}
	statuses, timed, ttfb, _ := rec.snapshot()
	if len(statuses) != 1 || statuses[0] != http.StatusCreated {
		t.Fatalf("statuses = %+v", statuses)
	}
	if timed != 1 || ttfb <= 0 {
		t.Fatalf("timing = %d, ttfb %v", timed, ttfb)
	}
}

func TestHostRecordsTLSPhase(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	cfg.HTTP.TLSInsecureSkipVerify = true
	rec := &phaseRecorder{}
	h := newVUHost(newCovEngine(t, cfg, rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/ok"})
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	_, _, _, tlsPhase := rec.snapshot()
	if tlsPhase <= 0 {
		t.Fatalf("tls phase = %v", tlsPhase)
	}
}

func TestHostTimingDisabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	cfg.HTTP.DisableTiming = true
	rec := &phaseRecorder{}
	h := newVUHost(newCovEngine(t, cfg, rec), 1)
	if resp := h.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/ok"}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	if statuses, timed, _, _ := rec.snapshot(); timed != 0 || len(statuses) != 1 {
		t.Fatalf("timed=%d statuses=%+v", timed, statuses)
	}
}

func TestHostTimingOnFailedRequestIsZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	rec := &phaseRecorder{}
	h := newVUHost(newCovEngine(t, loadCfg(t), rec), 1)
	resp := h.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: url + "/gone"})
	if resp.Outcome == model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	statuses, timed, ttfb, _ := rec.snapshot()
	if len(statuses) != 0 || timed != 1 || ttfb != 0 {
		t.Fatalf("statuses=%+v timed=%d ttfb=%v", statuses, timed, ttfb)
	}
}

func TestRequestTimingCallbacksAndSpan(t *testing.T) {
	start := time.Now()
	trace := &requestTiming{start: start}
	clientTrace := trace.clientTrace()
	clientTrace.DNSStart(httptrace.DNSStartInfo{Host: "example.test"})
	time.Sleep(time.Millisecond)
	clientTrace.DNSDone(httptrace.DNSDoneInfo{})
	trace.firstByte = start.Add(2 * time.Millisecond)

	if _, _, _, ttfb, _ := trace.phases(time.Second); ttfb <= 0 {
		t.Fatalf("ttfb = %v", ttfb)
	}
	dns, connect, tlsPhase, ttfb, transfer := trace.phases(5 * time.Millisecond)
	_ = connect
	_ = tlsPhase
	if dns <= 0 || ttfb <= 0 {
		t.Fatalf("phases = dns %v ttfb %v", dns, ttfb)
	}
	if transfer != 3*time.Millisecond {
		t.Fatalf("transfer = %v", transfer)
	}
	if _, _, _, _, transfer := trace.phases(time.Millisecond); transfer != 0 {
		t.Fatalf("short total transfer = %v", transfer)
	}
	if span(time.Time{}, time.Now()) != 0 {
		t.Fatal("span with zero start")
	}
	now := time.Now()
	if span(now, now.Add(-time.Second)) != 0 {
		t.Fatal("span with reversed times")
	}

	noFirstByte := &requestTiming{start: start}
	if _, _, _, ttfb, _ := noFirstByte.phases(time.Second); ttfb != 0 {
		t.Fatalf("ttfb without first byte = %v", ttfb)
	}
}
