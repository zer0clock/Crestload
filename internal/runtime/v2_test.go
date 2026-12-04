package runtime

import (
	"strings"
	"testing"

	"crestload/internal/engine"
	"crestload/internal/model"
)

const v2Protocol = `version: 2
name: pure
connections:
  - name: k
    kind: kafka
    kafka: {brokers: ["127.0.0.1:9092"]}
endpoints:
  - name: e
    protocol: kafka
    kafka:
      connection: k
      action: produce
      topic: t
transactions:
  - name: tx
    steps: [{endpoint: e}]
`

func TestCompileV2PureProtocolWithoutBaseURL(t *testing.T) {
	compiled, err := Compile(model.Script{Name: "pure", Type: model.ScriptTypeYAML, Content: v2Protocol}, model.DefaultRunConfig(), func(string) string { return "" })
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if compiled.RequiresBaseURL() || compiled.BaseURL() != "" {
		t.Fatalf("base URL: requires=%v base=%q", compiled.RequiresBaseURL(), compiled.BaseURL())
	}
	if compiled.Summary().Endpoints != 1 || compiled.Summary().Connections != 1 || compiled.Summary().Transactions != 1 {
		t.Fatalf("summary = %+v", compiled.Summary())
	}
	factory, err := compiled.NewFactory(model.DefaultRunConfig(), "run-v2")
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	yf, ok := factory.(*engine.YAMLFactory)
	if !ok {
		t.Fatalf("factory = %T", factory)
	}
	if _, err := yf.Protocols(); err != nil {
		t.Fatalf("protocols: %v", err)
	}
	yf.Close()
}

func TestCompileV2HTTPBaseURLRules(t *testing.T) {
	relative := "version: 2\nname: rel\nendpoints:\n  - name: http\n    protocol: http\n    http: {path: /x}\ntransactions:\n  - name: tx\n    steps: [{endpoint: http}]\n"
	if _, err := Compile(model.Script{Name: "rel", Type: model.ScriptTypeYAML, Content: relative}, model.DefaultRunConfig(), func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("relative without base: %v", err)
	}
	absolute := strings.Replace(relative, "path: /x", "path: https://example.test/x", 1)
	compiled, err := Compile(model.Script{Name: "abs", Type: model.ScriptTypeYAML, Content: absolute}, model.DefaultRunConfig(), func(string) string { return "" })
	if err != nil {
		t.Fatalf("absolute: %v", err)
	}
	if compiled.RequiresBaseURL() {
		t.Fatal("absolute URL should not require base")
	}
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = "http://127.0.0.1:1"
	if _, err := Compile(model.Script{Name: "rel", Type: model.ScriptTypeYAML, Content: relative}, cfg, func(string) string { return "" }); err != nil {
		t.Fatalf("base from run config: %v", err)
	}
}

func TestCompileV2ResolveEnvFailure(t *testing.T) {
	src := strings.Replace(v2Protocol, "127.0.0.1:9092", "{{env.MISSING_KAFKA}}", 1)
	if _, err := Compile(model.Script{Name: "env", Type: model.ScriptTypeYAML, Content: src}, model.DefaultRunConfig(), func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "MISSING_KAFKA") {
		t.Fatalf("resolve: %v", err)
	}
}
