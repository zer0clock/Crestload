package engine

import (
	"context"
	"strings"
	"testing"
)

func newWSBaseExecutor(t *testing.T, env func(string) string, wsBase string) (*yamlExecutor, *protoStubHost) {
	t.Helper()
	scn := parseV2(t, `version: 2
name: wsbase
endpoints:
  - name: ping
    protocol: websocket
    websocket:
      url: "{{env.WS_PATH}}"
      send: hi
      expect: {body_contains: hi}
transactions:
  - name: t
    steps: [{endpoint: ping}]
`)
	cfg := loadCfg(t)
	f := NewYAMLFactory(scn, cfg, env, "run-wsbase", "http://base.test")
	f.SetWSBaseURL(wsBase)
	host := newProtoStubHost()
	ex, err := f.NewVU(1, host)
	if err != nil {
		t.Fatalf("NewVU: %v", err)
	}
	return ex.(*yamlExecutor), host
}

func TestYAMLProtocolWebSocketWSBaseOverride(t *testing.T) {
	ex, host := newWSBaseExecutor(t, func(string) string { return "ws://old:1/ws?mode=fixed" }, "wss://target.test:9443/")
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	if len(host.protocolReqs) != 1 {
		t.Fatalf("requests = %d", len(host.protocolReqs))
	}
	req := host.protocolReqs[0]
	if req.WebSocket == nil || req.WebSocket.URL != "wss://target.test:9443/ws?mode=fixed" {
		t.Fatalf("url = %+v", req.WebSocket)
	}
}

func TestYAMLProtocolWebSocketWSBaseErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		env    func(string) string
		wsBase string
		want   string
	}{
		{"relative url", func(string) string { return "/ws" }, "ws://target.test", "not an absolute"},
		{"bad base", func(string) string { return "ws://target.test/ws" }, "http://target.test", "invalid ws_base_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ex, host := newWSBaseExecutor(t, tc.env, tc.wsBase)
			err := ex.Iterate(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("iterate err = %v, want %q", err, tc.want)
			}
			if len(host.protocolReqs) != 0 {
				t.Fatalf("protocol requests = %d", len(host.protocolReqs))
			}
		})
	}
}
