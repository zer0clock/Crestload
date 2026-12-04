package proto

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"

	"crestload/internal/exec"
	"crestload/internal/model"
)

type grpcTestServer struct {
	server *grpc.Server
	lis    *bufListener
}

func startGRPCServer(t *testing.T, withReflection bool) *grpcTestServer {
	t.Helper()
	lis := newBufListener(t)
	server := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		return handler(ctx, req)
	}))
	healthpb.RegisterHealthServer(server, health.NewServer())
	if withReflection {
		reflection.Register(server)
	}
	go func() { _ = server.Serve(lis.listener) }()
	t.Cleanup(server.Stop)
	return &grpcTestServer{server: server, lis: lis}
}

// bufListener wires grpc.WithContextDialer to an in-memory listener.
type bufListener struct {
	listener net.Listener
}

func newBufListener(t *testing.T) *bufListener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	return &bufListener{listener: listener}
}

func grpcTestRuntime(t *testing.T, cfg exec.GRPCConfig) (*Runtime, *VU) {
	t.Helper()
	oldOptions := grpcExtraDialOptions
	grpcExtraDialOptions = []grpc.DialOption{
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "tcp", address)
		}),
	}
	t.Cleanup(func() { grpcExtraDialOptions = oldOptions })
	rt, err := NewRuntime("grpc-run", map[string]exec.Connection{
		"health": {Name: "health", Kind: exec.ProtocolGRPC, GRPC: &cfg},
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, rt.NewVU(1)
}

func healthRequest(vu *VU) *exec.HTTPResponse {
	return vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Name: "check", Connection: "health",
		GRPC: &exec.GRPCRequest{Method: "/grpc.health.v1.Health/Check", Body: []byte(`{"service":""}`)},
	})
}

func TestGRPCReflectionUnary(t *testing.T) {
	server := startGRPCServer(t, true)
	rt, vu := grpcTestRuntime(t, exec.GRPCConfig{Target: server.lis.listener.Addr().String(), Reflection: true})
	resp := healthRequest(vu)
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	if !strings.Contains(string(resp.Body), "SERVING") {
		t.Fatalf("body = %s", resp.Body)
	}
	if resp.BytesIn == 0 || resp.Elapsed <= 0 {
		t.Fatalf("metrics = %+v", resp)
	}
	rt.Close()
	rt.Close()
}

func TestGRPCProtoFilesAndMetadata(t *testing.T) {
	server := startGRPCServer(t, false)
	dir := t.TempDir()
	protoPath := filepath.Join(dir, "health.proto")
	protoSource := `syntax = "proto3";
package grpc.health.v1;
message HealthCheckRequest { string service = 1; }
message HealthCheckResponse {
  enum ServingStatus { UNKNOWN = 0; SERVING = 1; }
  ServingStatus status = 1;
}
service Health { rpc Check(HealthCheckRequest) returns (HealthCheckResponse); }
`
	if err := os.WriteFile(protoPath, []byte(protoSource), 0o600); err != nil {
		t.Fatalf("write proto: %v", err)
	}
	_, vu := grpcTestRuntime(t, exec.GRPCConfig{
		Target:     server.lis.listener.Addr().String(),
		ProtoFiles: []string{protoPath}, ProtoImports: []string{dir},
	})
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Name: "check", Connection: "health",
		GRPC: &exec.GRPCRequest{
			Method: "/grpc.health.v1.Health/Check", Body: []byte(`{"service":""}`),
			Metadata: map[string]string{"x-tenant": "acme"},
		},
	})
	if resp.Outcome != model.OutcomeSuccess || !strings.Contains(string(resp.Body), "SERVING") {
		t.Fatalf("response = %+v body=%s", resp, string(resp.Body))
	}
}

