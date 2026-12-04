package scenario

import (
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
)

const v2FullYAML = `version: 2
name: v2-full
defaults:
  base_url: "http://127.0.0.1:8080"
  timeout_ms: 5000
variables:
  user: "u-{{vu.id}}"
connections:
  - name: mysql-main
    kind: mysql
    mysql:
      host: "{{env.DB_HOST|127.0.0.1}}"
      port: 3306
      user: root
      password: "{{env.DB_PASSWORD}}"
      database: app
      params: {charset: utf8mb4}
      tls: skip-verify
      max_open: 16
      max_idle: 4
      conn_max_lifetime_ms: 60000
      dial_timeout_ms: 2000
  - name: ck-main
    kind: clickhouse
    clickhouse:
      base_url: "http://127.0.0.1:8123"
      database: app
      username: default
      password: ""
      headers: {X-Custom: v}
      params: {max_threads: "2"}
      tls_skip_verify: true
  - name: kafka-main
    kind: kafka
    kafka:
      brokers: ["127.0.0.1:9092", "127.0.0.1:9093"]
      client_id: gt
      tls_skip_verify: true
      sasl: {mechanism: scram-sha-256, username: u, password: "{{env.KAFKA_PASSWORD}}"}
      acks: "1"
      dial_timeout_ms: 3000
endpoints:
  - name: login
    protocol: http
    http:
      method: POST
      path: /login
      headers: {Content-Type: application/json}
      body: '{"user":"{{user}}"}'
      expect:
        status: [200, 201]
        body_contains: token
        json: {ok: true}
      extract:
        token: {json: token}
        sid: {header: X-Session}
        csrf: {regex: "csrf=([a-z]+)", group: 1, required: false}
      timeout_ms: 3000
      continue_on_error: true
  - name: ws-ping
    protocol: websocket
    websocket:
      url: "ws://127.0.0.1:8080/ws"
      headers: {X-Client: gt}
      send_type: binary
      send: '{"type":"ping"}'
      expect: {body_contains: pong}
      reuse: true
      timeout_ms: 4000
      continue_on_error: true
  - name: db-query
    protocol: mysql
    mysql:
      connection: mysql-main
      mode: query
      sql: "SELECT id FROM users WHERE id = ?"
      args: ["1"]
      max_rows: 50
      extract: {uid: {json: "rows.0.id"}}
      timeout_ms: 3500
      continue_on_error: true
  - name: db-exec
    protocol: mysql
    mysql:
      connection: mysql-main
      mode: exec
      sql: "UPDATE users SET x = 1"
  - name: ck-count
    protocol: clickhouse
    clickhouse:
      connection: ck-main
      query: "SELECT count() AS n FROM events"
      expect: {status: [200]}
      extract: {n: {json: "data.0.n"}}
      timeout_ms: 4500
      continue_on_error: true
  - name: kafka-produce
    protocol: kafka
    kafka:
      connection: kafka-main
      action: produce
      topic: "load-{{user}}"
      key: "{{user}}"
      value: '{"id":"{{uuid}}"}'
      headers: {h: v}
      extract: {offset: {json: offset}}
      timeout_ms: 5000
  - name: kafka-consume
    protocol: kafka
    kafka:
      connection: kafka-main
      action: consume
      topic: load
      group: g1
      start: earliest
      max_records: 2
      min_records: 1
      expect: {body_contains: ok}
      extract: {meta: {header: X-Kafka-Topic}}
      continue_on_error: true
transactions:
  - name: browse
    weight: 3
    wait_ms: {min_ms: 10, max_ms: 20}
    steps:
      - endpoint: login
      - endpoint: ws-ping
      - sleep: {min_ms: 5, max_ms: 10}
      - set: {name: x, value: "1"}
  - name: checkout
    weight: 1
    continue_on_error: true
    steps:
      - endpoint: db-query
      - endpoint: db-exec
      - endpoint: ck-count
      - endpoint: kafka-produce
      - endpoint: kafka-consume
`

func mustParseV2(t *testing.T, src string) *Scenario {
	t.Helper()
	scn, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return scn
}

