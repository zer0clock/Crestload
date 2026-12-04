package engine

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestTransparentGzipCompression(t *testing.T) {
	var mu sync.Mutex
	var acceptEncoding string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		acceptEncoding = r.Header.Get("Accept-Encoding")
		mu.Unlock()
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte("hello-gzip"))
		_ = gz.Close()
	}))
	defer server.Close()
	host := newVUHost(newCovEngine(t, loadCfg(t), newFakeRecorder()), 1)
	resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: server.URL + "/gz", CaptureBody: true})
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	if string(resp.Body) != "hello-gzip" {
		t.Fatalf("body = %q", string(resp.Body))
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(acceptEncoding, "gzip") {
		t.Fatalf("accept-encoding = %q", acceptEncoding)
	}
}

func TestCompressionDisabled(t *testing.T) {
	var mu sync.Mutex
	var acceptEncoding string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		acceptEncoding = r.Header.Get("Accept-Encoding")
		mu.Unlock()
		_, _ = w.Write([]byte("plain"))
	}))
	defer server.Close()
	cfg := loadCfg(t)
	cfg.HTTP.DisableCompression = true
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: server.URL}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Contains(acceptEncoding, "gzip") {
		t.Fatalf("compression disabled but header = %q", acceptEncoding)
	}
}

func TestProxyRouting(t *testing.T) {
	var mu sync.Mutex
	var requested string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = r.URL.String()
		mu.Unlock()
		_, _ = w.Write([]byte("proxied"))
	}))
	defer proxy.Close()
	cfg := loadCfg(t)
	cfg.HTTP.ProxyURL = proxy.URL
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: "http://target.invalid/x?q=1", CaptureBody: true})
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "proxied" {
		t.Fatalf("response = %+v body=%q", resp, string(resp.Body))
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(requested, "target.invalid") {
		t.Fatalf("proxy saw %q", requested)
	}
}

func TestCustomCA(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secure"))
	}))
	defer server.Close()
	caPath := writePEM(t, "ca.pem", "CERTIFICATE", server.Certificate().Raw)
	cfg := loadCfg(t)
	cfg.HTTP.CAFile = caPath
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: server.URL})
	if resp.Outcome != model.OutcomeSuccess || resp.Status != http.StatusOK {
		t.Fatalf("response = %+v", resp)
	}
	bad := loadCfg(t)
	bad.HTTP.CAFile = filepath.Join(t.TempDir(), "missing.pem")
	if _, err := New(Config{RunID: "badca", RunConfig: bad, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()}); err == nil {
		t.Fatal("missing CA file accepted")
	}
	empty := loadCfg(t)
	empty.HTTP.CAFile = writePEM(t, "empty.pem", "", nil)
	if _, err := New(Config{RunID: "emptyca", RunConfig: empty, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()}); err == nil {
		t.Fatal("empty CA file accepted")
	}
}

func TestMutualTLS(t *testing.T) {
	certPEM, keyPEM := generateClientCert(t)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("mtls"))
	}))
	server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	server.StartTLS()
	defer server.Close()
	dir := t.TempDir()
	certPath := filepath.Join(dir, "client.pem")
	keyPath := filepath.Join(dir, "client.key")
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	cfg := loadCfg(t)
	cfg.HTTP.CAFile = writePEM(t, "ca.pem", "CERTIFICATE", server.Certificate().Raw)
	cfg.HTTP.CertFile = certPath
	cfg.HTTP.KeyFile = keyPath
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: server.URL, CaptureBody: true})
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "mtls" {
		t.Fatalf("response = %+v body=%q", resp, string(resp.Body))
	}
	bad := loadCfg(t)
	bad.HTTP.CertFile = certPath
	bad.HTTP.KeyFile = keyPath + ".missing"
	if _, err := New(Config{RunID: "badcert", RunConfig: bad, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()}); err == nil {
		t.Fatal("bad client cert accepted")
	}
}

func TestProxyURLParseError(t *testing.T) {
	cfg := loadCfg(t)
	cfg.HTTP.ProxyURL = "://bad"
	if _, err := New(Config{RunID: "badproxy", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()}); err == nil {
		t.Fatal("invalid proxy URL accepted")
	}
}

func TestHostHeaderOverride(t *testing.T) {
	var mu sync.Mutex
	var hostHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hostHeader = r.Host
		mu.Unlock()
	}))
	defer server.Close()
	cfg := loadCfg(t)
	cfg.HTTP.HostHeader = "virtual.example"
	host := newVUHost(newCovEngine(t, cfg, newFakeRecorder()), 1)
	if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: server.URL}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	mu.Lock()
	defer mu.Unlock()
	if hostHeader != "virtual.example" {
		t.Fatalf("host header = %q", hostHeader)
	}
}

func writePEM(t *testing.T, name, blockType string, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	var data []byte
	if blockType != "" {
		data = pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func generateClientCert(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "crestload-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	return certPEM, keyPEM
}
