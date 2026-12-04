package scenario

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"crestload/internal/exec"
)

func TestCompileGRPCConnectionEdgeCases(t *testing.T) {
	manyFiles := make([]string, 51)
	for i := range manyFiles {
		manyFiles[i] = "a.proto"
	}
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"too many proto files", "version: 2\nconnections: [{name: c, kind: grpc, grpc: {target: h, proto_files: [" + strings.Join(manyFiles, ",") + "]}}]\n", "limited to 50"},
		{"empty proto file", "version: 2\nconnections: [{name: c, kind: grpc, grpc: {target: h, proto_files: [\"\"]}}]\n", "proto_files[0] is empty"},
		{"empty import", "version: 2\nconnections: [{name: c, kind: grpc, grpc: {target: h, proto_imports: [\"\"]}}]\n", "proto_imports[0] is empty"},
		{"bad dial timeout", "version: 2\nconnections: [{name: c, kind: grpc, grpc: {target: h, dial_timeout_ms: 999999}}]\n", "dial_timeout_ms"},
		{"non env target", "version: 2\nconnections: [{name: c, kind: grpc, grpc: {target: \"{{vu.id}}\"}}]\n", "only {{env.X}}"},
		{"long target", "version: 2\nconnections: [{name: c, kind: grpc, grpc: {target: \"" + strings.Repeat("x", 8200) + "\"}}]\n", "too long"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.src))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCompileGRPCEndpointEdgeCases(t *testing.T) {
	base := `version: 2
connections:
  - name: api
    kind: grpc
    grpc: {target: "127.0.0.1:1"}
  - name: db
    kind: mysql
    mysql: {host: h, user: u, database: d}
endpoints:
  - name: e
    protocol: grpc
    grpc: {connection: api, method: /a.S/M, %s}
transactions:
  - name: t
    steps: [{endpoint: e}]
`
	cases := []struct{ field, want string }{
		{"body: \"{{bad\"", "body"},
		{"metadata: {\"\": v}", "invalid grpc metadata name"},
		{"metadata: {x: \"" + strings.Repeat("y", 20000) + "\"}", "too long"},
	}
	for _, tc := range cases {
		src := fmt.Sprintf(base, tc.field)
		if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("field %q err = %v, want %q", tc.field, err, tc.want)
		}
	}
	wrongKind := strings.Replace(base, "connection: api", "connection: db", 1)
	wrongKind = fmt.Sprintf(wrongKind, "")
	if _, err := Parse([]byte(wrongKind)); err == nil || !strings.Contains(err.Error(), "requires a grpc connection") {
		t.Fatalf("wrong kind err = %v", err)
	}
}

func TestResolveGRPCConnections(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: api
    kind: grpc
    grpc:
      target: "{{env.GRPC_TARGET}}"
      authority: "{{env.GRPC_AUTHORITY}}"
      reflection: true
endpoints:
  - name: e
    protocol: grpc
    grpc: {connection: api, method: /a.S/M}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	conns, err := scn.ResolveConnections(func(key string) string {
		switch key {
		case "GRPC_TARGET":
			return "127.0.0.1:50051"
		case "GRPC_AUTHORITY":
			return "auth.test"
		default:
			return ""
		}
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	conn := conns["api"]
	if conn.GRPC == nil || conn.GRPC.Target != "127.0.0.1:50051" || conn.GRPC.Authority != "auth.test" {
		t.Fatalf("resolved = %+v", conn)
	}
	if _, err := scn.ResolveConnections(nil); err == nil {
		t.Fatal("missing env accepted")
	}
	if _, err := resolveGRPCConnection(exec.Connection{Name: "x"}, &ConnectionDef{Name: "x", Kind: exec.ProtocolGRPC}, nil); err == nil {
		t.Fatal("missing config accepted")
	}
	badAuthority := &ConnectionDef{Name: "x", Kind: exec.ProtocolGRPC, GRPC: &GRPCConnectionDef{
		Target: mustTemplate(t, "127.0.0.1:1"), Authority: mustTemplate(t, "{{env.NOPE}}"),
	}}
	if _, err := resolveGRPCConnection(exec.Connection{Name: "x"}, badAuthority, func(field string, tpl *Template) (string, error) {
		if tpl == nil {
			return "", nil
		}
		if field == "grpc.target" {
			return "127.0.0.1:1", nil
		}
		return "", fmt.Errorf("%s: %w", field, errRenderFailure)
	}); err == nil {
		t.Fatal("authority render error accepted")
	}
	targetErr := &ConnectionDef{Name: "x", Kind: exec.ProtocolGRPC, GRPC: &GRPCConnectionDef{Target: mustTemplate(t, "{{env.NOPE}}")}}
	if _, err := resolveGRPCConnection(exec.Connection{Name: "x"}, targetErr, func(string, *Template) (string, error) {
		return "", errRenderFailure
	}); err == nil {
		t.Fatal("target render error accepted")
	}
}

var errRenderFailure = errors.New("render failed")
