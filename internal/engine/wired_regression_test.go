package engine

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"crestload/internal/model"
	"crestload/internal/scenario"
)

// Exercise shared static HTTP templates and two independently cached WS
// endpoints through real sockets. Server counters are independent of Recorder.
func TestWiredConcurrentMixedAccounting(t *testing.T) {
	const users, iterations = 32, 30
	var httpCount, wsCount, opens, closes atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/http" {
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "payload" || r.Header.Get("X-Static") != "yes" {
				t.Errorf("HTTP request corrupted: body=%q header=%q err=%v", body, r.Header.Get("X-Static"), err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			httpCount.Add(1)
			_, _ = w.Write([]byte("ok"))
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		opens.Add(1)
		defer closes.Add(1)
		defer c.CloseNow()
		for {
			kind, body, err := c.Read(r.Context())
			if err != nil {
				return
			}
			wsCount.Add(1)
			if err := c.Write(r.Context(), kind, body); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	src := fmt.Sprintf(`version: 2
defaults:
  base_url: %s
endpoints:
  - name: http
    protocol: http
    http:
      method: POST
      path: /http
      body: payload
      headers: {X-Static: yes}
      expect: {status: [200], body_contains: ok}
  - name: echo-a
    protocol: websocket
    websocket: {url: "%s/a", send: alpha, reuse: true, expect: {body_contains: alpha}}
  - name: echo-b
    protocol: websocket
    websocket: {url: "%s/b", send: beta, reuse: true, expect: {body_contains: beta}}
transactions:
  - name: mixed
    steps:
      - endpoint: http
      - endpoint: echo-a
      - endpoint: echo-b
`, srv.URL, "ws"+srv.URL[4:], "ws"+srv.URL[4:])
	scn, err := scenario.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	cfg := loadCfg(t)
	rec := newFakeRecorder()
	factory := NewYAMLFactory(scn, cfg, nil, "wired-test", srv.URL)
	eng, err := New(Config{RunID: "wired-test", RunConfig: cfg, Factory: factory, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	defer factory.Close()
	defer eng.client.closeIdle()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for id := 0; id < users; id++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			host := newVUHost(eng, id)
			defer host.closeProtocols()
			x, err := factory.NewVU(id, host)
			if err != nil {
				t.Error(err)
				return
			}
			if err := x.Start(ctx); err != nil {
				t.Error(err)
				return
			}
			defer x.Stop(ctx)
			for n := 0; n < iterations; n++ {
				if err := x.Iterate(ctx); err != nil {
					t.Errorf("VU %d iteration %d: %v", id, n, err)
					return
				}
			}
		}(id)
	}
	wg.Wait()
	reqs, txs := rec.count()
	if reqs != users*iterations*3 || txs != users*iterations {
		t.Fatalf("requests=%d transactions=%d", reqs, txs)
	}
	if rec.reqOutcome[model.OutcomeSuccess] != reqs || len(rec.errors) != 0 {
		t.Fatalf("outcomes=%v errors=%v", rec.reqOutcome, rec.errors)
	}
	if httpCount.Load() != users*iterations || wsCount.Load() != users*iterations*2 || opens.Load() != users*2 {
		t.Fatalf("server HTTP=%d WS=%d connections=%d", httpCount.Load(), wsCount.Load(), opens.Load())
	}
	deadline := time.Now().Add(3 * time.Second)
	for closes.Load() != opens.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if closes.Load() != opens.Load() {
		t.Fatalf("WS connections leaked: opened=%d closed=%d", opens.Load(), closes.Load())
	}
}
