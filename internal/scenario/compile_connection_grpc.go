package scenario

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/exec"
)

// resolveGRPCConnection renders one gRPC connection declaration.
func resolveGRPCConnection(conn exec.Connection, def *ConnectionDef, render func(string, *Template) (string, error)) (exec.Connection, error) {
	g := def.GRPC
	if g == nil {
		return conn, fmt.Errorf("connection %q is missing grpc config", def.Name)
	}
	target, err := render("grpc.target", g.Target)
	if err != nil {
		return conn, err
	}
	authority := ""
	if g.Authority != nil {
		if authority, err = render("grpc.authority", g.Authority); err != nil {
			return conn, err
		}
	}
	conn.GRPC = &exec.GRPCConfig{
		Target: target, Authority: authority, TLS: g.TLS, TLSSkipVerify: g.TLSSkipVerify,
		ProtoFiles: g.ProtoFiles, ProtoImports: g.ProtoImports,
		Reflection: g.Reflection, DialTimeout: g.DialTimeout,
	}
	return conn, nil
}

// compileGRPCConnection validates one gRPC target declaration.
func (b *builder) compileGRPCConnection(def *yamlGRPCConnection, name string) *ConnectionDef {
	if strings.TrimSpace(def.Target) == "" {
		b.errf(0, "connection %q grpc requires target (host:port)", name)
		return nil
	}
	if len(def.ProtoFiles) > 50 || len(def.ProtoImports) > 50 {
		b.errf(0, "connection %q grpc proto files/imports are limited to 50 entries", name)
		return nil
	}
	protoFiles := make([]string, 0, len(def.ProtoFiles))
	for i, file := range def.ProtoFiles {
		file = strings.TrimSpace(file)
		if file == "" {
			b.errf(0, "connection %q grpc.proto_files[%d] is empty", name, i)
			return nil
		}
		protoFiles = append(protoFiles, file)
	}
	protoImports := make([]string, 0, len(def.ProtoImports))
	for i, dir := range def.ProtoImports {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			b.errf(0, "connection %q grpc.proto_imports[%d] is empty", name, i)
			return nil
		}
		protoImports = append(protoImports, dir)
	}
	reflection := def.Reflection
	if len(protoFiles) == 0 {
		reflection = true
	}
	dialMS := def.DialTimeoutMS
	if dialMS == 0 {
		dialMS = 5000
	}
	if dialMS < 100 || dialMS > 300000 {
		b.errf(0, "connection %q grpc.dial_timeout_ms must be between 100 and 300000", name)
		return nil
	}
	target := b.compileEnvTemplate(def.Target, "connection "+name+" grpc.target")
	authority := b.compileEnvTemplate(def.Authority, "connection "+name+" grpc.authority")
	if target == nil || (strings.TrimSpace(def.Authority) != "" && authority == nil) {
		return nil
	}
	skipVerify := def.TLSSkipVerify
	tlsEnabled := def.TLS || skipVerify
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolGRPC,
		GRPC: &GRPCConnectionDef{
			Target: target, Authority: authority, TLS: tlsEnabled, TLSSkipVerify: skipVerify,
			ProtoFiles: protoFiles, ProtoImports: protoImports, Reflection: reflection,
			DialTimeout: time.Duration(dialMS) * time.Millisecond,
		},
	}
}
