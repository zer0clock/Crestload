package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serveMux(mux *http.ServeMux, method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestNewMuxEndpoints(t *testing.T) {
	mux := newMux(4)
	cases := []struct {
		method     string
		path       string
		wantStatus int
		wantBody   string
	}{
		{method: http.MethodGet, path: "/health", wantStatus: 200, wantBody: "xxxx"},
		{method: http.MethodGet, path: "/api/products", wantStatus: 200, wantBody: "\"items\""},
		{method: http.MethodGet, path: "/api/products/p9", wantStatus: 200, wantBody: "\"p9\""},
		{method: http.MethodPost, path: "/api/login", wantStatus: 200, wantBody: "token-1"},
		{method: http.MethodPost, path: "/api/cart", wantStatus: 201, wantBody: "\"ok\":true"},
		{method: http.MethodPost, path: "/api/orders", wantStatus: 201, wantBody: "order-1"},
		{method: http.MethodPost, path: "/v1/login", wantStatus: 200, wantBody: "token-1"},
		{method: http.MethodPost, path: "/v1/logout", wantStatus: 204, wantBody: ""},
		{method: http.MethodGet, path: "/v1/products", wantStatus: 200, wantBody: "\"items\""},
		{method: http.MethodGet, path: "/v1/products/p1", wantStatus: 200, wantBody: "\"p1\""},
		{method: http.MethodPost, path: "/v1/cart", wantStatus: 201, wantBody: "\"ok\":true"},
		{method: http.MethodGet, path: "/v1/checkout/preview", wantStatus: 200, wantBody: "\"ok\":true"},
		{method: http.MethodPost, path: "/v1/orders", wantStatus: 201, wantBody: "order-1"},
		{method: http.MethodGet, path: "/v1/orders/o2", wantStatus: 200, wantBody: "o2"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := serveMux(mux, tc.method, tc.path)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("body = %q, want substring %q", rec.Body.String(), tc.wantBody)
			}
		})
	}

	health := serveMux(mux, http.MethodGet, "/health")
	if got := health.Header().Get("Content-Length"); got != "4" {
		t.Fatalf("health Content-Length = %q, want 4", got)
	}
	if got := health.Header().Get("Content-Type"); got != "text/plain" {
		t.Fatalf("health Content-Type = %q", got)
	}
	login := serveMux(mux, http.MethodPost, "/api/login")
	if cookie := login.Result().Cookies(); len(cookie) != 1 || cookie[0].Name != "session" {
		t.Fatalf("login cookies = %v, want session cookie", cookie)
	}
	starlarkLogin := serveMux(mux, http.MethodPost, "/v1/login")
	if cookie := starlarkLogin.Result().Cookies(); len(cookie) != 1 || cookie[0].Value != "demo" {
		t.Fatalf("v1 login cookies = %v, want demo session", cookie)
	}
}

func TestNewMuxNegativeBodySize(t *testing.T) {
	mux := newMux(-5)
	rec := serveMux(mux, http.MethodGet, "/health")
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("health = %d %q, want empty 200", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Length"); got != "0" {
		t.Fatalf("Content-Length = %q, want 0", got)
	}
}

func TestWriteJSONVariants(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, 201, "plain")
	if rec.Code != 201 || rec.Body.String() != "plain" {
		t.Fatalf("string body = %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}

	rec = httptest.NewRecorder()
	writeJSON(rec, 200, []byte("{\"a\":1}"))
	if rec.Body.String() != "{\"a\":1}" {
		t.Fatalf("byte body = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	writeJSON(rec, 202, map[string]int{"n": 1})
	if rec.Body.String() != "{\"n\":1}" {
		t.Fatalf("map body = %q", rec.Body.String())
	}
}

func TestToJSONError(t *testing.T) {
	if got := toJSON(make(chan int)); got != "{}" {
		t.Fatalf("toJSON(chan) = %q, want {}", got)
	}
	if got := toJSON(map[string]int{"n": 2}); got != "{\"n\":2}" {
		t.Fatalf("toJSON(map) = %q", got)
	}
}

func TestSignalContextDefault(t *testing.T) {
	ctx, stop := signalContext()
	if ctx.Err() != nil {
		t.Fatalf("signal context canceled before stop: %v", ctx.Err())
	}
	stop()
	if ctx.Err() == nil {
		t.Fatal("signal context not canceled after stop")
	}
}
