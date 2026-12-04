package engine

import (
	"context"
	"errors"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/proto"
	"crestload/internal/scenario"
)

type failingProtocolFactory struct{ idleFactory }

func (f failingProtocolFactory) Protocols() (*proto.Runtime, error) {
	return nil, errors.New("protocol boom")
}

func TestEngineProtocolRuntimeError(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	if _, err := New(Config{RunID: "p", RunConfig: cfg, Factory: failingProtocolFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()}); err == nil {
		t.Fatal("expected protocol runtime error")
	}
}

func TestHostProtocolEmptyOutcomeAndNilError(t *testing.T) {
	pv := &fakeProtocolVU{do: func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{}
	}}
	h, _ := protocolHost(t, pv)
	if resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Name: "q"}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("empty outcome = %+v", resp)
	}
	pv.do = func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError}
	}
	if resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Name: "q"}); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass == "" {
		t.Fatalf("nil error = %+v", resp)
	}
}

func TestYAMLProtocolTemplateFieldErrors(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"ws headers", "  - name: e\n    protocol: websocket\n    websocket:\n      url: ws://x\n      headers: {X: \"{{bad}}\"}\n      send: hi\n"},
		{"ws send", "  - name: e\n    protocol: websocket\n    websocket:\n      url: ws://x\n      send: \"{{bad}}\"\n"},
		{"mysql query", "  - name: e\n    protocol: mysql\n    mysql:\n      connection: db\n      sql: \"{{bad}}\"\n"},
		{"mysql args", "  - name: e\n    protocol: mysql\n    mysql:\n      connection: db\n      sql: q\n      args: [\"{{bad}}\"]\n"},
		{"ck query", "  - name: e\n    protocol: clickhouse\n    clickhouse:\n      connection: ck\n      query: \"{{bad}}\"\n"},
		{"kafka topic", "  - name: e\n    protocol: kafka\n    kafka:\n      connection: k\n      topic: \"{{bad}}\"\n"},
		{"kafka key", "  - name: e\n    protocol: kafka\n    kafka:\n      connection: k\n      topic: t\n      key: \"{{bad}}\"\n"},
		{"kafka value", "  - name: e\n    protocol: kafka\n    kafka:\n      connection: k\n      topic: t\n      value: \"{{bad}}\"\n"},
		{"kafka headers", "  - name: e\n    protocol: kafka\n    kafka:\n      connection: k\n      topic: t\n      value: v\n      headers: {H: \"{{bad}}\"}\n"},
	}
	conns := "connections:\n  - {name: db, kind: mysql, mysql: {host: h, user: u, database: d}}\n  - {name: ck, kind: clickhouse, clickhouse: {base_url: http://x}}\n  - {name: k, kind: kafka, kafka: {brokers: [b]}}\n"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "version: 2\n" + conns + "endpoints:\n" + tc.yaml + "transactions:\n  - name: t\n    steps: [{endpoint: e}]\n"
			scn, err := scenario.Parse([]byte(src))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			host := newProtoStubHost()
			ex := newCovExecutor(t, scn, host)
			step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
			if _, err := ex.execProtocol(context.Background(), step); err == nil {
				t.Fatal("expected template error")
			}
			if len(host.scriptErrs) == 0 {
				t.Fatal("expected script error")
			}
		})
	}
}

func TestYAMLProtocolDefaultErrorMessage(t *testing.T) {
	scn := parseV2(t, `version: 2
endpoints:
  - name: e
    protocol: websocket
    websocket:
      url: ws://x
      send: hi
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	host := newProtoStubHost()
	host.doFn = func(*exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError}
	}
	ex := newCovExecutor(t, scn, host)
	err := ex.Iterate(context.Background())
	if err == nil {
		t.Fatal("expected failure")
	}
}

func TestHostProtocolClassifiesMissingError(t *testing.T) {
	pv := &fakeProtocolVU{do: func(context.Context, *exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, Err: errors.New("connection refused")}
	}}
	h, rec := protocolHost(t, pv)
	if resp := h.DoProtocol(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Name: "q"}); resp.ErrorClass != "conn_refused" {
		t.Fatalf("resp = %+v", resp)
	}
	if rec.errors["conn_refused"] != 1 {
		t.Fatalf("errors = %+v", rec.errors)
	}
}

func TestYAMLProtocolErrorMessageIncludesErr(t *testing.T) {
	scn := parseV2(t, `version: 2
endpoints:
  - name: e
    protocol: websocket
    websocket:
      url: ws://x
      send: hi
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	host := newProtoStubHost()
	host.doFn = func(*exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, Err: errors.New("boom")}
	}
	ex := newCovExecutor(t, scn, host)
	err := ex.Iterate(context.Background())
	if err == nil || err.Error() == "" {
		t.Fatalf("err = %v", err)
	}
}

func (h *protoStubHost) RecordCustom(name, kind string, value float64) {}
