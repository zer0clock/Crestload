package proto

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func toMessage(t *testing.T) *dynamicpb.Message {
	t.Helper()
	desc := healthpb.File_grpc_health_v1_health_proto.Services().Get(0).Methods().Get(0).Input()
	return dynamicpb.NewMessage(desc)
}

func healthRegistry(t *testing.T) *protoregistry.Files {
	t.Helper()
	set := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		protodesc.ToFileDescriptorProto(healthpb.File_grpc_health_v1_health_proto),
	}}
	files, err := protodesc.NewFiles(set)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	return files
}

func TestFindMethodVariants(t *testing.T) {
	files := healthRegistry(t)
	if _, err := findMethod(files, "/grpc.health.v1.Health/Check"); err != nil {
		t.Fatalf("valid method: %v", err)
	}
	if _, err := findMethod(files, "/grpc.health.v1.HealthCheckRequest/Foo"); err == nil {
		t.Fatal("message symbol accepted as service")
	}
	if _, err := findMethod(files, "/grpc.health.v1.Health/Missing"); err == nil {
		t.Fatal("missing method accepted")
	}
	if _, err := findMethod(files, "/grpc.health.v1.HealthCheckRequest"); err == nil {
		t.Fatal("message symbol accepted as service")
	}
	if _, err := findMethod(files, "grpc.health.v1.Health/Check"); err != nil {
		t.Fatalf("method without leading slash: %v", err)
	}
	for _, method := range []string{"", "/", "//", "/svc/"} {
		if _, err := findMethod(files, method); err == nil {
			t.Fatalf("invalid method %q accepted", method)
		}
	}
	if _, err := findMethod(&protoregistry.Files{}, "/a.S/M"); err == nil {
		t.Fatal("empty registry accepted")
	}
}

func makeConn(name string, cfg exec.GRPCConfig) exec.Connection {
	return exec.Connection{Name: name, Kind: exec.ProtocolGRPC, GRPC: &cfg}
}

func TestGRPCClientLookupBranches(t *testing.T) {
	rt, err := NewRuntime("run", nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	if _, err := rt.grpcClient(exec.Connection{Name: "bad"}); err == nil {
		t.Fatal("non-grpc connection accepted")
	}
	emptyTarget := makeConn("empty", exec.GRPCConfig{})
	rt.conns["empty"] = emptyTarget
	if _, err := rt.grpcClient(emptyTarget); err == nil {
		t.Fatal("empty target accepted")
	}
	valid := makeConn("valid", exec.GRPCConfig{Target: "127.0.0.1:1", Reflection: true})
	rt.conns["valid"] = valid
	first, err := rt.grpcClient(valid)
	if err != nil {
		t.Fatalf("first client: %v", err)
	}
	second, err := rt.grpcClient(valid)
	if err != nil || first != second {
		t.Fatalf("client cached = %v %v", first == second, err)
	}
	rt.Close()
	if _, err := rt.grpcClient(valid); err == nil {
		t.Fatal("closed runtime accepted")
	}
}

func TestFetchReflectionStreamError(t *testing.T) {
	old := openReflectionStream
	openReflectionStream = func(context.Context, *grpc.ClientConn) (reflectionStream, error) {
		return nil, errors.New("stream boom")
	}
	defer func() { openReflectionStream = old }()
	if _, err := fetchReflectionFiles(context.Background(), nil); err == nil {
		t.Fatal("stream error ignored")
	}
}

func TestProtoRegistryError(t *testing.T) {
	dir := t.TempDir()
	writeProto(t, dir, "a.proto", "syntax=\"proto3\"; package a; message A { string x = 1; }")
	old := newProtoRegistry
	newProtoRegistry = func(*descriptorpb.FileDescriptorSet) (*protoregistry.Files, error) {
		return nil, errors.New("registry boom")
	}
	defer func() { newProtoRegistry = old }()
	_, err := compileProtoFiles(context.Background(), exec.GRPCConfig{ProtoFiles: []string{filepath.Join(dir, "a.proto")}, ProtoImports: []string{dir}})
	if err == nil {
		t.Fatal("registry error ignored")
	}
}

func TestCompileProtoImportsSharedDependency(t *testing.T) {
	dir := t.TempDir()
	writeProto(t, dir, "common.proto", "syntax=\"proto3\"; package common; message C { string x = 1; }")
	writeProto(t, dir, "a.proto", "syntax=\"proto3\"; package a; import \"common.proto\"; message A { common.C c = 1; }")
	writeProto(t, dir, "b.proto", "syntax=\"proto3\"; package b; import \"common.proto\"; message B { common.C c = 1; }")
	files, err := compileProtoFiles(context.Background(), exec.GRPCConfig{
		ProtoFiles: []string{filepath.Join(dir, "a.proto"), filepath.Join(dir, "b.proto")}, ProtoImports: []string{dir},
	})
	if err != nil {
		t.Fatalf("compile imports: %v", err)
	}
	if _, err := findMethod(files, "/a.A/x"); err == nil {
		t.Fatal("message package accepted as service")
	}
}

func writeProto(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestDoGRPCRenderError(t *testing.T) {
	server := startGRPCServer(t, true)
	old := renderGRPCResponseHook
	renderGRPCResponseHook = func(*dynamicpb.Message) ([]byte, error) { return nil, errors.New("render boom") }
	defer func() { renderGRPCResponseHook = old }()
	_, vu := grpcTestRuntime(t, exec.GRPCConfig{Target: server.lis.listener.Addr().String(), Reflection: true})
	resp := healthRequest(vu)
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "grpc_response" {
		t.Fatalf("render error response = %+v", resp)
	}
}

func TestDoUnsupportedProtocolKind(t *testing.T) {
	rt, err := NewRuntime("run", nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKind("pigeon")})
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "protocol_kind" {
		t.Fatalf("unsupported kind response = %+v", resp)
	}
}

func TestDoGRPCClientError(t *testing.T) {
	rt, err := NewRuntime("run", nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	rt.conns["broken"] = exec.Connection{Name: "broken", Kind: exec.ProtocolGRPC}
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "broken", GRPC: &exec.GRPCRequest{Method: "/a.S/M"},
	})
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "protocol_connection" {
		t.Fatalf("client error response = %+v", resp)
	}
}

