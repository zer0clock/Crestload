package scenario

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/model"
)

// yamlThreshold is one gate assertion in scenario YAML.
//
// Exactly one comparator representation is allowed: either "op" plus "value",
// or exactly one of lt/lte/gt/gte.
type yamlThreshold struct {
	Scope          string   `yaml:"scope"`
	Name           string   `yaml:"name"`
	Stat           string   `yaml:"stat"`
	Op             string   `yaml:"op"`
	Value          *float64 `yaml:"value"`
	Lt             *float64 `yaml:"lt"`
	Lte            *float64 `yaml:"lte"`
	Gt             *float64 `yaml:"gt"`
	Gte            *float64 `yaml:"gte"`
	AbortOnFail    bool     `yaml:"abort_on_fail"`
	DelayAbortEval string   `yaml:"delay_abort_eval"`
}

type comparator struct {
	op    string
	value *float64
}

// compileThresholds validates and converts scenario thresholds.
func (b *builder) compileThresholds(defs []*yamlThreshold) []model.Threshold {
	if len(defs) == 0 {
		return nil
	}
	if len(defs) > model.MaxThresholds {
		b.errf(0, "too many thresholds (max %d)", model.MaxThresholds)
		return nil
	}
	out := make([]model.Threshold, 0, len(defs))
	for i, def := range defs {
		if def == nil {
			b.errf(0, "thresholds[%d]: empty entry", i)
			continue
		}
		threshold, err := parseYAMLThreshold(def)
		if err != nil {
			b.errf(0, "thresholds[%d]: %v", i, err)
			continue
		}
		out = append(out, threshold)
	}
	return out
}

func parseYAMLThreshold(def *yamlThreshold) (model.Threshold, error) {
	threshold := model.Threshold{
		Scope:       def.Scope,
		Name:        strings.TrimSpace(def.Name),
		Stat:        def.Stat,
		Op:          def.Op,
		AbortOnFail: def.AbortOnFail,
	}
	comparators := []comparator{
		{"lt", def.Lt},
		{"lte", def.Lte},
		{"gt", def.Gt},
		{"gte", def.Gte},
	}
	if def.Op != "" || def.Value != nil {
		comparators = append(comparators, comparator{strings.TrimSpace(def.Op), def.Value})
	}
	var selected []comparator
	for _, candidate := range comparators {
		if candidate.value != nil {
			selected = append(selected, candidate)
		}
	}
	if len(selected) != 1 {
		return model.Threshold{}, fmt.Errorf("must set exactly one of op+value/lt/lte/gt/gte")
	}
	if selected[0].op == "" {
		return model.Threshold{}, fmt.Errorf("op is required with value")
	}
	threshold.Op = selected[0].op
	threshold.Value = *selected[0].value
	if raw := strings.TrimSpace(def.DelayAbortEval); raw != "" {
		delay, err := time.ParseDuration(raw)
		if err != nil {
			return model.Threshold{}, fmt.Errorf("delay_abort_eval: %v", err)
		}
		if delay < 0 || delay%time.Second != 0 || delay > time.Hour {
			return model.Threshold{}, fmt.Errorf("delay_abort_eval must be whole seconds between 0 and 3600")
		}
		threshold.DelayAbortEvalSeconds = int(delay / time.Second)
	}
	threshold.Normalize()
	if err := threshold.Validate(); err != nil {
		return model.Threshold{}, err
	}
	return threshold, nil
}
