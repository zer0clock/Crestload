package proto

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

// reflectionStream is the subset of the server reflection stream used by
// collectReflectionFiles (seam for tests).
type reflectionStream interface {
	Send(*grpc_reflection_v1alpha.ServerReflectionRequest) error
	Recv() (*grpc_reflection_v1alpha.ServerReflectionResponse, error)
	CloseSend() error
}

// openReflectionStream is a seam so tests can exercise stream creation errors.
var openReflectionStream = func(ctx context.Context, conn *grpc.ClientConn) (reflectionStream, error) {
	client := grpc_reflection_v1alpha.NewServerReflectionClient(conn)
	return client.ServerReflectionInfo(ctx)
}

// fetchReflectionFiles asks the server for the descriptors of its services.
func fetchReflectionFiles(ctx context.Context, conn *grpc.ClientConn) (*protoregistry.Files, error) {
	stream, err := openReflectionStream(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("grpc reflection: %w", err)
	}
	defer func() { _ = stream.CloseSend() }()
	return collectReflectionFiles(stream)
}

// collectReflectionFiles drives the reflection protocol against a stream.
func collectReflectionFiles(stream reflectionStream) (*protoregistry.Files, error) {
	if err := stream.Send(&grpc_reflection_v1alpha.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_ListServices{},
	}); err != nil {
		return nil, fmt.Errorf("grpc reflection: %w", err)
	}
	response, err := stream.Recv()
	if err != nil {
		return nil, fmt.Errorf("grpc reflection: %w", err)
	}
	list := response.GetListServicesResponse()
	if list == nil || len(list.GetService()) == 0 {
		return nil, fmt.Errorf("grpc reflection returned no services")
	}
	set := &descriptorpb.FileDescriptorSet{}
	sent := map[string]bool{}
	for _, service := range list.GetService() {
		name := service.GetName()
		if name == "" || strings.HasPrefix(name, "grpc.reflection.") || sent[name] {
			continue
		}
		sent[name] = true
		if err := stream.Send(&grpc_reflection_v1alpha.ServerReflectionRequest{
			MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: name},
		}); err != nil {
			return nil, fmt.Errorf("grpc reflection: %w", err)
		}
		reply, err := stream.Recv()
		if err != nil {
			return nil, fmt.Errorf("grpc reflection: %w", err)
		}
		files := reply.GetFileDescriptorResponse()
		if files == nil {
			continue
		}
		for _, raw := range files.GetFileDescriptorProto() {
			descriptor := &descriptorpb.FileDescriptorProto{}
			if err := proto.Unmarshal(raw, descriptor); err != nil {
				return nil, fmt.Errorf("grpc reflection descriptor: %w", err)
			}
			if descriptor.GetName() == "" || seenDescriptor(set, descriptor.GetName()) {
				continue
			}
			set.File = append(set.File, descriptor)
		}
	}
	if len(set.File) == 0 {
		return nil, fmt.Errorf("grpc reflection returned no descriptors")
	}
	registry, err := protodesc.NewFiles(set)
	if err != nil {
		return nil, fmt.Errorf("grpc reflection registry: %w", err)
	}
	return registry, nil
}

func seenDescriptor(set *descriptorpb.FileDescriptorSet, name string) bool {
	for _, file := range set.File {
		if file.GetName() == name {
			return true
		}
	}
	return false
}
