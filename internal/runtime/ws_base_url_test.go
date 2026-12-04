package runtime

import (
	"testing"

	"crestload/internal/model"
)

const wsBaseScenario = `version: 2
name: ws-base
endpoints:
  - name: ws
    protocol: websocket
    websocket:
      url: ws://old:1/ws?mode=fixed
      send: hi
transactions:
  - name: t
    steps: [{endpoint: ws}]
`

func TestCompileWSBaseURL(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.WSBaseURL = "  ws://127.0.0.1:2/  "
	cfg.Normalize()
	compiled, err := Compile(model.Script{Name: "ws", Type: model.ScriptTypeYAML, Content: wsBaseScenario}, cfg, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if compiled.WSBaseURL() != "ws://127.0.0.1:2" {
		t.Fatalf("WSBaseURL = %q", compiled.WSBaseURL())
	}
	plan, ok := compiled.Plan().(map[string]any)
	if !ok || plan["ws_base_url"] != "ws://127.0.0.1:2" {
		t.Fatalf("plan = %#v", compiled.Plan())
	}
	if _, err := compiled.NewFactory(cfg, "run-ws-base"); err != nil {
		t.Fatalf("NewFactory: %v", err)
	}
}

func TestCompileWSBaseURLEmpty(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	compiled, err := Compile(model.Script{Name: "ws", Type: model.ScriptTypeYAML, Content: wsBaseScenario}, cfg, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if compiled.WSBaseURL() != "" {
		t.Fatalf("WSBaseURL = %q", compiled.WSBaseURL())
	}
	plan := compiled.Plan().(map[string]any)
	if plan["ws_base_url"] != "" {
		t.Fatalf("plan ws_base_url = %v", plan["ws_base_url"])
	}
}
