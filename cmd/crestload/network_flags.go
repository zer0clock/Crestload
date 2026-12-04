package main

import (
	"fmt"
	"strconv"
	"strings"

	"crestload/internal/model"
)

// parseBaseURLs parses "url=weight,url2,..." into weighted targets.
func parseBaseURLs(spec string) ([]model.BaseURLTarget, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	parts := strings.Split(spec, ",")
	targets := make([]model.BaseURLTarget, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("--base-urls contains an empty entry")
		}
		target := model.BaseURLTarget{URL: part, Weight: 1}
		if urlPart, weightPart, ok := strings.Cut(part, "="); ok {
			target.URL = strings.TrimSpace(urlPart)
			weight, err := strconv.Atoi(strings.TrimSpace(weightPart))
			if err != nil || weight <= 0 {
				return nil, fmt.Errorf("--base-urls: invalid weight in %q", part)
			}
			target.Weight = weight
		}
		if target.URL == "" {
			return nil, fmt.Errorf("--base-urls: empty URL in %q", part)
		}
		targets = append(targets, target)
	}
	if len(targets) > 50 {
		return nil, fmt.Errorf("--base-urls: too many targets (max 50)")
	}
	return targets, nil
}
