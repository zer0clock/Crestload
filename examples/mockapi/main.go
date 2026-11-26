// Command mockapi is a tiny local target used by the examples and benchmarks.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "listen address")
	bodySize := flag.Int("body-size", 512, "response body size for /health")
	flag.Parse()
	if *bodySize < 0 {
		*bodySize = 0
	}
	body := strings.Repeat("x", *bodySize)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = io.WriteString(w, body)
	})
	mux.HandleFunc("GET /api/products", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"items":[{"id":"p1"},{"id":"p2"}]}`)
	})
	mux.HandleFunc("GET /api/products/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"id": r.PathValue("id"), "name": "demo"})
	})
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "demo", Path: "/"})
		writeJSON(w, 200, `{"data":{"token":"token-1"}}`)
	})
	mux.HandleFunc("POST /api/cart", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/orders", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, map[string]any{"data": map[string]any{"order_id": "order-1"}})
	})
	// Starlark example endpoints.
	mux.HandleFunc("POST /v1/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "demo", Path: "/"})
		writeJSON(w, 200, `{"data":{"token":"token-1"}}`)
	})
	mux.HandleFunc("POST /v1/logout", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v1/products", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"data":{"items":[{"id":"p1"},{"id":"p2"}]}}`)
	})
	mux.HandleFunc("GET /v1/products/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": map[string]any{"id": r.PathValue("id")}})
	})
	mux.HandleFunc("POST /v1/cart", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /v1/checkout/preview", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /v1/orders", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, map[string]any{"data": map[string]any{"order_id": "order-1"}})
	})
	mux.HandleFunc("GET /v1/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": map[string]any{"order_id": r.PathValue("id")}})
	})
	server := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		fmt.Println("mockapi listening on", *listen, "body:", *bodySize)
		_ = server.ListenAndServe()
	}()
	<-ctx.Done()
	_ = server.Close()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	switch x := v.(type) {
	case string:
		_, _ = io.WriteString(w, x)
	case []byte:
		_, _ = w.Write(x)
	default:
		_, _ = fmt.Fprint(w, toJSON(v))
	}
}

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