func TestGRPCStatusAndDescriptorErrors(t *testing.T) {
	server := startGRPCServer(t, true)
	_, vu := grpcTestRuntime(t, exec.GRPCConfig{Target: server.lis.listener.Addr().String(), Reflection: true})
	notFound := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "health",
		GRPC: &exec.GRPCRequest{Method: "/grpc.health.v1.Health/Check", Body: []byte(`{"service":"nope"}`)},
	})
	if notFound.Outcome != model.OutcomeTargetError || notFound.ErrorClass != "grpc_not_found" {
		t.Fatalf("not found response = %+v", notFound)
	}
	badMethod := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "health",
		GRPC: &exec.GRPCRequest{Method: "/missing.Service/Method"},
	})
	if badMethod.Outcome != model.OutcomeGeneratorError || badMethod.ErrorClass != "grpc_descriptor" {
		t.Fatalf("missing method response = %+v", badMethod)
	}
	badBody := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "health",
		GRPC: &exec.GRPCRequest{Method: "/grpc.health.v1.Health/Check", Body: []byte("{bad json")},
	})
	if badBody.Outcome != model.OutcomeGeneratorError || badBody.ErrorClass != "grpc_request" {
		t.Fatalf("bad body response = %+v", badBody)
	}
	noOp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolGRPC, Connection: "health"})
	if noOp.ErrorClass != "protocol_request" {
		t.Fatalf("nil grpc request = %+v", noOp)
	}
	unknown := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "missing", GRPC: &exec.GRPCRequest{Method: "/x.Y/Z"},
	})
	if unknown.ErrorClass != "protocol_connection" {
		t.Fatalf("unknown connection = %+v", unknown)
	}
	deadline, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	timeout := vu.Do(deadline, &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "health",
		GRPC: &exec.GRPCRequest{Method: "/grpc.health.v1.Health/Check"},
	})
	if timeout.Outcome != model.OutcomeTargetError || timeout.ErrorClass != "grpc_timeout" {
		t.Fatalf("timeout response = %+v", timeout)
	}
}

func TestGRPCReflectionUnavailable(t *testing.T) {
	server := startGRPCServer(t, false)
	_, vu := grpcTestRuntime(t, exec.GRPCConfig{Target: server.lis.listener.Addr().String(), Reflection: true})
	resp := healthRequest(vu)
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "grpc_descriptor" {
		t.Fatalf("no reflection response = %+v", resp)
	}
}

func TestGRPCProtoCompileError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.proto")
	if err := os.WriteFile(bad, []byte("not a proto"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, vu := grpcTestRuntime(t, exec.GRPCConfig{Target: "127.0.0.1:1", ProtoFiles: []string{bad}})
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "health", GRPC: &exec.GRPCRequest{Method: "/x.Y/Z"},
	})
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "grpc_descriptor" {
		t.Fatalf("compile error response = %+v", resp)
	}
}

func TestGRPCNewClientValidation(t *testing.T) {
	if _, err := newGRPCClient(exec.GRPCConfig{}); err == nil {
		t.Fatal("empty target accepted")
	}
	client, err := newGRPCClient(exec.GRPCConfig{Target: "127.0.0.1:1", TLS: true, TLSSkipVerify: true, Authority: "auth.test", DialTimeout: time.Second})
	if err != nil {
		t.Fatalf("tls client: %v", err)
	}
	client.close()
	var nilClient *grpcClient
	nilClient.close()
	if _, err := findMethod(nil, "/x.Y/Z"); err == nil {
		t.Fatal("nil registry lookup should fail")
	}
	files, err := compileProtoFiles(context.Background(), exec.GRPCConfig{ProtoFiles: []string{"missing.proto"}})
	if err == nil || files != nil {
		t.Fatalf("missing proto = %v %v", files, err)
	}
}

func TestMetadataHeader(t *testing.T) {
	if got := metadataHeader(nil); got != nil {
		t.Fatalf("nil metadata = %v", got)
	}
	header := metadataHeader(metadata.MD{"b": {"2"}, "a": {"1", "3"}})
	if header.Get("a") != "1,3" || header.Get("b") != "2" {
		t.Fatalf("header = %v", header)
	}
	if header := metadataHeader(metadata.MD{"empty": {}}); header != nil {
		t.Fatalf("empty values header = %v", header)
	}
}
