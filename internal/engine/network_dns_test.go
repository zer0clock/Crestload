package engine

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func withLookup(t *testing.T, fn func(context.Context, string) ([]string, error)) {
	t.Helper()
	old := lookupHost
	lookupHost = fn
	t.Cleanup(func() { lookupHost = old })
}

func TestDNSCacheTTL(t *testing.T) {
	var calls atomic.Int64
	withLookup(t, func(context.Context, string) ([]string, error) {
		calls.Add(1)
		return []string{"127.0.0.1"}, nil
	})
	cache := newDNSCache(time.Hour)
	if addrs, err := cache.addrs(context.Background(), "example.test"); err != nil || len(addrs) != 1 {
		t.Fatalf("addrs = %v %v", addrs, err)
	}
	if _, err := cache.addrs(context.Background(), "example.test"); err != nil {
		t.Fatalf("cached addrs: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("lookups = %d, want cache hit", calls.Load())
	}
	short := newDNSCache(time.Millisecond)
	if _, err := short.addrs(context.Background(), "example.test"); err != nil {
		t.Fatalf("first: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := short.addrs(context.Background(), "example.test"); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("lookups = %d, want expiry refetch", calls.Load())
	}
	if nilCache := newDNSCache(0); nilCache != nil {
		t.Fatal("zero ttl should disable the cache")
	}
	var disabled *dnsCache
	if addrs, err := disabled.addrs(context.Background(), "example.test"); err != nil || len(addrs) != 1 {
		t.Fatalf("disabled cache addrs = %v %v", addrs, err)
	}
	withLookup(t, func(context.Context, string) ([]string, error) { return nil, errors.New("dns boom") })
	if _, err := newDNSCache(time.Hour).addrs(context.Background(), "bad.test"); err == nil || !strings.Contains(err.Error(), "dns") {
		t.Fatalf("dns error = %v", err)
	}
}

func TestDNSCacheDial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	withLookup(t, func(context.Context, string) ([]string, error) {
		return []string{"127.0.0.1"}, nil
	})
	cfg := loadCfg(t)
	cfg.HTTP.DNSTTLMS = 60_000
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: "http://localhost:" + strconv.Itoa(port) + "/ok"})
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
}

func TestDNSCacheDialIPLiteral(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	cfg := loadCfg(t)
	cfg.HTTP.DNSTTLMS = 60_000
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: server.URL + "/ok"}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("ip literal response = %+v", resp)
	}
}

func TestDefaultLookupHost(t *testing.T) {
	addrs, err := lookupHost(context.Background(), "localhost")
	if err != nil || len(addrs) == 0 {
		t.Fatalf("localhost lookup = %v %v", addrs, err)
	}
}

func TestDNSCacheDialFallbackAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	cfg := loadCfg(t)
	cfg.HTTP.DNSTTLMS = 60_000
	cfg.HTTP.ConnectTimeoutMS = 200
	withLookup(t, func(context.Context, string) ([]string, error) {
		return []string{"::1", "127.0.0.1"}, nil
	})
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: "http://fallback.test:" + strconv.Itoa(port) + "/ok"}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("fallback response = %+v", resp)
	}
	withLookup(t, func(context.Context, string) ([]string, error) { return nil, nil })
	host = newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: "http://empty.test:" + strconv.Itoa(port) + "/ok"}); resp.Outcome == model.OutcomeSuccess {
		t.Fatal("empty DNS answer succeeded")
	}
	withLookup(t, func(context.Context, string) ([]string, error) { return nil, errors.New("boom") })
	host = newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: "http://broken.test:" + strconv.Itoa(port) + "/ok"}); resp.Outcome == model.OutcomeSuccess {
		t.Fatal("DNS error succeeded")
	}
}

func TestBaseURLForVU(t *testing.T) {
	cfg := model.DefaultRunConfig()
	if got := baseURLForVU(cfg, 3); got != "" {
		t.Fatalf("no base urls = %q", got)
	}
	cfg.BaseURL = "http://single"
	if got := baseURLForVU(cfg, 1); got != "http://single" {
		t.Fatalf("single base = %q", got)
	}
	cfg.BaseURLs = []model.BaseURLTarget{{URL: "http://a", Weight: 2}, {URL: "http://b", Weight: 1}}
	if got := baseURLForVU(cfg, 0); got != "http://a" {
		t.Fatalf("vu0 = %q", got)
	}
	if got := baseURLForVU(cfg, 2); got != "http://b" {
		t.Fatalf("vu2 = %q", got)
	}
	if got := baseURLForVU(cfg, 3); got != "http://a" {
		t.Fatalf("vu3 wrap = %q", got)
	}
	cfg.BaseURLs = []model.BaseURLTarget{{URL: "http://a", Weight: 0}}
	if got := baseURLForVU(cfg, 1); got != "http://a" {
		t.Fatalf("zero weights = %q", got)
	}
}

func TestMultiBaseURLRun(t *testing.T) {
	var hitsA, hitsB atomic.Int64
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hitsA.Add(1) }))
	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hitsB.Add(1) }))
	defer serverA.Close()
	defer serverB.Close()
	urlTemplate, err := scenario.CompileTemplate("/x")
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	scn := &scenario.Scenario{Flows: []*scenario.Flow{{
		Name: "f", Weight: 1,
		Steps: []scenario.Step{&scenario.RequestStep{Name: "get", Method: http.MethodGet, URL: urlTemplate}},
	}}}
	cfg := loadCfg(t)
	cfg.Users = 4
	cfg.DurationSeconds = 1
	cfg.Normalize()
	cfg.BaseURL = ""
	cfg.BaseURLs = []model.BaseURLTarget{{URL: serverA.URL, Weight: 1}, {URL: serverB.URL, Weight: 1}}
	factory := NewYAMLFactory(scn, cfg, nil, "run-multi", "")
	eng, err := New(Config{RunID: "multi", RunConfig: cfg, Factory: factory, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if hitsA.Load() == 0 || hitsB.Load() == 0 {
		t.Fatalf("hits = %d/%d, want both targets", hitsA.Load(), hitsB.Load())
	}
}
