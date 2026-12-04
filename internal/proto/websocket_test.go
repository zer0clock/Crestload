package proto

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func wsTestServer(t *testing.T, handler func(ctx context.Context, c *websocket.Conn)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		handler(r.Context(), c)
	}))
}

func wsRuntime(t *testing.T, url string) (*Runtime, *VU) {
	t.Helper()
	rt, err := newRuntime("run", testConnections(t), deps{})
	if err != nil {
		t.Fatal(err)
	}
	return rt, rt.NewVU(1)
}

func wsRequest(url string) *exec.ProtocolRequest {
	return &exec.ProtocolRequest{
		Kind: exec.ProtocolWebSocket, Name: "ws", Capture: true,
		WebSocket: &exec.WebSocketRequest{
			URL: url, Send: true, Payload: []byte("ping"), ExpectReply: true, SendType: "text",
		},
	}
}

func TestWebSocketEcho(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		_ = c.Write(ctx, typ, data)
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.ExpectContains = "ping"
	resp := vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "ping" || resp.Header.Get("X-WebSocket-Type") != "text" {
		t.Fatalf("resp = %+v body=%s", resp, resp.Body)
	}
	if resp.BytesIn != 4 || resp.BytesOut != 4 {
		t.Fatalf("bytes = %d/%d", resp.BytesIn, resp.BytesOut)
	}
	req.WebSocket.OmitTypeHeader = true
	resp = vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "ping" || resp.BytesIn != 4 || resp.Header != nil {
		t.Fatalf("body-only echo = %+v", resp)
	}
}

func TestWebSocketBinaryAndReceiveOnly(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		_ = c.Write(ctx, websocket.MessageBinary, []byte{1, 2, 3})
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := &exec.ProtocolRequest{
		Kind: exec.ProtocolWebSocket, Name: "ws", Capture: true,
		WebSocket: &exec.WebSocketRequest{URL: srv.URL, ExpectReply: true},
	}
	resp := vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || resp.Header.Get("X-WebSocket-Type") != "binary" || resp.BytesIn != 3 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestWebSocketReuse(t *testing.T) {
	var conns atomic.Int32
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		conns.Add(1)
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			_ = c.Write(ctx, typ, data)
		}
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.Reuse = true
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("first = %+v", resp)
	}
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("second = %+v", resp)
	}
	if conns.Load() != 1 {
		t.Fatalf("connections = %d", conns.Load())
	}
	vu.Close()
	vu.Close()
}

func TestWebSocketReuseErrorEvictsAndRedials(t *testing.T) {
	var conns atomic.Int32
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		conns.Add(1)
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		_ = c.Write(ctx, typ, data)
		// Handler returns after one echo, closing the connection so the
		// cached reuse connection breaks before the next request.
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.Reuse = true
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("first = %+v", resp)
	}
	time.Sleep(50 * time.Millisecond) // let the server-side close propagate
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("broken reuse = %+v", resp)
	}
	vu.mu.Lock()
	_, cached := vu.ws["ws"]
	vu.mu.Unlock()
	if cached {
		t.Fatal("broken connection still cached after error")
	}
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("redial = %+v", resp)
	}
	if conns.Load() != 2 {
		t.Fatalf("connections = %d, want 2 (redial after eviction)", conns.Load())
	}
	vu.Close()
}

func TestWebSocketExpectContainsLoops(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		_, _, _ = c.Read(ctx)
		_ = c.Write(ctx, websocket.MessageText, []byte("nope"))
		_ = c.Write(ctx, websocket.MessageText, []byte("pong"))
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.ExpectContains = "pong"
	resp := vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "pong" {
		t.Fatalf("resp = %+v body=%s", resp, resp.Body)
	}
}

func TestWebSocketMismatchTimesOut(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		_, _, _ = c.Read(ctx)
		for {
			if err := c.Write(ctx, websocket.MessageText, []byte("nope")); err != nil {
				return
			}
		}
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.ExpectContains = "pong"
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	resp := vu.Do(ctx, req)
	if resp.Outcome != model.OutcomeTargetError || !strings.Contains(resp.ErrorClass, "timeout") {
		t.Fatalf("mismatch = %+v", resp)
	}
}

func TestWebSocketDialFailure(t *testing.T) {
	_, vu := wsRuntime(t, "ws://127.0.0.1:1")
	resp := vu.Do(context.Background(), wsRequest("ws://127.0.0.1:1"))
	if resp.Outcome != model.OutcomeTargetError || !strings.Contains(resp.ErrorClass, "ws_dial") {
		t.Fatalf("dial = %+v", resp)
	}
}

func TestWebSocketReadLimit(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		_, _, _ = c.Read(ctx)
		_ = c.Write(ctx, websocket.MessageText, []byte(strings.Repeat("x", 64)))
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.MaxBodyBytes = 8
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("limit = %+v", resp)
	}
}

func TestWebSocketErrors(t *testing.T) {
	rt, _ := newRuntime("run", testConnections(t), deps{})
	vu := rt.NewVU(1)
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolWebSocket}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("nil ws = %+v", resp)
	}
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolWebSocket, WebSocket: &exec.WebSocketRequest{}}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("empty url = %+v", resp)
	}
	if got := messageTypeName(websocket.MessageBinary); got != "binary" {
		t.Fatalf("type = %q", got)
	}
	if got := messageTypeName(websocket.MessageText); got != "text" {
		t.Fatalf("type = %q", got)
	}
}

func TestWebSocketFailureHelper(t *testing.T) {
	resp := wsFailure(context.Background(), errors.New("write boom"), "ws_send", time.Now(), 1, 2)
	if resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "ws_send" {
		t.Fatalf("resp = %+v", resp)
	}
}
