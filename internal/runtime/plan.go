package runtime

import (
	"crestload/internal/scenario"
)

// Plan renders the compiled execution plan for validate --print-plan.
func (c *Compiled) Plan() any {
	if c.scn != nil {
		return planScenario(c.scn, c.baseURL, c.wsBaseURL)
	}
	if c.program != nil {
		tasks := c.program.Tasks()
		names := make([]any, 0, len(tasks))
		for _, task := range tasks {
			names = append(names, map[string]any{
				"name": task.Name, "weight": task.Weight,
				"wait_min_ms": task.WaitMinMS, "wait_max_ms": task.WaitMaxMS,
			})
		}
		return map[string]any{"kind": "starlark", "name": c.info.Name, "tasks": names, "thresholds": c.thresholds}
	}
	return nil
}

func planScenario(scn *scenario.Scenario, baseURL, wsBaseURL string) map[string]any {
	flows := make([]any, 0, len(scn.Flows))
	for _, flow := range scn.Flows {
		flows = append(flows, map[string]any{
			"name": flow.Name, "weight": flow.Weight,
			"wait_ms": map[string]any{"min_ms": flow.Wait.Min.Milliseconds(), "max_ms": flow.Wait.Max.Milliseconds()},
			"steps":   planSteps(flow.Steps),
		})
	}
	return map[string]any{
		"kind": "yaml", "name": scn.Name, "base_url": baseURL, "ws_base_url": wsBaseURL,
		"flows": flows, "thresholds": scn.Thresholds,
		"datasets": datasetPlan(scn.Datasets),
		"summary":  scn.Summary,
	}
}

func datasetPlan(defs []scenario.DatasetDef) []any {
	out := make([]any, 0, len(defs))
	for _, def := range defs {
		out = append(out, map[string]any{"name": def.Name, "file": def.Path, "mode": def.Mode, "cycle": def.Cycle})
	}
	return out
}

func planSteps(steps []scenario.Step) []any {
	out := make([]any, 0, len(steps))
	for _, step := range steps {
		switch typed := step.(type) {
		case *scenario.RequestStep:
			out = append(out, map[string]any{
				"type": "request", "name": typed.Name, "method": typed.Method,
				"path": templateText(typed.URL), "group": typed.Group,
			})
		case *scenario.TransactionStep:
			out = append(out, map[string]any{
				"type": "transaction", "name": typed.Name, "group": typed.Group,
				"steps": planSteps(typed.Steps),
			})
		case *scenario.ProtocolStep:
			out = append(out, map[string]any{
				"type": "protocol", "name": typed.Name, "protocol": string(typed.Kind), "group": typed.Group,
			})
		case *scenario.SleepStep:
			out = append(out, map[string]any{
				"type": "sleep", "min_ms": typed.Min.Milliseconds(), "max_ms": typed.Max.Milliseconds(),
			})
		case *scenario.SetStep:
			out = append(out, map[string]any{"type": "set", "name": typed.Name})
		}
	}
	return out
}

func templateText(template *scenario.Template) string {
	if template == nil {
		return ""
	}
	return template.Raw()
}
