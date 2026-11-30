package importer

import (
	"fmt"
	"strings"
)

// FromCurl imports one cURL command as a single-request v1 scenario.
func FromCurl(command string) ([]byte, error) {
	tokens, err := splitShell(command)
	if err != nil {
		return nil, err
	}
	if len(tokens) > 0 && strings.EqualFold(tokens[0], "curl") {
		tokens = tokens[1:]
	}
	method := "GET"
	rawURL := ""
	var headers []string
	var bodies []string
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		switch token {
		case "-X", "--request":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("curl: %s needs a value", token)
			}
			i++
			method = strings.ToUpper(tokens[i])
		case "-H", "--header":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("curl: %s needs a value", token)
			}
			i++
			headers = append(headers, tokens[i])
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("curl: %s needs a value", token)
			}
			i++
			bodies = append(bodies, tokens[i])
		case "--url":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("curl: %s needs a value", token)
			}
			i++
			rawURL = tokens[i]
		case "-k", "--insecure", "-s", "-sS", "-L", "--location", "-i", "--include", "-v", "--verbose":
			continue
		case "--compressed":
			continue
		default:
			if strings.HasPrefix(token, "-") {
				// Unknown option: fail loudly instead of silently importing wrong data.
				return nil, fmt.Errorf("curl: unsupported option %q", token)
			}
			if rawURL == "" {
				rawURL = token
			}
		}
	}
	if rawURL == "" {
		return nil, fmt.Errorf("curl: no URL found")
	}
	origin, pathWithQuery, err := splitOrigin(rawURL)
	if err != nil {
		return nil, err
	}
	request := map[string]any{
		"name":   method + " " + pathOnly(pathWithQuery),
		"method": method,
		"path":   pathWithQuery,
	}
	headerMap := map[string]any{}
	for _, header := range headers {
		name, value, ok := strings.Cut(header, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, fmt.Errorf("curl: invalid header %q", header)
		}
		headerMap[name] = strings.TrimSpace(value)
	}
	if len(headerMap) > 0 {
		request["headers"] = headerMap
	}
	if len(bodies) > 0 {
		request["body"] = strings.Join(bodies, "&")
	}
	scenario := map[string]any{
		"version":  1,
		"name":     "imported-curl",
		"defaults": map[string]any{"base_url": origin, "timeout_ms": 10000},
		"flows":    []any{map[string]any{"name": "curl", "weight": 1, "steps": []any{map[string]any{"request": request}}}},
	}
	return marshalScenario(FormatCurl, scenario), nil
}

// splitShell splits a command line honoring single/double quotes and escapes.
func splitShell(input string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	quote := rune(0)
	escaped := false
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, char := range input {
		if escaped {
			current.WriteRune(char)
			escaped = false
			continue
		}
		if char == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
				continue
			}
			current.WriteRune(char)
			continue
		}
		switch char {
		case '\'', '"':
			quote = char
		case ' ', '\t', '\n', '\r':
			flush()
		default:
			current.WriteRune(char)
		}
	}
	if escaped || quote != 0 {
		return nil, fmt.Errorf("curl: unterminated quote or escape")
	}
	flush()
	return tokens, nil
}
