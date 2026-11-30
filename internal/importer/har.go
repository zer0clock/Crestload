package importer

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"
)

type harFile struct {
	Log struct {
		Entries []struct {
			Request struct {
				Method  string `json:"method"`
				URL     string `json:"url"`
				Headers []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"headers"`
				PostData *struct {
					Text string `json:"text"`
				} `json:"postData"`
			} `json:"request"`
		} `json:"entries"`
	} `json:"log"`
}

var staticExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".webp": true,
	".css": true, ".js": true, ".map": true, ".woff": true, ".woff2": true, ".ttf": true,
	".ico": true, ".mp4": true, ".webm": true, ".pdf": true,
}

var skipHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true, "connection": true,
	"accept-encoding": true,
}

// FromHAR imports a HAR export as a v1 scenario with one flow of unique
// non-static requests.
func FromHAR(source []byte) ([]byte, error) {
	var har harFile
	if err := json.Unmarshal(source, &har); err != nil {
		return nil, fmt.Errorf("parse HAR: %w", err)
	}
	if len(har.Log.Entries) == 0 {
		return nil, fmt.Errorf("HAR has no entries")
	}
	baseURL := ""
	seen := map[string]bool{}
	used := map[string]int{}
	steps := make([]any, 0, len(har.Log.Entries))
	for _, entry := range har.Log.Entries {
		req := entry.Request
		method := strings.ToUpper(strings.TrimSpace(req.Method))
		rawURL := strings.TrimSpace(req.URL)
		if method == "" || rawURL == "" {
			continue
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Host == "" {
			continue
		}
		extension := strings.ToLower(path.Ext(parsed.Path))
		if staticExtensions[extension] {
			continue
		}
		key := method + " " + parsed.RequestURI()
		if seen[key] {
			continue
		}
		seen[key] = true
		if baseURL == "" {
			baseURL = parsed.Scheme + "://" + parsed.Host
		}
		request := map[string]any{
			"name":   uniqueName(used, method+" "+parsed.Path),
			"method": method,
			"path":   parsed.RequestURI(),
		}
		headers := map[string]any{}
		for _, header := range req.Headers {
			lower := strings.ToLower(strings.TrimSpace(header.Name))
			if lower == "" || skipHeaders[lower] {
				continue
			}
			headers[header.Name] = header.Value
		}
		if len(headers) > 0 {
			request["headers"] = headers
		}
		if req.PostData != nil && strings.TrimSpace(req.PostData.Text) != "" {
			request["body"] = req.PostData.Text
		}
		steps = append(steps, map[string]any{"request": request})
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("HAR has no importable requests (everything looked static)")
	}
	scenario := map[string]any{
		"version":  1,
		"name":     "imported-har",
		"defaults": map[string]any{"base_url": baseURL, "timeout_ms": 10000},
		"flows":    []any{map[string]any{"name": "har", "weight": 1, "steps": steps}},
	}
	return marshalScenario(FormatHAR, scenario), nil
}
