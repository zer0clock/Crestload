package proto

import (
	"bufio"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
)

func TestNewRedisConnDefaults(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte { return []byte("+OK\r\n") })
	client, err := newRedisConn(exec.RedisConfig{Addr: server.addr})
	if err != nil {
		t.Fatalf("default timeout dial: %v", err)
	}
	if _, err := client.roundTrip("PING", nil); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	client.close()
	var nilConn *redisConn
	nilConn.close()
	empty := &redisConn{}
	empty.close()
}

func TestRedisSelectError(t *testing.T) {
	server := newFakeRedisServer(t, func(_ int, command string, _ []string) []byte {
		if command == "SELECT" {
			return []byte("-ERR invalid db\r\n")
		}
		return []byte("+OK\r\n")
	})
	if _, err := newRedisConn(exec.RedisConfig{Addr: server.addr, DB: 5, DialTimeout: time.Second}); err == nil || !strings.Contains(err.Error(), "select") {
		t.Fatalf("select error = %v", err)
	}
}

func TestRedisRoundTripWriteError(t *testing.T) {
	client := &redisConn{w: bufio.NewWriterSize(failingWriter{err: errors.New("boom")}, 1), r: bufio.NewReader(strings.NewReader(""))}
	if _, err := client.roundTrip("PING", nil); err == nil {
		t.Fatal("write error ignored")
	}
}

func TestRedisReconnectFailure(t *testing.T) {
	var server *fakeRedisServer
	server = newFakeRedisServer(t, func(int, string, []string) []byte {
		_ = server.ln.Close()
		return nil
	})
	_, vu := redisTestRuntime(t, server, nil)
	resp := vu.Do(context.Background(), redisRequest("PING"))
	if resp.Outcome != "generator_error" || resp.ErrorClass != "redis_dial" {
		t.Fatalf("reconnect failure = %+v", resp)
	}
}

func TestRedisProtocolErrorClassification(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte { return []byte("!bad reply\r\n") })
	_, vu := redisTestRuntime(t, server, nil)
	resp := vu.Do(context.Background(), redisRequest("PING"))
	if resp.Outcome != "target_error" || resp.ErrorClass != "redis" {
		t.Fatalf("protocol error = %+v", resp)
	}
}

func TestRedisClosedVU(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte { return []byte("+OK\r\n") })
	rt, vu := redisTestRuntime(t, server, nil)
	vu.Close()
	conn, err := rt.connection("redis")
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if _, err := vu.redisConn(conn); err == nil {
		t.Fatal("closed VU accepted")
	}
}

func TestRedisConnFieldsRoundTrip(t *testing.T) {
	// Exercised through the fake server: verify that commands and args arrive in order.
	var received []string
	server := newFakeRedisServer(t, func(_ int, command string, args []string) []byte {
		received = append(received, command)
		received = append(received, args...)
		return []byte("+OK\r\n")
	})
	_, vu := redisTestRuntime(t, server, nil)
	if resp := vu.Do(context.Background(), redisRequest("HSET", "h", "f", "v")); resp.Outcome != "success" {
		t.Fatalf("hset = %+v", resp)
	}
	if strings.Join(received, ",") != "HSET,h,f,v" {
		t.Fatalf("received = %v", received)
	}
}

func TestRedisCanceledDuringCommand(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte {
		time.Sleep(50 * time.Millisecond)
		return []byte("!invalid\r\n")
	})
	_, vu := redisTestRuntime(t, server, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	resp := vu.Do(ctx, redisRequest("PING"))
	defer cancel()
	if resp.Outcome != "success" {
		t.Fatalf("canceled command = %+v", resp)
	}
}

func TestVUCloseClosesRedisConns(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte { return []byte("+OK\r\n") })
	rt, vu := redisTestRuntime(t, server, nil)
	conn, err := rt.connection("redis")
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if _, err := vu.redisConn(conn); err != nil {
		t.Fatalf("redis conn: %v", err)
	}
	vu.Close()
	vu.mu.Lock()
	pending := len(vu.redis)
	vu.mu.Unlock()
	if pending != 0 {
		t.Fatalf("redis connections after close = %d", pending)
	}
}

func TestDoSQLUnsupportedConnection(t *testing.T) {
	rt := mustRuntime(t)
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolMySQL, Connection: "kafka", SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"},
	})
	if resp.Outcome != "generator_error" || resp.ErrorClass != "connection_kind" {
		t.Fatalf("unsupported sql connection = %+v", resp)
	}
}

func TestDoSqlRedisConnection(t *testing.T) {
	server := newFakeRedisServer(t, func(int, string, []string) []byte { return []byte("+OK\r\n") })
	rt, _ := redisTestRuntime(t, server, nil)
	resp := rt.NewVU(1).Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolMySQL, Connection: "redis", SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"},
	})
	if resp.Outcome != "generator_error" || resp.ErrorClass != "redis_request" {
		t.Fatalf("mysql request over redis connection = %+v", resp)
	}
}
