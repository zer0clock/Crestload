package engine

import (
	"context"
	"strings"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestYAMLProtocolPostgres(t *testing.T) {
	scn := parseV2(t, `version: 2
name: pg
connections:
  - name: pg
    kind: postgres
    postgres: {host: h, user: u, password: p, database: d}
endpoints:
  - name: q
    protocol: postgres
    postgres:
      connection: pg
      mode: exec
      sql: "INSERT INTO t VALUES ($1)"
      args: ["{{vu.id}}"]
      timeout_ms: 1500
transactions:
  - name: t
    steps: [{endpoint: q}]
`)
	host := newProtoStubHost()
	host.vuID = 4
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	if len(host.protocolReqs) != 1 {
		t.Fatalf("requests = %d", len(host.protocolReqs))
	}
	req := host.protocolReqs[0]
	if req.Kind != exec.ProtocolPostgres || req.SQL == nil {
		t.Fatalf("req = %+v", req)
	}
	if req.SQL.Mode != "exec" || len(req.SQL.Args) != 1 || req.SQL.Args[0] != "4" || req.Timeout <= 0 {
		t.Fatalf("sql op = %+v timeout=%v", req.SQL, req.Timeout)
	}
}

func TestYAMLProtocolRedis(t *testing.T) {
	scn := parseV2(t, `version: 2
name: redis
connections:
  - name: cache
    kind: redis
    redis: {addr: "127.0.0.1:6379"}
endpoints:
  - name: get
    protocol: redis
    redis:
      connection: cache
      command: get
      args: ["user:{{vu.id}}", "field"]
      expect: {body_contains: hello}
transactions:
  - name: t
    steps: [{endpoint: get}]
`)
	host := newProtoStubHost()
	host.vuID = 2
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	req := host.protocolReqs[0]
	if req.Kind != exec.ProtocolRedis || req.Redis == nil || req.Redis.Command != "GET" {
		t.Fatalf("req = %+v", req)
	}
	if len(req.Redis.Args) != 2 || req.Redis.Args[0] != "user:2" || req.Redis.Args[1] != "field" {
		t.Fatalf("redis args = %+v", req.Redis.Args)
	}
	if !req.Capture || req.Check == nil {
		t.Fatalf("capture = %+v", req)
	}
	if err := req.Check(&exec.HTTPResponse{Body: []byte(`"hello"`)}); err != nil {
		t.Fatalf("check: %v", err)
	}
	host.doFn = func(*exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, ErrorClass: "redis_err"}
	}
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if outcome, err := ex.execProtocol(context.Background(), step); err == nil || outcome != model.OutcomeTargetError {
		t.Fatalf("error outcome = %v err=%v", outcome, err)
	}
}

func TestBuildRedisErrors(t *testing.T) {
	host := newProtoStubHost()
	ex := newCovExecutor(t, parseV2(t, `version: 2
endpoints:
  - name: e
    protocol: http
    http: {path: /}
transactions:
  - name: t
    steps: [{endpoint: e}]
`), host)
	step := &scenario.ProtocolStep{Name: "redis", Kind: exec.ProtocolRedis}
	if _, err := ex.execProtocol(context.Background(), step); err == nil || !strings.Contains(err.Error(), "missing redis definition") {
		t.Fatalf("missing definition err = %v", err)
	}
	badArgs := &scenario.ProtocolStep{Name: "redis", Kind: exec.ProtocolRedis, Redis: &scenario.RedisStep{
		Command: "GET", Args: []*scenario.Template{failingTemplate(t)},
	}}
	if _, err := ex.execProtocol(context.Background(), badArgs); err == nil {
		t.Fatal("template error accepted")
	}
}

func failingTemplate(t *testing.T) *scenario.Template {
	t.Helper()
	template, err := scenario.CompileTemplate("{{missing.value}}")
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	return template
}
