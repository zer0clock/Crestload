// Command mockapi is a tiny local target used by the examples and benchmarks.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// Injectable package hooks; tests replace them to control the listener and the
// shutdown signal without touching the real process or a fixed port.
var (
	stdout        io.Writer = os.Stdout
	stderr        io.Writer = os.Stderr
	osExit                  = os.Exit
	netListen               = net.Listen
	signalContext           = func() (context.Context, context.CancelFunc) {
		return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	}
)

func realMain(args []string, out, errOut io.Writer) int {
	opts, err := buildOptions(args, errOut)
	if err != nil {
		return 2
	}
	ctx, stop := signalContext()
	defer stop()
	if err := serve(ctx, opts, out); err != nil {
		fmt.Fprintln(errOut, "error:", err)
		return 1
	}
	return 0
}

// options is the resolved mockapi configuration.
type options struct {
	listen   string
	bodySize int
	delay    time.Duration
}

func buildOptions(args []string, errOut io.Writer) (options, error) {
	fs := flag.NewFlagSet("mockapi", flag.ContinueOnError)
	fs.SetOutput(errOut)
	listen := fs.String("listen", "127.0.0.1:8080", "listen address")
	bodySize := fs.Int("body-size", 512, "response body size for /health")
	delayMS := fs.Int("delay-ms", 0, "delay every response by this many milliseconds (reproduces client timeouts)")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	size := *bodySize
	if size < 0 {
		size = 0
	}
	delay := *delayMS
	if delay < 0 {
		delay = 0
	}
	return options{listen: *listen, bodySize: size, delay: time.Duration(delay) * time.Millisecond}, nil
}

// serve listens and serves until ctx is canceled or the server fails.
func serve(ctx context.Context, opts options, out io.Writer) error {
	ln, err := netListen("tcp", opts.listen)
	if err != nil {
		return err
	}
	defer ln.Close()
	server := &http.Server{
		Handler:           withDelay(newMux(opts.bodySize), opts.delay),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(ln) }()
	fmt.Fprintln(out, "mockapi listening on", opts.listen, "body:", opts.bodySize)
	select {
	case <-ctx.Done():
		_ = server.Close()
		return serveResult(<-errCh)
	case err := <-errCh:
		return serveResult(err)
	}
}

// serveResult maps the Server.Serve outcome to the process exit error. A
// deliberate Close (context cancellation) reports ErrServerClosed, not a fault.
func serveResult(err error) error {
	if err == nil || err == http.ErrServerClosed {
		return nil
	}
	return err
}

// withDelay sleeps before serving each request. Pointing a load test at a
// delayed target makes every request exceed the client timeout, which is how
// the generator's connection churn and port exhaustion are reproduced.
func withDelay(next http.Handler, delay time.Duration) http.Handler {
	if delay <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(delay):
		}
		next.ServeHTTP(w, r)
	})
}

// newMux builds the example endpoints. bodySize is the /health response size.
func newMux(bodySize int) *http.ServeMux {
	if bodySize < 0 {
		bodySize = 0
	}
	body := strings.Repeat("x", bodySize)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = io.WriteString(w, body)
	})
	mux.HandleFunc("GET /api/products", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, `{"items":[{"id":"p1"},{"id":"p2"}]}`)
	})
	mux.HandleFunc("GET /api/products/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"id": r.PathValue("id"), "name": "demo"})
	})
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "demo", Path: "/"})
		writeJSON(w, 200, `{"data":{"token":"token-1"}}`)
	})
	mux.HandleFunc("POST /api/cart", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 201, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/orders", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 201, map[string]any{"data": map[string]any{"order_id": "order-1"}})
	})
	// Starlark example endpoints.
	mux.HandleFunc("POST /v1/login", func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "demo", Path: "/"})
		writeJSON(w, 200, `{"data":{"token":"token-1"}}`)
	})
	mux.HandleFunc("POST /v1/logout", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v1/products", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, `{"data":{"items":[{"id":"p1"},{"id":"p2"}]}}`)
	})
	mux.HandleFunc("GET /v1/products/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": map[string]any{"id": r.PathValue("id")}})
	})
	mux.HandleFunc("POST /v1/cart", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 201, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /v1/checkout/preview", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /v1/orders", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 201, map[string]any{"data": map[string]any{"order_id": "order-1"}})
	})
	mux.HandleFunc("GET /v1/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": map[string]any{"order_id": r.PathValue("id")}})
	})
	return mux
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
