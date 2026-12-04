package proto

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func chRuntime(t *testing.T, base string) (*Runtime, exec.Connection) {
	t.Helper()
	conns := testConnections(t)
	conns["ck"] = exec.Connection{Name: "ck", Kind: exec.ProtocolClickHouse, ClickHouse: &exec.ClickHouseConfig{
		BaseURL: base, Database: "app", Username: "u", Password: "p",
		Headers: map[string]string{"X-Extra": "v"}, Params: map[string]string{"max_threads": "2"},
	}}
	rt, err := newRuntime("run", conns, deps{})
	if err != nil {
		t.Fatal(err)
	}
	return rt, conns["ck"]
}

func chRequest(capture bool, max int64) *exec.ProtocolRequest {
	req := &exec.ProtocolRequest{Kind: exec.ProtocolClickHouse, Connection: "ck", Capture: capture, MaxBodyBytes: max}
	req.SQL = &exec.SQLRequest{Query: "SELECT 1"}
	return req
}

func TestClickHouseSuccess(t *testing.T) {
	var gotBody, gotDB, gotFormat, gotParam, gotUser, gotKey, gotExtra, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		gotDB = r.URL.Query().Get("database")
		gotFormat = r.URL.Query().Get("default_format")
		gotParam = r.URL.Query().Get("max_threads")
		gotUser = r.Header.Get("X-ClickHouse-User")
		gotKey = r.Header.Get("X-ClickHouse-Key")
		gotExtra = r.Header.Get("X-Extra")
		w.Header().Set("X-Resp", "1")
		_, _ = w.Write([]byte("{\"data\":[{\"n\":1}]}"))
	}))
	defer srv.Close()
	rt, _ := chRuntime(t, srv.URL)
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), chRequest(true, 0))
	if resp.Outcome != model.OutcomeSuccess || resp.Status != 200 || !strings.Contains(string(resp.Body), "data") {
		t.Fatalf("resp = %+v body=%s", resp, resp.Body)
	}
	if gotMethod != "POST" || gotBody != "SELECT 1" || gotDB != "app" || gotFormat != "JSON" || gotParam != "2" || gotUser != "u" || gotKey != "p" || gotExtra != "v" {
		t.Fatalf("request = %s %q %s %s %s %s %s %s", gotMethod, gotBody, gotDB, gotFormat, gotParam, gotUser, gotKey, gotExtra)
	}
	if resp.Header.Get("X-Resp") != "1" {
		t.Fatalf("response header = %v", resp.Header)
	}
}

func TestClickHouseNoCaptureAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(string(body), "case=500"):
			w.WriteHeader(500)
			_, _ = w.Write([]byte("boom"))
		case strings.Contains(string(body), "case=big"):
			_, _ = w.Write([]byte(strings.Repeat("x", 100)))
		default:
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer srv.Close()
	rt, _ := chRuntime(t, srv.URL)
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), chRequest(false, 0))
	if resp.Outcome != model.OutcomeSuccess || len(resp.Body) != 0 {
		t.Fatalf("no capture = %+v", resp)
	}
	req := chRequest(true, 10)
	req.SQL.Query = "SELECT 1 /*case=big*/"
	resp = vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || len(resp.Body) != 10 {
		t.Fatalf("oversize = %+v len=%d", resp, len(resp.Body))
	}
	req = chRequest(true, 0)
	req.SQL.Query = "SELECT 1 /*case=500*/"
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "clickhouse_status" {
		t.Fatalf("500 = %+v", resp)
	}
	req = &exec.ProtocolRequest{Kind: exec.ProtocolClickHouse, Connection: "ck"}
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("missing sql = %+v", resp)
	}
}

func TestClickHouseNetworkAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	rt, _ := chRuntime(t, srv.URL)
	vu := rt.NewVU(1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if resp := vu.Do(ctx, chRequest(true, 0)); resp.Outcome != model.OutcomeTargetError || !strings.Contains(resp.ErrorClass, "timeout") {
		t.Fatalf("timeout = %+v", resp)
	}
	srv.Close()
	rt2, _ := chRuntime(t, srv.URL)
	vu2 := rt2.NewVU(2)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel2()
	if resp := vu2.Do(ctx2, chRequest(true, 0)); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("network = %+v", resp)
	}
}

func TestClickHouseClientCreationErrors(t *testing.T) {
	rt, _ := newRuntime("run", map[string]exec.Connection{
		"ck": {Name: "ck", Kind: exec.ProtocolClickHouse, ClickHouse: &exec.ClickHouseConfig{BaseURL: "://bad"}},
	}, deps{})
	vu := rt.NewVU(1)
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolClickHouse, Connection: "ck", SQL: &exec.SQLRequest{Query: "q"}}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("bad url = %+v", resp)
	}
	if _, err := newClickHouseClient(exec.ClickHouseConfig{BaseURL: "ftp://x"}); err == nil {
		t.Fatal("expected scheme error")
	}
}

func TestClickHouseReadError(t *testing.T) {
	var closed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		closed.Store(true)
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, buf, _ := hj.Hijack()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabc")
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer srv.Close()
	rt, _ := chRuntime(t, srv.URL)
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), chRequest(true, 0))
	if !closed.Load() || resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("read error = %+v", resp)
	}
}
