package runtime

import (
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

const socketDemandScenario = `version: 2
name: socket-demand
endpoints:
  - name: ws-a
    protocol: websocket
    websocket:
      url: ws://127.0.0.1:1/ws
      send: hi
      reuse: true
  - name: ws-b
    protocol: websocket
    websocket:
      url: ws://127.0.0.1:1/ws?mode=fixed
      send: hi
      reuse: false
  - name: http-ping
    protocol: http
    http:
      method: GET
      path: /ping
transactions:
  - name: mixed
    weight: 1
    steps:
      - endpoint: ws-a
      - endpoint: ws-b
      - endpoint: ws-a
  - name: reuse-only
    weight: 1
    steps:
      - endpoint: ws-a
      - endpoint: http-ping
`

func compileSocketDemandScenario(t *testing.T) *Compiled {
	t.Helper()
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = "http://127.0.0.1:1"
	cfg.Normalize()
	compiled, err := Compile(model.Script{Name: "demand", Type: model.ScriptTypeYAML, Content: socketDemandScenario}, cfg, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return compiled
}

// TestSocketDemandCountsReusedWebSockets pins the port budget input: one reused
// WebSocket endpoint plus the HTTP socket per VU, deduplicated by endpoint name.
func TestSocketDemandCountsReusedWebSockets(t *testing.T) {
	demand := compileSocketDemandScenario(t).SocketDemand()
	if demand.ReusedWebSockets != 1 {
		t.Fatalf("ReusedWebSockets = %d, want 1 (deduplicated by name)", demand.ReusedWebSockets)
	}
	if demand.WebSocketEndpoints != 2 {
		t.Fatalf("WebSocketEndpoints = %d, want 2", demand.WebSocketEndpoints)
	}
	if demand.PerVU != 2 {
		t.Fatalf("PerVU = %d, want 2 (1 HTTP + 1 reused WS)", demand.PerVU)
	}
}

// TestSocketDemandWithoutWebSocketsFallsBackToOne keeps HTTP-only scripts at the
// conservative single-socket estimate.
func TestSocketDemandWithoutWebSocketsFallsBackToOne(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = "http://127.0.0.1:1"
	cfg.Normalize()
	content := `version: 1
name: http-only
flows:
  - name: f
    steps:
      - request: {path: /ping}
`
	compiled, err := Compile(model.Script{Name: "http-only", Type: model.ScriptTypeYAML, Content: content}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	demand := compiled.SocketDemand()
	if demand.PerVU != 1 || demand.ReusedWebSockets != 0 || demand.WebSocketEndpoints != 0 {
		t.Fatalf("demand = %+v, want one HTTP socket", demand)
	}
}

// TestSocketDemandForStarlarkIsUnknown covers the unknown-script path.
func TestSocketDemandForStarlarkIsUnknown(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	content := "def ping():\n    pass\nadd_task(\"ping\", ping)\n"
	compiled, err := Compile(model.Script{Name: "star", Type: model.ScriptTypeStarlark, Content: content}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if demand := compiled.SocketDemand(); demand.PerVU != 0 {
		t.Fatalf("starlark demand = %+v, want zero (unknown)", demand)
	}
}

// TestCollectWebSocketsBranches covers every shape a compiled step can take:
// nested transactions, non-WebSocket protocols, a WebSocket step without an
// operation, an unnamed step with a URL, and an unnamed step without one.
func TestCollectWebSocketsBranches(t *testing.T) {
	url, err := scenario.CompileTemplate("ws://127.0.0.1:1/ws")
	if err != nil {
		t.Fatalf("CompileTemplate: %v", err)
	}
	steps := []scenario.Step{
		&scenario.TransactionStep{Name: "tx", Steps: []scenario.Step{
			&scenario.ProtocolStep{Name: "inner", Kind: exec.ProtocolWebSocket, WebSocket: &scenario.WebSocketStep{URL: url, Reuse: true}},
		}},
		&scenario.ProtocolStep{Name: "sql", Kind: exec.ProtocolMySQL, SQL: &scenario.SQLStep{}},
		&scenario.ProtocolStep{Name: "broken", Kind: exec.ProtocolWebSocket},
		&scenario.ProtocolStep{Name: "", Kind: exec.ProtocolWebSocket, WebSocket: &scenario.WebSocketStep{URL: url, Reuse: true}},
		&scenario.ProtocolStep{Name: "", Kind: exec.ProtocolWebSocket, WebSocket: &scenario.WebSocketStep{}},
		&scenario.RequestStep{Name: "http"},
	}
	endpoints := map[string]struct{}{}
	reused := map[string]struct{}{}
	collectWebSockets(steps, endpoints, reused)

	if len(reused) != 2 {
		t.Fatalf("reused = %v, want the named and the URL-derived endpoint", reused)
	}
	if _, ok := reused["inner"]; !ok {
		t.Fatalf("reused = %v, want the nested transaction endpoint", reused)
	}
	if _, ok := reused["ws://127.0.0.1:1/ws"]; !ok {
		t.Fatalf("reused = %v, want the URL-derived endpoint", reused)
	}
	if _, ok := endpoints[""]; !ok {
		t.Fatalf("endpoints = %v, want the unnamed endpoint tracked", endpoints)
	}
}
