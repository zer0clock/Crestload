package engine

import (
	"strings"
	"testing"
)

func TestResolveWSURL(t *testing.T) {
	cases := []struct {
		name string
		base string
		raw  string
		want string
		err  string
	}{
		{"empty base absolute", "", "ws://old/ws", "ws://old/ws", ""},
		{"empty base relative", "", "/ws", "", "not an absolute"},
		{"empty raw", "", "", "", "not an absolute"},
		{"empty base http", "", "http://old/ws", "", "not an absolute"},
		{"empty base parse error", "", "ws://[::1", "", "websocket url"},
		{"origin override", "ws://new:9000", "ws://old:1/ws?x=1#f", "ws://new:9000/ws?x=1#f", ""},
		{"wss wins", "wss://new:9443/", "ws://old/ws", "wss://new:9443/ws", ""},
		{"userinfo cleared", "ws://new", "ws://user:pass@old/ws", "ws://new/ws", ""},
		{"ipv6 base", "ws://[::1]:9000", "ws://old/ws", "ws://[::1]:9000/ws", ""},
		{"query only", "ws://new", "ws://old?x=1", "ws://new?x=1", ""},
		{"bad base scheme", "http://new", "ws://old/ws", "", "invalid ws_base_url"},
		{"bad base parse", "ws://[::1", "ws://old/ws", "", "invalid ws_base_url"},
		{"bad base host", "ws://", "ws://old/ws", "", "invalid ws_base_url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveWSURL(tc.base, tc.raw)
			if tc.err == "" {
				if err != nil || got != tc.want {
					t.Fatalf("resolveWSURL(%q, %q) = %q, %v; want %q", tc.base, tc.raw, got, err, tc.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("resolveWSURL(%q, %q) = %q, %v; want error %q", tc.base, tc.raw, got, err, tc.err)
			}
		})
	}
}
