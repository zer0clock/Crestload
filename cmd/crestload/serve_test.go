package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"crestload/internal/api"
	"crestload/internal/control"
	"crestload/internal/hostmon"
	"crestload/internal/model"
	"crestload/internal/store"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	return addr
}

func waitHealthy(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server at %s did not become healthy", url)
}

func seedInterruptedRun(t *testing.T, dataDir string) {
	t.Helper()
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	err = st.CreateRun(store.RunRecord{
		SchemaVersion: 1, RunID: "run_seed_1", Status: model.RunStatusRunning,
		StartedAt: time.Now().Add(-time.Hour),
	}, "version: 1")
	if err != nil {
		t.Fatalf("create interrupted run: %v", err)
	}
}

func startServe(t *testing.T, ctx context.Context, args []string) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmdServe(ctx, args) }()
	return done
}

func httpJSON(t *testing.T, method, url, body string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, url, err)
	}
	return resp, data
}

func TestCmdServeArgumentErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "flag parse error", args: []string{"-bad"}, wantErr: "flag provided but not defined"},
		{name: "listen parse error", args: []string{"-listen", "bad"}, wantErr: "listen address:"},
		{name: "store error", args: nil, wantErr: "store:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture(t)
			if tc.name == "store error" {
				blocker := writeTempFile(t, t.TempDir(), "blocker", "x")
				tc.args = []string{"-data-dir", blocker}
			}
			err := cmdServe(context.Background(), tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("cmdServe(%v) = %v, want error containing %q", tc.args, err, tc.wantErr)
			}
		})
	}
}

func TestCmdServeHookErrors(t *testing.T) {
	t.Run("manager error", func(t *testing.T) {
		capture(t)
		hook(t, &managerNew, func(*store.Store, *slog.Logger, *hostmon.Sampler) (*control.Manager, error) {
			return nil, errors.New("manager boom")
		})
		err := cmdServe(context.Background(), []string{"-data-dir", t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "manager boom") {
			t.Fatalf("cmdServe = %v, want manager boom", err)
		}
	})
	t.Run("api error", func(t *testing.T) {
		capture(t)
		hook(t, &apiNew, func(api.Options) (*api.Server, error) {
			return nil, errors.New("api boom")
		})
		err := cmdServe(context.Background(), []string{"-data-dir", t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "api boom") {
			t.Fatalf("cmdServe = %v, want api boom", err)
		}
	})
}

func TestCmdServeListenConflict(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer occupied.Close()
	capture(t)
	err = cmdServe(context.Background(), []string{"-listen", occupied.Addr().String(), "-data-dir", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "listen tcp") {
		t.Fatalf("cmdServe(conflict) = %v, want bind error", err)
	}
}

func TestCmdServeRecoverError(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer occupied.Close()
	hook(t, &recoverInterrupted, func(*store.Store, time.Time) ([]string, error) {
		return nil, errors.New("recover boom")
	})
	capture(t)
	err = cmdServe(context.Background(), []string{"-listen", occupied.Addr().String(), "-data-dir", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "listen tcp") {
		t.Fatalf("cmdServe = %v, want bind error", err)
	}
}

func TestCmdServeShutdownErrors(t *testing.T) {
	addr := freeAddr(t)
	hook(t, &managerShutdown, func(*control.Manager, context.Context) error { return errors.New("shutdown boom") })
	hook(t, &serverShutdown, func(*http.Server, context.Context) error { return errors.New("server boom") })
	out, errOut := capture(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := startServe(t, ctx, []string{"-listen", addr, "-data-dir", t.TempDir()})
	waitHealthy(t, "http://"+addr+"/api/v1/healthz")
	cancel()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "server boom") {
		t.Fatalf("cmdServe shutdown = %v, want server boom", err)
	}
	if !strings.Contains(out.String(), "web UI: http://"+addr) {
		t.Fatalf("stdout = %q, want web UI line", out.String())
	}
	if !strings.Contains(errOut.String(), "manager shutdown") {
		t.Fatalf("stderr = %q, want manager shutdown warning", errOut.String())
	}
}

func TestCmdServeAllowRemotePrefix(t *testing.T) {
	out, _ := capture(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := startServe(t, ctx, []string{"-listen", ":0", "--allow-remote", "-data-dir", t.TempDir()})
	time.Sleep(500 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("cmdServe(:0) = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "http://127.0.0.1:0") {
		t.Fatalf("stdout = %q, want prefixed loopback URL", out.String())
	}
}

const e2eDefaultsKey = "\"defaults\""

func TestCmdServeE2E(t *testing.T) {
	target := startTarget(t, 0)
	dataDir := t.TempDir()
	seedInterruptedRun(t, dataDir)
	addr := freeAddr(t)
	base := "http://" + addr
	out, errOut := capture(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := startServe(t, ctx, []string{"-listen", addr, "-data-dir", dataDir})
	waitHealthy(t, base+"/api/v1/healthz")

	resp, body := httpJSON(t, http.MethodGet, base+"/api/v1/system", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), e2eDefaultsKey) {
		t.Fatalf("GET /system = %d %q", resp.StatusCode, body)
	}
	resp, body = httpJSON(t, http.MethodGet, base+"/api/v1/host", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "current") {
		t.Fatalf("GET /host = %d %q", resp.StatusCode, body)
	}
	scriptBody, err := json.Marshal(map[string]string{"name": "e2e", "type": "yaml", "content": scenarioYAML(target.URL)})
	if err != nil {
		t.Fatalf("marshal script: %v", err)
	}
	resp, body = httpJSON(t, http.MethodPost, base+"/api/v1/scripts", string(scriptBody))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /scripts = %d %q", resp.StatusCode, body)
	}
	var script model.Script
	if err := json.Unmarshal(body, &script); err != nil {
		t.Fatalf("decode script: %v", err)
	}
	runBody, err := json.Marshal(map[string]any{"script_id": script.ID, "users": 1, "spawn_rate": 100, "duration_seconds": 1})
	if err != nil {
		t.Fatalf("marshal run: %v", err)
	}
	resp, body = httpJSON(t, http.MethodPost, base+"/api/v1/runs", string(runBody))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /runs = %d %q", resp.StatusCode, body)
	}
	var snap model.Snapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	waitRunIdle(t, base+"/api/v1/runs/active")
	resp, body = httpJSON(t, http.MethodGet, base+"/api/v1/runs/"+snap.RunID, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /runs/%s = %d %q", snap.RunID, resp.StatusCode, body)
	}
	var finished model.Snapshot
	if err := json.Unmarshal(body, &finished); err != nil {
		t.Fatalf("decode finished snapshot: %v", err)
	}
	if finished.Status != model.RunStatusCompleted {
		t.Fatalf("run status = %q, want completed", finished.Status)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("cmdServe returned %v", err)
	}
	if !strings.Contains(out.String(), "web UI: http://"+addr) {
		t.Fatalf("stdout = %q, want web UI line", out.String())
	}
	if !strings.Contains(errOut.String(), "marked interrupted runs") {
		t.Fatalf("stderr = %q, want interrupted-run warning", errOut.String())
	}
}

func waitRunIdle(t *testing.T, activeURL string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		_, body := httpJSON(t, http.MethodGet, activeURL, "")
		if strings.TrimSpace(string(body)) == "null" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("run did not become idle")
}
