package importer

import (
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

// FromOpenAPI imports an OpenAPI 3 document as a v2 scenario: one endpoint and
// one single-step transaction per operation.
func FromOpenAPI(source []byte) ([]byte, error) {
	var document map[string]any
	if err := yaml.Unmarshal(source, &document); err != nil {
		return nil, fmt.Errorf("parse OpenAPI: %w", err)
	}
	if _, ok := document["paths"]; !ok {
		return nil, fmt.Errorf("OpenAPI document has no paths")
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok || len(paths) == 0 {
		return nil, fmt.Errorf("OpenAPI paths must be a non-empty mapping")
	}
	baseURL := openAPIBaseURL(document)
	usedEndpoints := map[string]int{}
	usedTransactions := map[string]int{}
	endpoints := make([]any, 0, len(paths))
	transactions := make([]any, 0, len(paths))
	for _, pathKey := range sortedKeys(paths) {
		operations, ok := paths[pathKey].(map[string]any)
		if !ok {
			continue
		}
		for _, method := range sortedKeys(operations) {
			methodUpper := strings.ToUpper(method)
			switch methodUpper {
			case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
			default:
				continue
			}
			operation, _ := operations[method].(map[string]any)
			name := operationName(operation, methodUpper, pathKey)
			endpointName := uniqueName(usedEndpoints, name)
			txName := uniqueName(usedTransactions, name)
			endpoints = append(endpoints, map[string]any{
				"name":     endpointName,
				"protocol": "http",
				"http": map[string]any{
					"method": methodUpper,
					"path":   pathKey,
				},
			})
			transactions = append(transactions, map[string]any{
				"name":   txName,
				"weight": 1,
				"steps":  []any{map[string]any{"endpoint": endpointName}},
			})
		}
	}
	if len(endpoints) == 0 {
		return nil, fmt.Errorf("OpenAPI document has no HTTP operations")
	}
	scenario := map[string]any{
		"version":      2,
		"name":         "imported-openapi",
		"defaults":     map[string]any{"base_url": baseURL, "timeout_ms": 10000},
		"endpoints":    endpoints,
		"transactions": transactions,
	}
	return marshalScenario(FormatOpenAPI, scenario), nil
}

// openAPIBaseURL returns servers[0].url when it is a usable origin.
func openAPIBaseURL(document map[string]any) string {
	servers, ok := document["servers"].([]any)
	if !ok || len(servers) == 0 {
		return "http://127.0.0.1:8080"
	}
	server, ok := servers[0].(map[string]any)
	if !ok {
		return "http://127.0.0.1:8080"
	}
	raw, ok := server["url"].(string)
	if !ok {
		return "http://127.0.0.1:8080"
	}
	if parsed, err := url.Parse(strings.TrimSpace(raw)); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
		return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/")
	}
	return "http://127.0.0.1:8080"
}

// operationName prefers operationId, then "METHOD /path".
func operationName(operation map[string]any, method, path string) string {
	if operation != nil {
		if id, ok := operation["operationId"].(string); ok && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	return method + " " + path
}