func TestParseV2Full(t *testing.T) {
	scn := mustParseV2(t, v2FullYAML)
	if scn.Name != "v2-full" || scn.Timeout != 5*time.Second || scn.BaseURL == nil {
		t.Fatalf("scenario header: %+v", scn)
	}
	if !scn.RequiresBaseURL {
		t.Fatal("http endpoint should require base URL")
	}
	if got := scn.Summary; got.Connections != 3 || got.Endpoints != 7 || got.Requests != 7 || got.Transactions != 2 || got.Flows != 2 || got.Tasks != 2 {
		t.Fatalf("summary = %+v", got)
	}
	if len(scn.Connections) != 3 {
		t.Fatalf("connections = %d", len(scn.Connections))
	}
	if len(scn.Flows) != 2 {
		t.Fatalf("flows = %d", len(scn.Flows))
	}
	if scn.Flows[0].Name != "browse" || scn.Flows[0].Weight != 3 || scn.Flows[0].Wait.Min != 10*time.Millisecond {
		t.Fatalf("flow[0] = %+v", scn.Flows[0])
	}
	tx, ok := scn.Flows[0].Steps[0].(*TransactionStep)
	if !ok || tx.Name != "browse" || len(tx.Steps) != 4 {
		t.Fatalf("browse tx = %#v", scn.Flows[0].Steps[0])
	}
	if _, ok := tx.Steps[0].(*RequestStep); !ok {
		t.Fatalf("step 0 = %T", tx.Steps[0])
	}
	if ws, ok := tx.Steps[1].(*ProtocolStep); !ok || ws.Kind != exec.ProtocolWebSocket {
		t.Fatalf("step 1 = %#v", tx.Steps[1])
	} else if ws.WebSocket.SendType != "binary" || !ws.WebSocket.Reuse || !ws.WebSocket.ExpectReply || ws.Timeout != 4*time.Second {
		t.Fatalf("ws step = %+v", ws.WebSocket)
	}
	if _, ok := tx.Steps[2].(*SleepStep); !ok {
		t.Fatalf("step 2 = %T", tx.Steps[2])
	}
	if _, ok := tx.Steps[3].(*SetStep); !ok {
		t.Fatalf("step 3 = %T", tx.Steps[3])
	}
	tx2, ok := scn.Flows[1].Steps[0].(*TransactionStep)
	if !ok || !tx2.ContinueOnError {
		t.Fatalf("checkout tx = %#v", scn.Flows[1].Steps[0])
	}
	if db, ok := tx2.Steps[0].(*ProtocolStep); !ok || db.Kind != exec.ProtocolMySQL || db.SQL.Mode != "query" || db.SQL.MaxRows != 50 || len(db.SQL.Args) != 1 {
		t.Fatalf("mysql step = %#v", tx2.Steps[0])
	}
	if execStep, ok := tx2.Steps[1].(*ProtocolStep); !ok || execStep.SQL.Mode != "exec" || execStep.SQL.MaxRows != 100 {
		t.Fatalf("mysql exec step = %#v", tx2.Steps[1])
	}
	if ck, ok := tx2.Steps[2].(*ProtocolStep); !ok || ck.Kind != exec.ProtocolClickHouse || len(ck.Extractors) != 1 {
		t.Fatalf("ck step = %#v", tx2.Steps[2])
	}
	if kp, ok := tx2.Steps[3].(*ProtocolStep); !ok || kp.Kafka.Action != "produce" {
		t.Fatalf("kafka produce = %#v", tx2.Steps[3])
	}
	if kc, ok := tx2.Steps[4].(*ProtocolStep); !ok || kc.Kafka.Action != "consume" || kc.Kafka.Group != "g1" || kc.Kafka.Start != "earliest" || kc.Kafka.MaxRecords != 2 || kc.Kafka.MinRecords != 1 {
		t.Fatalf("kafka consume = %#v", tx2.Steps[4])
	}
}

func TestResolveV2Connections(t *testing.T) {
	t.Setenv("DB_HOST", "10.0.0.9")
	t.Setenv("DB_PASSWORD", "db-secret")
	t.Setenv("KAFKA_PASSWORD", "kafka-secret")
	scn := mustParseV2(t, v2FullYAML)
	conns, err := scn.ResolveConnections(nil)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(conns) != 3 {
		t.Fatalf("conns = %d", len(conns))
	}
	m := conns["mysql-main"].MySQL
	if m == nil || m.Host != "10.0.0.9" || m.Password != "db-secret" || m.Port != 3306 || m.TLS != "skip-verify" || m.MaxOpen != 16 || m.Params["charset"] != "utf8mb4" {
		t.Fatalf("mysql = %+v", m)
	}
	ck := conns["ck-main"].ClickHouse
	if ck == nil || ck.BaseURL != "http://127.0.0.1:8123" || !ck.TLSSkipVerify || ck.Headers["X-Custom"] != "v" || ck.Params["max_threads"] != "2" {
		t.Fatalf("ck = %+v", ck)
	}
	k := conns["kafka-main"].Kafka
	if k == nil || len(k.Brokers) != 2 || k.ClientID != "gt" || k.Acks != "1" || k.SASL == nil || k.SASL.Password != "kafka-secret" || !k.TLSSkipVerify {
		t.Fatalf("kafka = %+v", k)
	}
}

func TestV2RelativeHTTPDetection(t *testing.T) {
	base := `version: 2
name: abs
connections: []
endpoints:
  - name: e
    protocol: http
    http:
      path: "https://example.test/x"
transactions:
  - name: t
    steps: [{endpoint: e}]
`
	scn := mustParseV2(t, base)
	if scn.RequiresBaseURL {
		t.Fatal("absolute path should not require base URL")
	}
	scn2 := mustParseV2(t, strings.Replace(base, "https://example.test/x", "/relative", 1))
	if !scn2.RequiresBaseURL {
		t.Fatal("relative path should require base URL")
	}
}

func TestV2UnusedWarnings(t *testing.T) {
	src := `version: 2
name: unused
connections:
  - {name: c, kind: kafka, kafka: {brokers: ["127.0.0.1:9092"]}}
endpoints:
  - {name: e, protocol: http, http: {path: "/x"}}
  - {name: unused-ep, protocol: http, http: {path: "/y"}}
transactions:
  - {name: t, steps: [{endpoint: e}]}
`
	scn := mustParseV2(t, src)
	joined := strings.Join(scn.Warnings, "\n")
	if !strings.Contains(joined, "connection \"c\"") || !strings.Contains(joined, "endpoint \"unused-ep\"") {
		t.Fatalf("warnings = %v", scn.Warnings)
	}
}
