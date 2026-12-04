package runtime

import (
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestCompiledPlanYAML(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	cfg.WSBaseURL = "ws://127.0.0.1:2"
	content := `version: 1
name: plan
flows:
  - name: browse
    weight: 2
    steps:
      - request: {name: list, method: GET, path: /items, group: api}
      - transaction:
          name: checkout
          steps:
            - request: {path: /orders}
`
	compiled, err := Compile(model.Script{Name: "plan", Type: model.ScriptTypeYAML, Content: content}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	plan, ok := compiled.Plan().(map[string]any)
	if !ok || plan["kind"] != "yaml" {
		t.Fatalf("plan = %#v", compiled.Plan())
	}
	if plan["ws_base_url"] != "ws://127.0.0.1:2" {
		t.Fatalf("ws_base_url = %v", plan["ws_base_url"])
	}
	flows := plan["flows"].([]any)
	first := flows[0].(map[string]any)
	if first["name"] != "browse" || first["weight"] != 2 {
		t.Fatalf("flow = %v", first)
	}
	steps := first["steps"].([]any)
	request := steps[0].(map[string]any)
	if request["type"] != "request" || request["method"] != "GET" || request["group"] != "api" {
		t.Fatalf("request step = %v", request)
	}
	if _, ok := steps[1].(map[string]any)["steps"]; !ok {
		t.Fatalf("transaction step = %v", steps[1])
	}
}

func TestCompiledPlanStarlark(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	content := `def ping():
    pass
add_task("ping", ping, weight=3)
`
	compiled, err := Compile(model.Script{Name: "star", Type: model.ScriptTypeStarlark, Content: content}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	plan, ok := compiled.Plan().(map[string]any)
	if !ok || plan["kind"] != "starlark" {
		t.Fatalf("plan = %#v", compiled.Plan())
	}
	tasks := plan["tasks"].([]any)
	if len(tasks) != 1 || tasks[0].(map[string]any)["weight"] != 3 {
		t.Fatalf("tasks = %v", tasks)
	}
}

func TestPlanStepsVariants(t *testing.T) {
	scnContent := `version: 1
flows:
  - name: f
    steps:
      - sleep: {min_ms: 1, max_ms: 2}
      - set: {name: x, value: "1"}
      - request: {path: /a}
      - transaction: {name: t, steps: [{request: {path: /b}}]}
`
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	compiled, err := Compile(model.Script{Name: "steps", Type: model.ScriptTypeYAML, Content: scnContent}, cfg, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	plan := compiled.Plan().(map[string]any)
	flows := plan["flows"].([]any)
	steps := flows[0].(map[string]any)["steps"].([]any)
	types := make([]string, 0, len(steps))
	for _, step := range steps {
		types = append(types, step.(map[string]any)["type"].(string))
	}
	if strings.Join(types, ",") != "sleep,set,request,transaction" {
		t.Fatalf("step types = %v", types)
	}
}
