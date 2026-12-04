package engine

import (
	"context"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type benchHost struct{ *stubHost }

func (benchHost) Do(_ context.Context, req *exec.HTTPRequest) *exec.HTTPResponse {
	return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
}

func BenchmarkRequestBuild(b *testing.B) {
	tmpl := func(s string) *scenario.Template {
		v, err := scenario.CompileTemplate(s)
		if err != nil {
			b.Fatal(err)
		}
		return v
	}
	hdr := map[string]*scenario.Template{"Content-Type": tmpl("application/json")}
	host := benchHost{newStubHost()}
	x := yamlExecutor{host: host, factory: &YAMLFactory{scn: &scenario.Scenario{Headers: hdr}, baseURL: "http://127.0.0.1:18080"}}
	b.Run("HTTP", func(b *testing.B) {
		step := scenario.RequestStep{Name: "ping", URL: tmpl("/ping"), Method: "GET"}
		for b.Loop() {
			if _, err := x.execRequest(b.Context(), &step); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("WS", func(b *testing.B) {
		step := scenario.ProtocolStep{Name: "echo", WebSocket: &scenario.WebSocketStep{URL: tmpl("ws://127.0.0.1:18080/ws"), Send: tmpl("hello-loadtarget"), Reuse: true}}
		for b.Loop() {
			var req exec.ProtocolRequest
			if err := x.buildWebSocket(b.Context(), &req, &step); err != nil {
				b.Fatal(err)
			}
		}
	})
}
