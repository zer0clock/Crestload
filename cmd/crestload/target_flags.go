package main

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/model"
)

// parseTargetMetrics parses "name=expr,name2=expr2" into a sampling config.
func parseTargetMetrics(rawURL, spec string, interval time.Duration) (*model.TargetMetricsConfig, error) {
	rawURL = strings.TrimSpace(rawURL)
	spec = strings.TrimSpace(spec)
	if rawURL == "" && spec == "" {
		return nil, nil
	}
	if rawURL == "" || spec == "" {
		return nil, fmt.Errorf("--prometheus-url and --prometheus-metrics must be set together")
	}
	cfg := &model.TargetMetricsConfig{URL: rawURL, IntervalSeconds: int(interval / time.Second)}
	parts := strings.Split(spec, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("--prometheus-metrics contains an empty entry")
		}
		name, expr, ok := strings.Cut(part, "=")
		name = strings.TrimSpace(name)
		expr = strings.TrimSpace(expr)
		if !ok || name == "" || expr == "" {
			return nil, fmt.Errorf("--prometheus-metrics: invalid entry %q (want name=expr)", part)
		}
		cfg.Queries = append(cfg.Queries, model.TargetMetricQuery{Name: name, Query: expr})
	}
	return cfg, nil
}
