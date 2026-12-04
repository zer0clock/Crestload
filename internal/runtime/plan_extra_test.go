package runtime

import (
	"testing"

	"crestload/internal/scenario"
)

func TestPlanNilCompiled(t *testing.T) {
	if plan := (&Compiled{}).Plan(); plan != nil {
		t.Fatalf("empty compiled plan = %#v", plan)
	}
}

func TestPlanScenarioStepsAndDatasets(t *testing.T) {
	scn := &scenario.Scenario{
		Name: "manual",
		Flows: []*scenario.Flow{{Name: "f", Weight: 1, Steps: []scenario.Step{
			&scenario.RequestStep{Name: "nil-url", Method: "GET"},
			&scenario.RequestStep{Name: "with-url", Method: "GET"},
			&scenario.ProtocolStep{Name: "sql", Kind: "mysql"},
			&scenario.SleepStep{},
			&scenario.SetStep{Name: "x"},
		}}},
		Datasets: []scenario.DatasetDef{{Name: "d", Path: "d.csv", Mode: "shared", Cycle: "loop"}},
	}
	scn.Flows[0].Steps[1].(*scenario.RequestStep).URL = mustPlanTemplate(t, "/x")
	plan := planScenario(scn, "http://base", "ws://wsbase")
	if plan["ws_base_url"] != "ws://wsbase" {
		t.Fatalf("plan ws_base_url = %v", plan["ws_base_url"])
	}
	flows := plan["flows"].([]any)
	steps := flows[0].(map[string]any)["steps"].([]any)
	if steps[0].(map[string]any)["path"] != "" {
		t.Fatalf("nil template path = %v", steps[0])
	}
	if steps[1].(map[string]any)["path"] != "/x" {
		t.Fatalf("template path = %v", steps[1])
	}
	if steps[2].(map[string]any)["type"] != "protocol" {
		t.Fatalf("protocol step = %v", steps[2])
	}
	datasets := plan["datasets"].([]any)
	if len(datasets) != 1 || datasets[0].(map[string]any)["name"] != "d" {
		t.Fatalf("datasets = %v", datasets)
	}
}

func mustPlanTemplate(t *testing.T, raw string) *scenario.Template {
	t.Helper()
	template, err := scenario.CompileTemplate(raw)
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	return template
}
