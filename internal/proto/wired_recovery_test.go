package proto

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestWiredTimeoutRedialsOnlyFailedEndpoint(t *testing.T) {
	var failedOpens, healthyOpens atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		stall := false
		if r.URL.Path == "/a" {
			stall = failedOpens.Add(1) == 1
		} else {
			healthyOpens.Add(1)
		}
		for {
			kind, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if !stall {
				if err := c.Write(r.Context(), kind, data); err != nil {
					return
				}
			}
		}
	}))
	defer srv.Close()
	rt, vu := wsRuntime(t, srv.URL)
	defer rt.Close()
	defer vu.Close()
	a, b := wsRequest(srv.URL+"/a"), wsRequest(srv.URL+"/b")
	a.Name, b.Name = "a", "b"
	a.WebSocket.Reuse, b.WebSocket.Reuse = true, true
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if res := vu.Do(ctx, b); res.Outcome != model.OutcomeSuccess {
		t.Fatal(res)
	}
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	res := vu.Do(short, a)
	stop()
	if res.Outcome != model.OutcomeTargetError || res.ErrorClass != "ws_receive_timeout" {
		t.Fatalf("stalled response = %+v", res)
	}
	if vu.ws["a"] != nil || vu.ws["b"] == nil {
		t.Fatal("timeout evicted the wrong endpoint")
	}
	for i := 0; i < 20; i++ {
		for _, req := range []*exec.ProtocolRequest{a, b} {
			if res := vu.Do(ctx, req); res.Outcome != model.OutcomeSuccess || string(res.Body) != "ping" {
				t.Fatalf("recovered response = %+v", res)
			}
		}
	}
	if failedOpens.Load() != 2 || healthyOpens.Load() != 1 {
		t.Fatalf("unexpected reconnects: failed=%d healthy=%d", failedOpens.Load(), healthyOpens.Load())
	}
}
