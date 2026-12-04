package proto

import (
	"context"
	"crypto/tls"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/bufbuild/protocompile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	"crestload/internal/exec"
)

// grpcNewClient/grpcExtraDialOptions/newProtoRegistry are seams for tests.
var (
	newProtoRegistry = protodesc.NewFiles
	grpcNewClient    = func(target string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
		return grpc.NewClient(target, opts...)
	}
	grpcExtraDialOptions []grpc.DialOption
)

// grpcClient is one run-scoped gRPC client plus lazily discovered descriptors.
type grpcClient struct {
	cfg  exec.GRPCConfig
	conn *grpc.ClientConn

	mu      sync.Mutex
	methods map[string]protoreflect.MethodDescriptor
	files   *protoregistry.Files
}

func (r *Runtime) grpcClient(conn exec.Connection) (*grpcClient, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, fmt.Errorf("protocol runtime closed")
	}
	if client := r.grpc[conn.Name]; client != nil {
		return client, nil
	}
	if conn.GRPC == nil {
		return nil, fmt.Errorf("connection %q is not grpc", conn.Name)
	}
	client, err := newGRPCClient(*conn.GRPC)
	if err != nil {
		return nil, err
	}
	r.grpc[conn.Name] = client
	return client, nil
}

func newGRPCClient(cfg exec.GRPCConfig) (*grpcClient, error) {
	if strings.TrimSpace(cfg.Target) == "" {
		return nil, fmt.Errorf("grpc target is empty")
	}
	options := make([]grpc.DialOption, 0, 5)
	if cfg.TLS {
		options = append(options, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.TLSSkipVerify,
		})))
	} else {
		options = append(options, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	if cfg.Authority != "" {
		options = append(options, grpc.WithAuthority(cfg.Authority))
	}
	if cfg.DialTimeout > 0 {
		options = append(options, grpc.WithConnectParams(grpc.ConnectParams{MinConnectTimeout: cfg.DialTimeout}))
	}
	options = append(options, grpcExtraDialOptions...)
	conn, err := grpcNewClient(cfg.Target, options...)
	if err != nil {
		return nil, fmt.Errorf("grpc dial %s: %w", cfg.Target, err)
	}
	return &grpcClient{cfg: cfg, conn: conn, methods: map[string]protoreflect.MethodDescriptor{}}, nil
}

// methodDescriptor resolves the method descriptor from .proto files or server
// reflection. Results are cached per client.
func (c *grpcClient) methodDescriptor(ctx context.Context, method string) (protoreflect.MethodDescriptor, error) {
	c.mu.Lock()
	desc := c.methods[method]
	files := c.files
	c.mu.Unlock()
	if desc != nil {
		return desc, nil
	}
	if files == nil {
		loaded, err := c.loadDescriptors(ctx)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.files = loaded
		c.mu.Unlock()
		files = loaded
	}
	resolved, err := findMethod(files, method)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.methods[method] = resolved
	c.mu.Unlock()
	return resolved, nil
}

func (c *grpcClient) loadDescriptors(ctx context.Context) (*protoregistry.Files, error) {
	if len(c.cfg.ProtoFiles) > 0 {
		return compileProtoFiles(ctx, c.cfg)
	}
	return fetchReflectionFiles(ctx, c.conn)
}

// findMethod resolves "/package.Service/Method" against a registry.
func findMethod(files *protoregistry.Files, method string) (protoreflect.MethodDescriptor, error) {
	if files == nil {
		return nil, fmt.Errorf("grpc descriptor registry is empty")
	}
	full := strings.TrimPrefix(strings.TrimSpace(method), "/")
	slash := strings.LastIndex(full, "/")
	if slash <= 0 || slash == len(full)-1 {
		return nil, fmt.Errorf("grpc method %q must be /package.Service/Method", method)
	}
	service, name := full[:slash], full[slash+1:]
	desc, err := files.FindDescriptorByName(protoreflect.FullName(service))
	if err != nil {
		return nil, fmt.Errorf("grpc service %q: %w", service, err)
	}
	serviceDesc, ok := desc.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, fmt.Errorf("grpc symbol %q is not a service", service)
	}
	methodDesc := serviceDesc.Methods().ByName(protoreflect.Name(name))
	if methodDesc == nil {
		return nil, fmt.Errorf("grpc method %q not found on %q", name, service)
	}
	return methodDesc, nil
}

// compileProtoFiles builds descriptors from local .proto sources. Absolute
// file names are resolved by adding their directory as an import path.
func compileProtoFiles(ctx context.Context, cfg exec.GRPCConfig) (*protoregistry.Files, error) {
	imports := append([]string(nil), cfg.ProtoImports...)
	names := make([]string, 0, len(cfg.ProtoFiles))
	for _, file := range cfg.ProtoFiles {
		if filepath.IsAbs(file) {
			imports = append(imports, filepath.Dir(file))
			names = append(names, filepath.Base(file))
			continue
		}
		names = append(names, file)
	}
	compiler := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{ImportPaths: imports}),
	}
	compiled, err := compiler.Compile(ctx, names...)
	if err != nil {
		return nil, fmt.Errorf("compile proto files: %w", err)
	}
	set := &descriptorpb.FileDescriptorSet{}
	seen := map[string]bool{}
	var collect func(file protoreflect.FileDescriptor)
	collect = func(file protoreflect.FileDescriptor) {
		if seen[file.Path()] {
			return
		}
		seen[file.Path()] = true
		set.File = append(set.File, protodesc.ToFileDescriptorProto(file))
		imports := file.Imports()
		for i := 0; i < imports.Len(); i++ {
			collect(imports.Get(i).FileDescriptor)
		}
	}
	for _, file := range compiled {
		collect(file)
	}
	files, err := newProtoRegistry(set)
	if err != nil {
		return nil, fmt.Errorf("build proto registry: %w", err)
	}
	return files, nil
}

// camelToSnake converts grpc status code names (NotFound) to error classes
// (not_found).
func camelToSnake(name string) string {
	var out strings.Builder
	for i, char := range name {
		if char >= 'A' && char <= 'Z' {
			if i > 0 {
				out.WriteByte('_')
			}
			out.WriteRune(char - 'A' + 'a')
			continue
		}
		out.WriteRune(char)
	}
	return out.String()
}

func (c *grpcClient) close() {
	if c == nil || c.conn == nil {
		return
	}
	_ = c.conn.Close()
}
