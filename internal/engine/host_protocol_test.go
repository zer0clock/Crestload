package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type fakeProtocolVU struct {
	do     func(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse
	closed int
	calls  int
}

func (f *fakeProtocolVU) Do(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	f.calls++
	if f.do != nil {
		return f.do(ctx, req)
	}
	return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
}

func (f *fakeProtocolVU) Close() { f.closed++ }

func protocolHost(t *testing.T, pv protocolVU) (*vuHost, *fakeRecorder) {
	t.Helper()
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "p", RunConfig: cfg, Factory: idleFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	h := newVUHost(eng, 1)
	h.protocol = pv
	return h, rec
}

func TestDoProtocolSuccess(t *testing.T) {
	checked := false
	pv := &fakeProtocolVU{do: func(_ context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
		if req.Kind != exec.ProtocolMySQL || req.Name != "q" {
			t.Fatalf("req = %+v", req)
		}
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess, Body: []byte("{}"), BytesIn: 2, BytesOut: 3}
	}}
	h, rec := protocolHost(t, pv)
	resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolMySQL, Name: "q", Check: func(*exec.HTTPResponse) error { checked = true; return nil },
	})
	if resp.Outcome != model.OutcomeSuccess || !checked || pv.calls != 1 {
		t.Fatalf("resp = %+v checked=%v", resp, checked)
	}
	if rec.requests["q"] != 1 || rec.reqOutcome[model.OutcomeSuccess] != 1 {
		t.Fatalf("record = %+v", rec.requests)
	}
}

func TestDoProtocolCheckError(t *testing.T) {
	pv := &fakeProtocolVU{do: func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess, Body: []byte("bad")}
	}}
	h, rec := protocolHost(t, pv)
	resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolWebSocket, Name: "ws",
		Check: func(*exec.HTTPResponse) error { return &scenario.CheckError{Class: "assertion", Message: "nope"} },
	})
	if resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "assertion" {
		t.Fatalf("resp = %+v", resp)
	}
	if rec.errors["assertion"] != 1 {
		t.Fatalf("errors = %+v", rec.errors)
	}
}

func TestDoProtocolDriverErrors(t *testing.T) {
	pv := &fakeProtocolVU{do: func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, Err: errors.New("connection refused")}
	}}
	h, rec := protocolHost(t, pv)
	resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Name: "k"})
	if resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "conn_refused" {
		t.Fatalf("resp = %+v", resp)
	}
	if rec.errors["conn_refused"] != 1 {
		t.Fatalf("errors = %+v", rec.errors)
	}
	pv.do = func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeGeneratorError, ErrorClass: "local_socket", Err: errors.New("local")}
	}
	resp = h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Name: "k2"})
	if resp.Outcome != model.OutcomeGeneratorError || rec.errors["local_socket"] != 1 {
		t.Fatalf("generator = %+v errors=%+v", resp, rec.errors)
	}
}

func TestDoProtocolUnavailableAndNil(t *testing.T) {
	h, rec := protocolHost(t, nil)
	if resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Name: "q"}); resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "protocol" {
		t.Fatalf("nil protocol = %+v", resp)
	}
	if rec.errors["protocol"] == 0 {
		t.Fatalf("errors = %+v", rec.errors)
	}
	if resp := h.DoProtocol(context.Background(), nil); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("nil req = %+v", resp)
	}
	h2, _ := protocolHost(t, &fakeProtocolVU{do: func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse { return nil }})
	if resp := h2.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Name: "q"}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("nil response = %+v", resp)
	}
}

func TestDoProtocolCanceledParent(t *testing.T) {
	pv := &fakeProtocolVU{do: func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
	}}
	h, rec := protocolHost(t, pv)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp := h.DoProtocol(ctx, &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Name: "q"})
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled = %+v", resp)
	}
	if len(rec.requests) != 0 {
		t.Fatalf("canceled request was recorded: %+v", rec.requests)
	}
}

func TestDoProtocolTimeoutAndDefaultName(t *testing.T) {
	pv := &fakeProtocolVU{do: func(ctx context.Context, _ *exec.ProtocolRequest) *exec.HTTPResponse {
		<-ctx.Done()
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, ErrorClass: "mysql_timeout", Err: ctx.Err(), Elapsed: time.Since(time.Now())}
	}}
	h, rec := protocolHost(t, pv)
	resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Timeout: 10 * time.Millisecond})
	if resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("timeout = %+v", resp)
	}
	if rec.requests["mysql"] != 1 {
		t.Fatalf("default name = %+v", rec.requests)
	}
}

func TestCloseProtocolsAndFactory(t *testing.T) {
	pv := &fakeProtocolVU{}
	h, _ := protocolHost(t, pv)
	h.closeProtocols()
	if pv.closed != 1 {
		t.Fatalf("closed = %d", pv.closed)
	}
	f := NewYAMLFactory(&scenario.Scenario{}, model.DefaultRunConfig(), nil, "run", "")
	if _, err := f.Protocols(); err != nil {
		t.Fatalf("protocols: %v", err)
	}
	f.Close()
	f.Close()
}
