package engine

import (
	"context"
	"strings"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type protoStubHost struct {
	*stubHost
	protocolReqs []*exec.ProtocolRequest
	doFn         func(*exec.ProtocolRequest) *exec.HTTPResponse
}

func newProtoStubHost() *protoStubHost {
	return &protoStubHost{stubHost: newStubHost()}
}

func (h *protoStubHost) DoProtocol(_ context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	h.protocolReqs = append(h.protocolReqs, req)
	if h.doFn != nil {
		return h.doFn(req)
	}
	resp := &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
	if req.Check != nil {
		_ = req.Check(resp)
	}
	return resp
}

func parseV2(t *testing.T, src string) *scenario.Scenario {
	t.Helper()
	scn, err := scenario.Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return scn
}

func TestYAMLProtocolWebSocket(t *testing.T) {
	scn := parseV2(t, `version: 2
name: ws
endpoints:
  - name: ping
    protocol: websocket
    websocket:
      url: "ws://host/{{vu.id}}"
      headers: {X-A: "{{vu.id}}"}
      send_type: binary
      send: "hello {{vu.id}}"
      expect: {body_contains: pong}
      reuse: true
      timeout_ms: 2000
transactions:
  - name: t
    steps: [{endpoint: ping}]
`)
	host := newProtoStubHost()
	host.vuID = 1
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	if len(host.protocolReqs) != 1 {
		t.Fatalf("requests = %d", len(host.protocolReqs))
	}
	req := host.protocolReqs[0]
	if req.Kind != exec.ProtocolWebSocket || req.WebSocket == nil || req.WebSocket.URL != "ws://host/1" || req.WebSocket.Headers["X-A"] != "1" || !req.WebSocket.Send || string(req.WebSocket.Payload) != "hello 1" || !req.WebSocket.Reuse || req.WebSocket.ExpectContains != "pong" || !req.Capture || req.Check == nil {
		t.Fatalf("req = %+v ws=%+v", req, req.WebSocket)
	}
}

func TestYAMLProtocolSQL(t *testing.T) {
	scn := parseV2(t, `version: 2
name: sql
connections:
  - name: db
    kind: mysql
    mysql: {host: h, user: u, database: d}
  - name: ck
    kind: clickhouse
    clickhouse: {base_url: "http://localhost:8123"}
endpoints:
  - name: q
    protocol: mysql
    mysql:
      connection: db
      sql: "SELECT {{vu.id}}"
      args: ["{{vu.id}}"]
      max_rows: 7
      extract: {x: {json: "rows.0.x"}}
  - name: c
    protocol: clickhouse
    clickhouse:
      connection: ck
      query: "SELECT {{vu.id}}"
transactions:
  - name: t
    steps: [{endpoint: q}, {endpoint: c}]
`)
	host := newProtoStubHost()
	host.vuID = 1
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	if len(host.protocolReqs) != 2 {
		t.Fatalf("requests = %d", len(host.protocolReqs))
	}
	mysql := host.protocolReqs[0]
	if mysql.Kind != exec.ProtocolMySQL || mysql.SQL == nil || mysql.SQL.Mode != "query" || mysql.SQL.Query != "SELECT 1" || len(mysql.SQL.Args) != 1 || mysql.SQL.Args[0] != "1" || mysql.SQL.MaxRows != 7 || !mysql.Capture {
		t.Fatalf("mysql = %+v sql=%+v", mysql, mysql.SQL)
	}
	ck := host.protocolReqs[1]
	if ck.Kind != exec.ProtocolClickHouse || ck.SQL == nil || ck.SQL.Query != "SELECT 1" || ck.Capture {
		t.Fatalf("ck = %+v", ck)
	}
}

func TestYAMLProtocolKafka(t *testing.T) {
	scn := parseV2(t, `version: 2
name: k
connections:
  - name: k
    kind: kafka
    kafka: {brokers: ["127.0.0.1:9092"]}
endpoints:
  - name: p
    protocol: kafka
    kafka:
      connection: k
      action: produce
      topic: "topic-{{vu.id}}"
      key: "k{{vu.id}}"
      value: "v{{vu.id}}"
      headers: {h: "{{vu.id}}"}
  - name: c
    protocol: kafka
    kafka:
      connection: k
      action: consume
      topic: ctopic
      group: g
      start: earliest
      max_records: 3
      min_records: 2
      extract: {v: {json: value}}
transactions:
  - name: t
    steps: [{endpoint: p}, {endpoint: c}]
`)
	host := newProtoStubHost()
	host.vuID = 1
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	if len(host.protocolReqs) != 2 {
		t.Fatalf("requests = %d", len(host.protocolReqs))
	}
	p := host.protocolReqs[0]
	if p.Kafka == nil || p.Kafka.Action != "produce" || p.Kafka.Topic != "topic-1" || p.Kafka.Key != "k1" || string(p.Kafka.Value) != "v1" || p.Kafka.Headers["h"] != "1" {
		t.Fatalf("produce = %+v", p.Kafka)
	}
	c := host.protocolReqs[1]
	if c.Kafka == nil || c.Kafka.Action != "consume" || c.Kafka.Group != "g" || c.Kafka.Start != "earliest" || c.Kafka.MaxRecords != 3 || c.Kafka.MinRecords != 2 || !c.Capture {
		t.Fatalf("consume = %+v", c.Kafka)
	}
}

func TestYAMLProtocolTemplateErrors(t *testing.T) {
	scn := parseV2(t, `version: 2
name: err
connections:
  - name: db
    kind: mysql
    mysql: {host: h, user: u, database: d}
  - name: k
    kind: kafka
    kafka: {brokers: ["127.0.0.1:9092"]}
endpoints:
  - name: ws
    protocol: websocket
    websocket:
      url: "{{missing_url}}"
      headers: {X: "{{missing_header}}"}
      send: hi
      expect: {body_contains: x}
  - name: sql
    protocol: mysql
    mysql:
      connection: db
      sql: "{{missing_sql}}"
      args: ["{{missing_arg}}"]
  - name: k
    protocol: kafka
    kafka:
      connection: k
      action: produce
      topic: "{{missing_topic}}"
      key: "{{missing_key}}"
      value: "{{missing_value}}"
      headers: {h: "{{missing_kh}}"}
transactions:
  - name: t
    steps: [{endpoint: ws}, {endpoint: sql}, {endpoint: k}]
`)
	host := newProtoStubHost()
	ex := newCovExecutor(t, scn, host)
	_ = ex.Iterate(context.Background())
	reqs, _, _, errs := host.snapshot()
	if len(reqs) != 0 || len(errs) == 0 {
		t.Fatalf("http reqs=%d scriptErrs=%d", len(reqs), len(errs))
	}
}

func TestYAMLProtocolBuildMissingDefinitions(t *testing.T) {
	host := newProtoStubHost()
	ex := newCovExecutor(t, &scenario.Scenario{Flows: []*scenario.Flow{{Name: "f", Weight: 1}}}, host)
	cases := []*scenario.ProtocolStep{
		{Name: "ws", Kind: exec.ProtocolWebSocket},
		{Name: "sql", Kind: exec.ProtocolMySQL},
		{Name: "k", Kind: exec.ProtocolKafka},
		{Name: "bogus", Kind: "bogus"},
	}
	for _, step := range cases {
		if _, err := ex.execProtocol(context.Background(), step); err == nil {
			t.Fatalf("%s: expected error", step.Name)
		}
	}
	if len(host.scriptErrs) < 2 {
		t.Fatalf("script errors = %d", len(host.scriptErrs))
	}
}

func TestYAMLProtocolNoProtocolHost(t *testing.T) {
	host := newStubHost()
	ex := newCovExecutor(t, &scenario.Scenario{Flows: []*scenario.Flow{{Name: "f", Weight: 1}}}, host)
	step := &scenario.ProtocolStep{Name: "ws", Kind: exec.ProtocolWebSocket, WebSocket: &scenario.WebSocketStep{URL: mustTpl(t, "ws://x")}}
	if _, err := ex.execProtocol(context.Background(), step); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("err = %v", err)
	}
}

func TestYAMLProtocolCheckFailureAndContinue(t *testing.T) {
	scn := parseV2(t, `version: 2
name: c
endpoints:
  - name: e
    protocol: websocket
    websocket:
      url: "ws://x"
      send: hi
      expect: {body_contains: pong}
      continue_on_error: true
  - name: ok
    protocol: websocket
    websocket:
      url: "ws://x"
      send: hi
transactions:
  - name: t
    steps: [{endpoint: e}, {endpoint: ok}]
`)
	host := newProtoStubHost()
	host.doFn = func(req *exec.ProtocolRequest) *exec.HTTPResponse {
		if req.Name == "e" {
			return &exec.HTTPResponse{Outcome: model.OutcomeSuccess, Body: []byte("nope")}
		}
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
	}
	ex := newCovExecutor(t, scn, host)
	_ = ex.Iterate(context.Background())
	if len(host.protocolReqs) != 2 {
		t.Fatalf("continue_on_error did not run next step: %d", len(host.protocolReqs))
	}
}
