package scenario

import (
	"strings"
	"testing"

	"crestload/internal/exec"
)

func parseGRPC(t *testing.T, src string) *Scenario {
	t.Helper()
	scn, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return scn
}

func TestCompileGRPCScenario(t *testing.T) {
	scn := parseGRPC(t, `version: 2
name: grpc
connections:
  - name: api
    kind: grpc
    grpc:
      target: "{{env.GRPC_TARGET}}"
      authority: api.internal
      tls: true
      tls_skip_verify: true
      reflection: true
      dial_timeout_ms: 2000
endpoints:
  - name: check
    protocol: grpc
    grpc:
      connection: api
      method: grpc.health.v1.Health/Check
      body: '{"service": ""}'
      metadata: {x-tenant: "acme"}
transactions:
  - name: t
    steps: [{endpoint: check}]
`)
	if len(scn.Connections) != 1 {
		t.Fatalf("connections = %+v", scn.Connections)
	}
	conn := scn.Connections[0]
	if conn.Kind != exec.ProtocolGRPC || conn.GRPC == nil || !conn.GRPC.TLS || !conn.GRPC.TLSSkipVerify || !conn.GRPC.Reflection {
		t.Fatalf("connection = %+v", conn)
	}
	step := scn.Flows[0].Steps[0].(*TransactionStep).Steps[0].(*ProtocolStep)
	if step.Kind != exec.ProtocolGRPC || step.GRPC == nil {
		t.Fatalf("step = %+v", step)
	}
	if step.GRPC.Method != "/grpc.health.v1.Health/Check" || step.GRPC.Body == nil || step.GRPC.Metadata["x-tenant"] == nil {
		t.Fatalf("grpc step = %+v", step.GRPC)
	}
}

func TestCompileGRPCProtoFiles(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: api
    kind: grpc
    grpc:
      target: "127.0.0.1:50051"
      proto_files: [health.proto]
      proto_imports: [protos]
endpoints:
  - name: check
    protocol: grpc
    grpc: {connection: api, method: /grpc.health.v1.Health/Check}
transactions:
  - name: t
    steps: [{endpoint: check}]
`)
	conn := scn.Connections[0]
	if conn.GRPC.Reflection {
		t.Fatal("reflection should be off when proto_files are set")
	}
	if len(conn.GRPC.ProtoFiles) != 1 || len(conn.GRPC.ProtoImports) != 1 {
		t.Fatalf("proto config = %+v", conn.GRPC)
	}
	if conn.GRPC.DialTimeout <= 0 {
		t.Fatalf("dial timeout = %v", conn.GRPC.DialTimeout)
	}
}

func TestCompileGRPCErrors(t *testing.T) {
	base := `version: 2
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:50051"}
endpoints:
  - name: check
    protocol: grpc
    grpc: {connection: api, method: /grpc.health.v1.Health/Check}
transactions:
  - name: t
    steps: [{endpoint: check}]
`
	if _, err := Parse([]byte(base)); err != nil {
		t.Fatalf("base scenario: %v", err)
	}
	cases := []struct {
		src  string
		want string
	}{
		{strings.Replace(base, `target: "127.0.0.1:50051"`, `target: ""`, 1), "requires target"},
		{strings.Replace(base, `grpc: {target: "127.0.0.1:50051"}`, `grpc: {target: "127.0.0.1:50051", proto_files: [""]}`, 1), "proto_files[0]"},
		{strings.Replace(base, `grpc: {target: "127.0.0.1:50051"}`, `grpc: {target: "127.0.0.1:50051", proto_imports: [""]}`, 1), "proto_imports[0]"},
		{strings.Replace(base, `grpc: {target: "127.0.0.1:50051"}`, `grpc: {target: "127.0.0.1:50051", dial_timeout_ms: 5}`, 1), "dial_timeout_ms"},
	}
	for i, tc := range cases {
		_, err := Parse([]byte(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
	methodCases := []struct{ method, want string }{
		{"", "method is required"},
		{"/only", "must be /package.Service/Method"},
		{"/a/b/c", "must be /package.Service/Method"},
		{"/" + strings.Repeat("x", 300) + "/M", "too long"},
	}
	for i, tc := range methodCases {
		src := strings.Replace(base, `method: /grpc.health.v1.Health/Check`, "method: \""+tc.method+"\"", 1)
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("method case %d err = %v, want %q", i, err, tc.want)
		}
	}
	unknown := strings.Replace(base, `connection: api`, `connection: nope`, 1)
	if _, err := Parse([]byte(unknown)); err == nil || !strings.Contains(err.Error(), "unknown connection") {
		t.Fatalf("unknown connection err = %v", err)
	}
}

func TestCompileGRPCBlockValidations(t *testing.T) {
	missingBlock := `version: 2
connections:
  - name: api
    kind: grpc
    mysql: {host: h, user: u, database: d}
endpoints:
  - name: check
    protocol: grpc
    grpc: {connection: api, method: /a.S/M}
transactions:
  - name: t
    steps: [{endpoint: check}]
`
	if _, err := Parse([]byte(missingBlock)); err == nil || !strings.Contains(err.Error(), "grpc block is missing") {
		t.Fatalf("missing connection block err = %v", err)
	}
	missingEndpoint := `version: 2
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:1"}
endpoints:
  - name: check
    protocol: grpc
    http: {path: /}
transactions:
  - name: t
    steps: [{endpoint: check}]
`
	if _, err := Parse([]byte(missingEndpoint)); err == nil || !strings.Contains(err.Error(), "grpc block is missing") {
		t.Fatalf("missing endpoint block err = %v", err)
	}
	statusAssert := `version: 2
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:1"}
endpoints:
  - name: check
    protocol: grpc
    grpc: {connection: api, method: /a.S/M, expect: {status: [0]}}
transactions:
  - name: t
    steps: [{endpoint: check}]
`
	if _, err := Parse([]byte(statusAssert)); err == nil || !strings.Contains(err.Error(), "status") {
		t.Fatalf("grpc status assertion err = %v", err)
	}
}
