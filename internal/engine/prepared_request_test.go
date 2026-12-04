package engine

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestPreparedRequestReplaysBodyAndCookies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil || string(b) != "body" {
			t.Errorf("body=%q err=%v", b, err)
		}
		http.SetCookie(w, &http.Cookie{Name: "token", Value: "next"})
		_, _ = io.WriteString(w, r.Header.Get("Cookie"))
	}))
	defer srv.Close()
	host := newVUHost(newCovEngine(t, loadCfg(t), newDeepRecorder()), 1)
	req := &exec.HTTPRequest{Method: "POST", URL: srv.URL, Body: []byte("body"), CaptureBody: true}
	var err error
	req.Prepared, err = wireRequest(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range []string{"", "token=next", "token=next"} {
		r := host.Do(t.Context(), req)
		if r.Outcome != model.OutcomeSuccess || string(r.Body) != cookie {
			t.Fatalf("response=%+v want cookie %q", r, cookie)
		}
	}
	if req.Prepared.Header.Get("Cookie") != "" {
		t.Fatal("cookie leaked into shared header")
	}
}

func TestWSRenderedRequestCache(t *testing.T) {
	x := newCovExecutor(t, &scenario.Scenario{}, newStubHost())
	step := &scenario.ProtocolStep{Name: "echo", WebSocket: &scenario.WebSocketStep{URL: mustTpl(t, "ws://localhost/{{path}}"), Send: mustTpl(t, "hello")}}
	build := func() *exec.WebSocketRequest {
		var req exec.ProtocolRequest
		if err := x.buildWebSocket(t.Context(), &req, step); err != nil {
			t.Fatal(err)
		}
		return req.WebSocket
	}
	x.host.Vars()["path"] = "first"
	first := build()
	if build() != first {
		t.Fatal("literal payload and unchanged URL should be reused")
	}
	x.host.Vars()["path"] = "second"
	if r := build(); r.URL != "ws://localhost/second" || r == first {
		t.Fatal(r.URL)
	}
	for _, field := range []string{"headers", "payload"} {
		dynamic := *step.WebSocket
		dynamic.URL = mustTpl(t, "ws://localhost/fixed")
		dynamic.Headers = nil
		endpoint := *step
		endpoint.WebSocket = &dynamic
		step = &endpoint
		if field == "headers" {
			dynamic.Headers = map[string]*scenario.Template{"Token": mustTpl(t, "{{path}}")}
		} else {
			dynamic.Send = mustTpl(t, "{{path}}")
		}
		for _, v := range []string{"a", "b"} {
			x.host.Vars()["path"] = v
			r := build()
			if field == "headers" && r.Headers["Token"] != v || field == "payload" && string(r.Payload) != v {
				t.Fatal(r)
			}
		}
	}
}

func TestWSHeaderConsumers(t *testing.T) {
	for _, tc := range []struct {
		step scenario.ProtocolStep
		want bool
	}{
		{scenario.ProtocolStep{}, false},
		{scenario.ProtocolStep{Extractors: []scenario.Extractor{{Kind: scenario.ExtractHeader}}}, true},
		{scenario.ProtocolStep{Assertions: []scenario.Assertion{{Kind: scenario.AssertHeaderEquals}}}, true},
		{scenario.ProtocolStep{Assertions: []scenario.Assertion{{Kind: scenario.AssertBodyContains}}}, false},
	} {
		if usesResponseHeaders(&tc.step) != tc.want {
			t.Fatalf("step %+v, want %v", tc.step, tc.want)
		}
	}
}
