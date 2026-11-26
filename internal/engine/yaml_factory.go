package engine

import (
	"sync"

	"gostress/internal/exec"
	"gostress/internal/model"
	"gostress/internal/proto"
	"gostress/internal/scenario"
)

// YAMLFactory builds VU executors for a compiled YAML scenario and owns the
// run-scoped protocol runtime (connection pools, Kafka producers).
type YAMLFactory struct {
	scn         *scenario.Scenario
	cfg         model.RunConfig
	env         func(string) string
	runID       string
	baseURL     string
	connections map[string]exec.Connection

	once     sync.Once
	protocol *proto.Runtime
	protoErr error
}

// NewYAMLFactory creates a factory without protocol connections. It exists for
// HTTP-only scenarios and tests.
func NewYAMLFactory(scn *scenario.Scenario, cfg model.RunConfig, env func(string) string, runID, baseURL string) *YAMLFactory {
	return NewYAMLFactoryWithConnections(scn, nil, cfg, env, runID, baseURL)
}

// NewYAMLFactoryWithConnections creates a factory for a compiled YAML scenario
// with resolved protocol connections.
func NewYAMLFactoryWithConnections(scn *scenario.Scenario, connections map[string]exec.Connection, cfg model.RunConfig, env func(string) string, runID, baseURL string) *YAMLFactory {
	if env == nil {
		env = func(string) string { return "" }
	}
	return &YAMLFactory{
		scn: scn, cfg: cfg, env: env, runID: runID, baseURL: baseURL,
		connections: connections,
	}
}

// Protocols lazily creates the protocol runtime. It is called by the engine
// before any VU starts so configuration errors surface at run start.
func (f *YAMLFactory) Protocols() (*proto.Runtime, error) {
	f.once.Do(func() {
		f.protocol, f.protoErr = proto.NewRuntime(f.runID, f.connections)
	})
	return f.protocol, f.protoErr
}

// Close releases run-scoped protocol resources. It is idempotent.
func (f *YAMLFactory) Close() {
	if f.protocol != nil {
		f.protocol.Close()
	}
}