func TestNewGRPCClientDialError(t *testing.T) {
	old := grpcNewClient
	grpcNewClient = func(string, ...grpc.DialOption) (*grpc.ClientConn, error) {
		return nil, errors.New("dial boom")
	}
	defer func() { grpcNewClient = old }()
	if _, err := newGRPCClient(exec.GRPCConfig{Target: "127.0.0.1:1"}); err == nil {
		t.Fatal("dial error ignored")
	}
}

func TestRenderGRPCResponseError(t *testing.T) {
	message := toMessage(t)
	field := message.Descriptor().Fields().ByName("service")
	message.Set(field, protoreflect.ValueOfString(string([]byte{0xff})))
	if _, err := renderGRPCResponse(message); err == nil {
		t.Fatal("invalid UTF-8 response marshaled")
	}
	if _, err := renderGRPCResponse(dynamicpb.NewMessage(message.Descriptor())); err != nil {
		t.Fatalf("empty response: %v", err)
	}
}

func TestCamelToSnake(t *testing.T) {
	cases := map[string]string{
		"OK": "o_k", "NotFound": "not_found", "InvalidArgument": "invalid_argument", "X": "x",
	}
	for input, want := range cases {
		if got := camelToSnake(input); got != want {
			t.Fatalf("camelToSnake(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSeenDescriptor(t *testing.T) {
	first := "a.proto"
	set := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{{Name: &first}}}
	if !seenDescriptor(set, "a.proto") || seenDescriptor(set, "b.proto") {
		t.Fatal("seenDescriptor mismatch")
	}
}

func TestGRPCBodyUnknownFields(t *testing.T) {
	server := startGRPCServer(t, true)
	_, vu := grpcTestRuntime(t, exec.GRPCConfig{Target: server.lis.listener.Addr().String(), Reflection: true})
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolGRPC, Connection: "health",
		GRPC: &exec.GRPCRequest{Method: "/grpc.health.v1.Health/Check", Body: []byte(`{"unknown":"ignored"}`)},
	})
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("discard-unknown response = %+v", resp)
	}
}
