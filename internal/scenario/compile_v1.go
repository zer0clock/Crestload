package scenario

import (
	"strings"
	"time"
)

// compileV1 compiles the original flows-based scenario format.
func (b *builder) compileV1(scn *Scenario, doc *yamlScenario) {
	if len(doc.Flows) == 0 {
		b.errf(0, "at least one flow is required")
		return
	}
	if len(doc.Flows) > maxFlows {
		b.errf(0, "too many flows (max %d)", maxFlows)
		return
	}
	for i, yf := range doc.Flows {
		if yf == nil {
			b.errf(0, "flows[%d] is empty", i)
			continue
		}
		flow := b.compileFlow(yf)
		if flow != nil {
			scn.Flows = append(scn.Flows, flow)
		}
	}
}

// rejectV2Sections keeps v1 documents from silently ignoring v2-only sections.
func (b *builder) rejectV2Sections(doc *yamlScenario) {
	if len(doc.Connections) > 0 || len(doc.Endpoints) > 0 || len(doc.Transactions) > 0 {
		b.errf(0, "connections/endpoints/transactions require version 2")
	}
}

func (b *builder) compileFlow(yf *yamlFlow) *Flow {
	f := &Flow{Name: strings.TrimSpace(yf.Name), Weight: yf.Weight, ContinueOnError: yf.ContinueOnError}
	if f.Name == "" {
		b.errf(0, "flow name is required")
		return nil
	}
	if len(f.Name) > 120 {
		b.errf(0, "flow %q name is too long", f.Name)
	}
	if f.Weight <= 0 {
		f.Weight = 1
	}
	if yf.WaitMS != nil {
		min, max := yf.WaitMS.MinMS, yf.WaitMS.MaxMS
		if min < 0 || max < min || max > 600000 {
			b.errf(0, "flow %q wait_ms must satisfy 0 <= min_ms <= max_ms <= 600000", f.Name)
		} else {
			f.Wait = Wait{Min: time.Duration(min) * time.Millisecond, Max: time.Duration(max) * time.Millisecond}
		}
	}
	if len(yf.Steps) == 0 {
		b.errf(0, "flow %q must have at least one step", f.Name)
		return nil
	}
	if len(yf.Steps) > maxStepsPerFlow {
		b.errf(0, "flow %q has too many steps (max %d)", f.Name, maxStepsPerFlow)
		return nil
	}
	f.Steps = b.compileSteps(yf.Steps, false)
	return f
}
