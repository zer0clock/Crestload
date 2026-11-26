package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMainExitCode(t *testing.T) {
	var code int
	hook(t, &osExit, func(got int) { code = got })
	var out, errOut bytes.Buffer
	hook(t, &stdout, io.Writer(&out))
	hook(t, &stderr, io.Writer(&errOut))
	oldArgs := os.Args
	os.Args = []string{"mockapi", "-bad"}
	t.Cleanup(func() { os.Args = oldArgs })

	main()

	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "flag provided but not defined") {
		t.Fatalf("stderr = %q, want flag error", errOut.String())
	}
}

func TestRealMainFlagError(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := realMain([]string{"-bad"}, &out, &errOut); code != 2 {
		t.Fatalf("realMain(-bad) = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "flag provided but not defined") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestBuildOptions(t *testing.T) {
	var buf bytes.Buffer
	opts, err := buildOptions(nil, &buf)
	if err != nil || opts.listen != "127.0.0.1:8080" || opts.bodySize != 512 {
		t.Fatalf("buildOptions(default) = %+v, %v", opts, err)
	}
	opts, err = buildOptions([]string{"-listen", "127.0.0.1:9999", "-body-size", "7"}, &buf)
	if err != nil || opts.listen != "127.0.0.1:9999" || opts.bodySize != 7 {
		t.Fatalf("buildOptions(explicit) = %+v, %v", opts, err)
	}
	opts, err = buildOptions([]string{"-body-size", "-3"}, &buf)
	if err != nil || opts.bodySize != 0 {
		t.Fatalf("buildOptions(negative) = %+v, %v; want clamped to 0", opts, err)
	}
	if _, err := buildOptions([]string{"-bad"}, &buf); err == nil {
		t.Fatal("buildOptions(-bad) = nil error, want parse error")
	}
}

func TestRealMainListenError(t *testing.T) {
	hook(t, &netListen, func(string, string) (net.Listener, error) { return nil, io.ErrClosedPipe })
	var out, errOut bytes.Buffer
	if code := realMain(nil, &out, &errOut); code != 1 {
		t.Fatalf("realMain(listen error) = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "error:") || !strings.Contains(errOut.String(), "closed pipe") {
		t.Fatalf("stderr = %q, want listen error", errOut.String())
	}
}

func TestRealMainServeAndCancel(t *testing.T) {
	listenerCh := make(chan net.Listener, 1)
	hook(t, &netListen, func(string, string) (net.Listener, error) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err == nil {
			listenerCh <- ln
		}
		return ln, err
	})
	ctx, cancel := context.WithCancel(context.Background())
	hook(t, &signalContext, func() (context.Context, context.CancelFunc) { return ctx, cancel })
	var out, errOut bytes.Buffer
	codeCh := make(chan int, 1)
	go func() { codeCh <- realMain([]string{"-body-size", "8"}, &out, &errOut) }()

	ln := <-listenerCh
	body := waitBody(t, "http://"+ln.Addr().String()+"/health")
	if body != "xxxxxxxx" {
		t.Fatalf("health body = %q, want 8 x's", body)
	}
	cancel()
	if code := <-codeCh; code != 0 {
		t.Fatalf("realMain = %d, want 0 (stderr=%q)", code, errOut.String())
	}
	if !strings.Contains(out.String(), "mockapi listening on 127.0.0.1:8080 body: 8") {
		t.Fatalf("stdout = %q", out.String())
	}
}

func waitBody(t *testing.T, url string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			data, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil {
				return string(data)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("GET %s never succeeded", url)
	return ""
}

func TestServeListenError(t *testing.T) {
	hook(t, &netListen, func(string, string) (net.Listener, error) { return nil, io.ErrClosedPipe })
	if err := serve(context.Background(), options{}, io.Discard); err == nil {
		t.Fatal("serve(listen error) = nil, want error")
	}
}

func TestServeCanceledContext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	hook(t, &netListen, func(string, string) (net.Listener, error) { return ln, nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := serve(ctx, options{listen: "127.0.0.1:0"}, io.Discard); err != nil {
		t.Fatalf("serve(canceled) = %v, want nil", err)
	}
}

func TestServeServerError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = ln.Close()
	hook(t, &netListen, func(string, string) (net.Listener, error) { return ln, nil })
	err = serve(context.Background(), options{listen: "127.0.0.1:0"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("serve(closed listener) = %v, want closed error", err)
	}
}
