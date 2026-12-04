package main

import (
	"fmt"
	"os"
	"strings"

	"crestload/internal/model"
	"crestload/internal/threshold"
)

// stringList is a repeatable string flag (--threshold, --env, --var).
type stringList []string

func (l *stringList) String() string { return strings.Join(*l, ",") }

func (l *stringList) Set(value string) error {
	*l = append(*l, value)
	return nil
}

// parseKeyValues parses repeated KEY=VALUE flags.
func parseKeyValues(pairs []string) (map[string]string, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid KEY=VALUE %q", pair)
		}
		if len(key) > 128 || len(value) > 4096 {
			return nil, fmt.Errorf("%q key or value is too long", pair)
		}
		out[key] = value
	}
	return out, nil
}

// applyEnvValues exports KEY=VALUE pairs for {{env.X}} templates in the current
// process before the scenario is compiled.
func applyEnvValues(pairs []string) error {
	values, err := parseKeyValues(pairs)
	if err != nil {
		return err
	}
	for key, value := range values {
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set env %s: %w", key, err)
		}
	}
	return nil
}

// parseThresholdSpecs parses repeated --threshold flags into model thresholds.
func parseThresholdSpecs(specs []string) ([]model.Threshold, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	if len(specs) > model.MaxThresholds {
		return nil, fmt.Errorf("too many --threshold flags (max %d)", model.MaxThresholds)
	}
	out := make([]model.Threshold, 0, len(specs))
	for _, spec := range specs {
		parsed, err := threshold.ParseCLI(spec)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}
