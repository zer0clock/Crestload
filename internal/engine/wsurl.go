package engine

import (
	"fmt"
	"net/url"
	"strings"
)

// resolveWSURL applies the run-level WebSocket origin override to one rendered
// endpoint URL. The endpoint path, query and fragment always come from the
// scenario; ws_base_url only decides the scheme, host and port.
func resolveWSURL(base, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("websocket url %q: %w", raw, err)
	}
	if (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		return "", fmt.Errorf("websocket url %q is not an absolute ws(s) URL", raw)
	}
	if base == "" {
		return raw, nil
	}
	b, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("invalid ws_base_url %q: %w", base, err)
	}
	if (b.Scheme != "ws" && b.Scheme != "wss") || b.Host == "" {
		return "", fmt.Errorf("invalid ws_base_url %q", base)
	}
	u.Scheme = b.Scheme
	u.Host = b.Host
	u.User = nil
	return u.String(), nil
}
