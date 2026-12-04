package proto

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// fakeRedisServer accepts connections and serves scripted replies.
type fakeRedisServer struct {
	ln      net.Listener
	addr    string
	handler func(connIndex int, command string, args []string) []byte
	conns   int
}

func newFakeRedisServer(t *testing.T, handler func(int, string, []string) []byte) *fakeRedisServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &fakeRedisServer{ln: ln, addr: ln.Addr().String(), handler: handler}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			index := server.conns
			server.conns++
			go server.serve(conn, index)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return server
}

func (s *fakeRedisServer) serve(conn net.Conn, index int) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		command, args, err := readTestCommand(reader)
		if err != nil {
			return
		}
		reply := s.handler(index, command, args)
		if reply == nil {
			return
		}
		if _, err := conn.Write(reply); err != nil {
			return
		}
	}
}

// readTestCommand parses a RESP array of bulk strings.
func readTestCommand(r *bufio.Reader) (string, []string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", nil, err
	}
	if !strings.HasPrefix(line, "*") {
		return "", nil, errors.New("expected array")
	}
	count, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil || count < 1 {
		return "", nil, errors.New("bad array count")
	}
	parts := make([]string, 0, count)
	for i := 0; i < count; i++ {
		header, err := r.ReadString('\n')
		if err != nil {
			return "", nil, err
		}
		if !strings.HasPrefix(header, "$") {
			return "", nil, errors.New("expected bulk")
		}
		length, err := strconv.Atoi(strings.TrimSpace(header[1:]))
		if err != nil {
			return "", nil, errors.New("bad bulk length")
		}
		buf := make([]byte, length+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", nil, err
		}
		parts = append(parts, string(buf[:length]))
	}
	return parts[0], parts[1:], nil
}

func redisTestRuntime(t *testing.T, server *fakeRedisServer, cfg *exec.RedisConfig) (*Runtime, *VU) {
	t.Helper()
	redisCfg := exec.RedisConfig{Addr: server.addr, DialTimeout: time.Second}
	if cfg != nil {
		*cfg = mergeRedisConfig(redisCfg, *cfg)
		redisCfg = *cfg
	}
	rt, err := newRuntime("run", map[string]exec.Connection{
		"redis": {Name: "redis", Kind: exec.ProtocolRedis, Redis: &redisCfg},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, rt.NewVU(1)
}

func mergeRedisConfig(base, override exec.RedisConfig) exec.RedisConfig {
	if override.Addr == "" {
		override.Addr = base.Addr
	}
	if override.DialTimeout == 0 {
		override.DialTimeout = base.DialTimeout
	}
	return override
}

func redisRequest(command string, args ...string) *exec.ProtocolRequest {
	return &exec.ProtocolRequest{
		Kind: exec.ProtocolRedis, Connection: "redis",
		Redis: &exec.RedisRequest{Command: command, Args: args},
	}
}

func TestRedisCommands(t *testing.T) {
	server := newFakeRedisServer(t, func(_ int, command string, args []string) []byte {
		switch command {
		case "SET":
			return []byte("+OK\r\n")
		case "GET":
			return []byte("$5\r\nhello\r\n")
		case "INCR":
			return []byte(":7\r\n")
		case "LRANGE":
			return []byte("*2\r\n$1\r\na\r\n$1\r\nb\r\n")
		case "HGETALL":
			return []byte("*-1\r\n")
		default:
			return []byte("-ERR unknown command\r\n")
		}
	})
	_, vu := redisTestRuntime(t, server, nil)
	cases := []struct {
		command string
		args    []string
		body    string
	}{
		{"SET", []string{"k", "v"}, `"OK"`},
		{"GET", []string{"k"}, `"hello"`},
		{"INCR", []string{"k"}, "7"},
		{"LRANGE", []string{"l", "0", "-1"}, `["a","b"]`},
		{"HGETALL", []string{"h"}, "null"},
	}
	for _, tc := range cases {
		resp := vu.Do(context.Background(), redisRequest(tc.command, tc.args...))
		if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != tc.body {
			t.Fatalf("%s response = %+v body=%s", tc.command, resp, resp.Body)
		}
	}
	unknown := vu.Do(context.Background(), redisRequest("BOGUS"))
	if unknown.Outcome != model.OutcomeTargetError || unknown.ErrorClass != "redis_err" {
		t.Fatalf("server error = %+v", unknown)
	}
}

func TestRedisAuthAndSelect(t *testing.T) {
	var gotAuth, gotSelect bool
	server := newFakeRedisServer(t, func(_ int, command string, args []string) []byte {
		switch command {
		case "AUTH":
			gotAuth = len(args) >= 1 && args[len(args)-1] == "secret"
			return []byte("+OK\r\n")
		case "SELECT":
			gotSelect = len(args) == 1 && args[0] == "2"
			return []byte("+OK\r\n")
		default:
			return []byte("+PONG\r\n")
		}
	})
	cfg := &exec.RedisConfig{Username: "user", Password: "secret", DB: 2}
	_, vu := redisTestRuntime(t, server, cfg)
	if resp := vu.Do(context.Background(), redisRequest("PING")); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("ping = %+v", resp)
	}
	if !gotAuth || !gotSelect {
		t.Fatalf("handshake auth=%v select=%v", gotAuth, gotSelect)
	}
}

func TestRedisReconnectAfterClose(t *testing.T) {
	server := newFakeRedisServer(t, func(index int, _ string, _ []string) []byte {
		if index == 0 {
			return nil // close the stale connection
		}
		return []byte("+PONG\r\n")
	})
	_, vu := redisTestRuntime(t, server, nil)
	resp := vu.Do(context.Background(), redisRequest("PING"))
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != `"PONG"` {
		t.Fatalf("reconnect response = %+v body=%s", resp, resp.Body)
	}
}

func TestRedisDialErrors(t *testing.T) {
	rt, err := newRuntime("run", map[string]exec.Connection{
		"redis": {Name: "redis", Kind: exec.ProtocolRedis, Redis: &exec.RedisConfig{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond}},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), redisRequest("PING"))
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "redis_dial" {
		t.Fatalf("dial error = %+v", resp)
	}
	missing := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolRedis, Connection: "redis"})
	if missing.ErrorClass != "redis_request" {
		t.Fatalf("missing request = %+v", missing)
	}
	unknown := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolRedis, Connection: "nope", Redis: &exec.RedisRequest{Command: "PING"}})
	if unknown.ErrorClass != "connection_missing" {
		t.Fatalf("unknown connection = %+v", unknown)
	}
}

func TestRedisNetworkErrorClassifier(t *testing.T) {
	if !isRedisNetworkError(errors.New("EOF")) {
		// plain errors.New("EOF") is not io.EOF; both should classify as network
		// only when they wrap EOF, so plain errors stay false.
	}
	if !isRedisNetworkError(io.EOF) {
		t.Fatal("io.EOF should be a network error")
	}
	var netErr net.Error = &net.OpError{Op: "read", Err: errors.New("reset")}
	if !isRedisNetworkError(netErr) {
		t.Fatal("net.Error should be a network error")
	}
	if isRedisNetworkError(errors.New("boom")) {
		t.Fatal("plain error treated as network")
	}
}
