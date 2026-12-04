package proto

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestRedisTLSConnection(t *testing.T) {
	certPEM, keyPEM := generateTestCert(t)
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		if command, _, err := readTestCommand(reader); err == nil && command == "PING" {
			_, _ = conn.Write([]byte("+PONG\r\n"))
		}
	}()
	rt, err := newRuntime("run", map[string]exec.Connection{
		"redis": {Name: "redis", Kind: exec.ProtocolRedis, Redis: &exec.RedisConfig{
			Addr: ln.Addr().String(), TLS: true, TLSSkipVerify: true, DialTimeout: time.Second,
		}},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	resp := rt.NewVU(1).Do(context.Background(), redisRequest("PING"))
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("tls ping = %+v", resp)
	}
}

func TestRedisConnLifecycle(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte { return []byte("+OK\r\n") })
	rt, vu := redisTestRuntime(t, server, nil)
	conn, err := rt.connection("redis")
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if _, err := vu.redisConn(conn); err != nil {
		t.Fatalf("first conn: %v", err)
	}
	if _, err := vu.redisConn(conn); err != nil {
		t.Fatalf("cached conn: %v", err)
	}
	vu.dropRedisConn("redis")
	vu.Close()
	if _, err := vu.redisConn(conn); err == nil {
		t.Fatal("closed VU returned a connection")
	}
}

func TestRedisNonRedisConnection(t *testing.T) {
	rt, err := newRuntime("run", map[string]exec.Connection{
		"pg": {Name: "pg", Kind: exec.ProtocolPostgres, Postgres: &exec.PostgresConfig{}},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolRedis, Connection: "pg", Redis: &exec.RedisRequest{Command: "PING"},
	})
	if resp.ErrorClass != "redis_connection" {
		t.Fatalf("non-redis connection = %+v", resp)
	}
}

func TestRedisInitError(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte {
		return []byte("-ERR auth required\r\n")
	})
	cfg := &exec.RedisConfig{Password: "secret"}
	_, vu := redisTestRuntime(t, server, cfg)
	resp := vu.Do(context.Background(), redisRequest("PING"))
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "redis_dial" {
		t.Fatalf("handshake error = %+v", resp)
	}
}

func generateTestCert(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	return certPEM, keyPEM
}
