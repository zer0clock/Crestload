package proto

import (
	"errors"
	"testing"

	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	"crestload/internal/exec"
)

type fakeReflectionStream struct {
	sendErrs  []error
	responses []*grpc_reflection_v1alpha.ServerReflectionResponse
	recvErr   error
	sent      int
	recv      int
}

func (f *fakeReflectionStream) Send(*grpc_reflection_v1alpha.ServerReflectionRequest) error {
	index := f.sent
	f.sent++
	if index < len(f.sendErrs) {
		return f.sendErrs[index]
	}
	return nil
}

func (f *fakeReflectionStream) Recv() (*grpc_reflection_v1alpha.ServerReflectionResponse, error) {
	if f.recvErr != nil {
		return nil, f.recvErr
	}
	if f.recv >= len(f.responses) {
		return nil, errors.New("no more responses")
	}
	response := f.responses[f.recv]
	f.recv++
	return response, nil
}

func (f *fakeReflectionStream) CloseSend() error { return nil }

func listResponse(services ...string) *grpc_reflection_v1alpha.ServerReflectionResponse {
	response := &grpc_reflection_v1alpha.ServerReflectionResponse{}
	reply := &grpc_reflection_v1alpha.ListServiceResponse{}
	for _, name := range services {
		reply.Service = append(reply.Service, &grpc_reflection_v1alpha.ServiceResponse{Name: name})
	}
	response.MessageResponse = &grpc_reflection_v1alpha.ServerReflectionResponse_ListServicesResponse{ListServicesResponse: reply}
	return response
}

func descriptorResponse(payloads ...[]byte) *grpc_reflection_v1alpha.ServerReflectionResponse {
	response := &grpc_reflection_v1alpha.ServerReflectionResponse{}
	reply := &grpc_reflection_v1alpha.FileDescriptorResponse{FileDescriptorProto: payloads}
	response.MessageResponse = &grpc_reflection_v1alpha.ServerReflectionResponse_FileDescriptorResponse{FileDescriptorResponse: reply}
	return response
}

func healthDescriptorBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := proto.Marshal(protodesc.ToFileDescriptorProto(healthpb.File_grpc_health_v1_health_proto))
	if err != nil {
		t.Fatalf("marshal descriptor: %v", err)
	}
	return raw
}

func TestCollectReflectionFilesSuccess(t *testing.T) {
	stream := &fakeReflectionStream{responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{
		listResponse("grpc.health.v1.Health", "", "grpc.reflection.v1alpha.ServerReflection", "grpc.health.v1.Health"),
		descriptorResponse(healthDescriptorBytes(t)),
	}}
	stream.sendErrs = []error{nil, nil}
	files, err := collectReflectionFiles(stream)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if _, err := findMethod(files, "/grpc.health.v1.Health/Check"); err != nil {
		t.Fatalf("method: %v", err)
	}
}

func TestCollectReflectionFileErrors(t *testing.T) {
	cases := []struct {
		name   string
		stream *fakeReflectionStream
	}{
		{"list send", &fakeReflectionStream{sendErrs: []error{errors.New("send boom")}}},
		{"list recv", &fakeReflectionStream{recvErr: errors.New("recv boom")}},
		{"nil list", &fakeReflectionStream{responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{{}}}},
		{"empty list", &fakeReflectionStream{responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{listResponse()}}},
	}
	for _, tc := range cases {
		if _, err := collectReflectionFiles(tc.stream); err == nil {
			t.Fatalf("%s: error expected", tc.name)
		}
	}
	descriptorSend := &fakeReflectionStream{
		sendErrs:  []error{nil, errors.New("descriptor send")},
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{listResponse("svc.One")},
	}
	if _, err := collectReflectionFiles(descriptorSend); err == nil {
		t.Fatal("descriptor send error accepted")
	}
	descriptorRecv := &fakeReflectionStream{
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{listResponse("svc.One")},
	}
	if _, err := collectReflectionFiles(descriptorRecv); err == nil {
		t.Fatal("descriptor recv error accepted")
	}
}

func TestCollectReflectionDescriptorErrors(t *testing.T) {
	noFiles := &fakeReflectionStream{
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{
			listResponse("svc.One"),
			&grpc_reflection_v1alpha.ServerReflectionResponse{},
		},
	}
	if _, err := collectReflectionFiles(noFiles); err == nil {
		t.Fatal("descriptor-less reply accepted")
	}
	badBytes := &fakeReflectionStream{
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{
			listResponse("svc.One"),
			descriptorResponse([]byte{0xff}),
		},
	}
	if _, err := collectReflectionFiles(badBytes); err == nil {
		t.Fatal("invalid descriptor bytes accepted")
	}
	emptyName := &fakeReflectionStream{
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{
			listResponse("svc.One"),
			descriptorResponse(mustMarshal(t, &descriptorpb.FileDescriptorProto{})),
		},
	}
	if _, err := collectReflectionFiles(emptyName); err == nil {
		t.Fatal("descriptor with empty name accepted")
	}
	duplicate := &fakeReflectionStream{
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{
			listResponse("svc.One", "svc.Two"),
			descriptorResponse(healthDescriptorBytes(t)),
			descriptorResponse(healthDescriptorBytes(t)),
		},
	}
	files, err := collectReflectionFiles(duplicate)
	if err != nil {
		t.Fatalf("duplicate descriptors: %v", err)
	}
	if _, err := findMethod(files, "/grpc.health.v1.Health/Check"); err != nil {
		t.Fatalf("duplicate method: %v", err)
	}
	broken := &fakeReflectionStream{
		responses: []*grpc_reflection_v1alpha.ServerReflectionResponse{
			listResponse("svc.One"),
			descriptorResponse(mustMarshal(t, &descriptorpb.FileDescriptorProto{
				Name:       protoString("x.proto"),
				Dependency: []string{"missing.proto"},
			})),
		},
	}
	if _, err := collectReflectionFiles(broken); err == nil {
		t.Fatal("broken registry accepted")
	}
}

func mustMarshal(t *testing.T, message proto.Message) []byte {
	t.Helper()
	raw, err := proto.Marshal(message)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func protoString(value string) *string { return &value }

func TestReflectionRuntimeValidation(t *testing.T) {
	if _, err := NewRuntime("run", map[string]exec.Connection{
		"grpc": {Name: "grpc", Kind: exec.ProtocolGRPC},
	}); err == nil {
		t.Fatal("grpc connection without config accepted")
	}
}
