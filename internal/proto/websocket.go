package proto

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"crestload/internal/exec"
	"crestload/internal/model"
)

type webSocketConn struct {
	conn *websocket.Conn
}

func (c *webSocketConn) close() {
	if c != nil && c.conn != nil {
		c.conn.CloseNow()
	}
}

func (v *VU) doWebSocket(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	wsReq := req.WebSocket
	if wsReq == nil {
		return generatorFailed("websocket_request", errors.New("missing websocket request"))
	}
	if strings.TrimSpace(wsReq.URL) == "" {
		return generatorFailed("websocket_request", errors.New("missing websocket url"))
	}
	start := time.Now()
	key := req.Name
	if key == "" {
		key = wsReq.URL
	}
	var conn *webSocketConn
	if wsReq.Reuse {
		v.mu.Lock()
		conn = v.ws[key]
		v.mu.Unlock()
	}
	dialed := conn == nil
	if dialed {
		headers := http.Header{}
		for k, value := range wsReq.Headers {
			headers.Set(k, value)
		}
		raw, _, err := websocket.Dial(ctx, wsReq.URL, &websocket.DialOptions{
			HTTPHeader:      headers,
			CompressionMode: websocket.CompressionDisabled,
		})
		if err != nil {
			return wsFailure(ctx, err, "ws_dial", start, 0, 0)
		}
		conn = &webSocketConn{conn: raw}
	}
	limit := req.MaxBodyBytes
	if limit <= 0 {
		limit = defaultMaxBodyBytes
	}
	conn.conn.SetReadLimit(limit)

	// On any error the connection is closed and evicted so the next reuse
	// attempt redials instead of retrying a broken cached connection.
	cleanup := func() {
		conn.close()
		if wsReq.Reuse {
			v.mu.Lock()
			delete(v.ws, key)
			v.mu.Unlock()
		}
	}
	store := func() {
		if !wsReq.Reuse || !dialed {
			return
		}
		v.mu.Lock()
		v.ws[key] = conn
		v.mu.Unlock()
	}

	var bytesIn, bytesOut int64
	if wsReq.Send {
		messageType := websocket.MessageText
		if wsReq.SendType == "binary" {
			messageType = websocket.MessageBinary
		}
		if err := conn.conn.Write(ctx, messageType, wsReq.Payload); err != nil {
			cleanup()
			return wsFailure(ctx, err, "ws_send", start, bytesIn, int64(len(wsReq.Payload)))
		}
		bytesOut = int64(len(wsReq.Payload))
	}
	res := &exec.HTTPResponse{Elapsed: time.Since(start), BytesIn: 0, BytesOut: bytesOut, Outcome: model.OutcomeSuccess}
	if wsReq.ExpectReply {
		for {
			messageType, data, err := conn.conn.Read(ctx)
			if err != nil {
				cleanup()
				return wsFailure(ctx, err, "ws_receive", start, bytesIn, bytesOut)
			}
			bytesIn += int64(len(data))
			if req.Capture {
				res.Body = data
			}
			if wsReq.ExpectContains == "" || containsFold(string(data), wsReq.ExpectContains) {
				if !wsReq.OmitTypeHeader {
					res.Header = http.Header{"X-Websocket-Type": {messageTypeName(messageType)}}
				}
				break
			}
		}
	}
	res.Elapsed = time.Since(start)
	res.BytesIn = bytesIn
	store()
	return res
}

func messageTypeName(t websocket.MessageType) string {
	if t == websocket.MessageBinary {
		return "binary"
	}
	return "text"
}

func wsFailure(ctx context.Context, err error, prefix string, start time.Time, bytesIn, bytesOut int64) *exec.HTTPResponse {
	class, outcome := classifyExecError(ctx, err, prefix)
	if outcome == model.OutcomeSuccess {
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
	}
	return &exec.HTTPResponse{
		Elapsed: time.Since(start), Err: err, ErrorClass: class, Outcome: outcome,
		BytesIn: bytesIn, BytesOut: bytesOut,
	}
}

func errUnsupportedConnection(kind exec.ProtocolKind) error {
	return fmt.Errorf("unsupported connection kind %q", kind)
}
