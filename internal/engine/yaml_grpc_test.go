package engine

import (
	"context"
	"errors"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestYAMLProtocolGRPC(t *testing.T) {
	scn := parseV2(t, `version: 2
name: grpc
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:50051", reflection: true}
endpoints:
  - name: check
    protocol: grpc
    grpc:
      connection: api
      method: /grpc.health.v1.Health/Check
      body: '{"service": "{{vu.id}}"}'
      metadata: {x-vu: "{{vu.id}}"}
      expect: {body_contains: SERVING}
      timeout_ms: 2000
transactions:
  - name: t
    steps: [{endpoint: check}]
`)
	host := newProtoStubHost()
	host.vuID = 3
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	if len(host.protocolReqs) != 1 {
		t.Fatalf("requests = %d", len(host.protocolReqs))
	}
	req := host.protocolReqs[0]
	if req.Kind != exec.ProtocolGRPC || req.GRPC == nil {
		t.Fatalf("req = %+v", req)
	}
	if req.GRPC.Method != "/grpc.health.v1.Health/Check" || string(req.GRPC.Body) != `{"service": "3"}` || req.GRPC.Metadata["x-vu"] != "3" {
		t.Fatalf("grpc op = %+v", req.GRPC)
	}
	if !req.Capture || req.Check == nil {
		t.Fatalf("capture/check = %+v", req)
	}
	if err := req.Check(&exec.HTTPResponse{Body: []byte(`{"status":"SERVING"}`)}); err != nil {
		t.Fatalf("check: %v", err)
	}
	host.doFn = func(*exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, ErrorClass: "grpc_internal", Err: errProtocol}
	}
	if outcome, err := ex.execProtocol(context.Background(), scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)); err == nil || outcome != model.OutcomeTargetError {
		t.Fatalf("error outcome = %v err=%v", outcome, err)
	}
}

var errProtocol = errors.New("grpc failed")

func TestBuildGRPCMissingDefinition(t *testing.T) {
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
	step := &scenario.ProtocolStep{Name: "grpc", Kind: exec.ProtocolGRPC}
	if _, err := ex.execProtocol(context.Background(), step); err == nil || !containsText(err.Error(), "missing grpc definition") {
		t.Fatalf("missing definition err = %v", err)
	}
}

func TestBuildGRPCTemplateErrors(t *testing.T) {
	scn := parseV2(t, `version: 2
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:1"}
endpoints:
  - name: e
    protocol: grpc
    grpc:
      connection: api
      method: /a.S/M
      body: "{{missing.value}}"
      metadata: {x: "{{missing.value}}"}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	host := newProtoStubHost()
	ex := newCovExecutor(t, scn, host)
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if _, err := ex.execProtocol(context.Background(), step); err == nil {
		t.Fatal("template error accepted")
	}
}

func TestBuildGRPCMetadataError(t *testing.T) {
	scn := parseV2(t, `version: 2
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:1"}
endpoints:
  - name: e
    protocol: grpc
    grpc:
      connection: api
      method: /a.S/M
      metadata: {x: "{{missing.value}}"}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	ex := newCovExecutor(t, scn, newProtoStubHost())
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if _, err := ex.execProtocol(context.Background(), step); err == nil {
		t.Fatal("metadata template error accepted")
	}
}

func containsText(haystack, needle string) bool {
	return len(needle) == 0 || len(haystack) >= len(needle) && indexText(haystack, needle) >= 0
}

func indexText(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
