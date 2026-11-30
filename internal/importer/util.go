package importer

import (
	"fmt"
	"net/url"
	"strings"
)

// splitOrigin splits an absolute URL into origin and request URI.
func splitOrigin(raw string) (string, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", "", fmt.Errorf("URL %q must use http or https", raw)
	}
	if parsed.Host == "" {
		return "", "", fmt.Errorf("URL %q has no host", raw)
	}
	return parsed.Scheme + "://" + parsed.Host, parsed.RequestURI(), nil
}

// pathOnly drops the query string from a request URI.
func pathOnly(uri string) string {
	if index := strings.IndexAny(uri, "?#"); index >= 0 {
		return uri[:index]
	}
	if uri == "" {
		return "/"
	}
	return uri
}
