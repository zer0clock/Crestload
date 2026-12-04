package proto

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// redisConnTimeout bounds connect + handshake.
const redisHandshakeTimeout = 5 * time.Second

// redisConn is one per-VU Redis connection.
type redisConn struct {
	cfg  exec.RedisConfig
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
}

// newRedisConn dials, authenticates and selects the database.
func newRedisConn(cfg exec.RedisConfig) (*redisConn, error) {
	timeout := cfg.DialTimeout
	if timeout <= 0 {
		timeout = redisHandshakeTimeout
	}
	dialer := &net.Dialer{Timeout: timeout}
	var (
		conn net.Conn
		err  error
	)
	if cfg.TLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", cfg.Addr, &tls.Config{
			MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.TLSSkipVerify,
		})
	} else {
		conn, err = dialer.Dial("tcp", cfg.Addr)
	}
	if err != nil {
		return nil, fmt.Errorf("redis dial %s: %w", cfg.Addr, err)
	}
	client := &redisConn{cfg: cfg, conn: conn, r: bufio.NewReader(conn), w: bufio.NewWriter(conn)}
	deadline := time.Now().Add(timeout)
	_ = conn.SetDeadline(deadline)
	if cfg.Password != "" {
		args := []string{cfg.Password}
		if cfg.Username != "" {
			args = []string{cfg.Username, cfg.Password}
		}
		if _, err := client.roundTrip("AUTH", args); err != nil {
			client.close()
			return nil, fmt.Errorf("redis auth: %w", err)
		}
	}
	if cfg.DB != 0 {
		if _, err := client.roundTrip("SELECT", []string{fmt.Sprint(cfg.DB)}); err != nil {
			client.close()
			return nil, fmt.Errorf("redis select %d: %w", cfg.DB, err)
		}
	}
	_ = conn.SetDeadline(time.Time{})
	return client, nil
}

func (c *redisConn) close() {
	if c == nil || c.conn == nil {
		return
	}
	_ = c.conn.Close()
}

// roundTrip sends one command and reads one reply.
func (c *redisConn) roundTrip(command string, args []string) (any, error) {
	if err := writeRESPCommand(c.w, command, args); err != nil {
		return nil, err
	}
	return readRESPReply(c.r)
}

// doRedis executes one Redis command through the per-VU connection.
func (v *VU) doRedis(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	op := req.Redis
	if op == nil {
		return generatorFailed("redis_request", errors.New("missing redis request"))
	}
	conn, err := v.rt.connection(req.Connection)
	if err != nil {
		return generatorFailed("connection_missing", err)
	}
	if conn.Redis == nil {
		return generatorFailed("redis_connection", fmt.Errorf("connection %q is not redis", conn.Name))
	}
	start := time.Now()
	client, err := v.redisConn(conn)
	if err != nil {
		return generatorFailed("redis_dial", err)
	}
	reply, err := client.roundTrip(op.Command, op.Args)
	if err != nil && isRedisNetworkError(err) {
		// A failed or stale connection is retried once with a fresh one.
		v.dropRedisConn(conn.Name)
		client, reconnectErr := v.redisConn(conn)
		if reconnectErr != nil {
			return generatorFailed("redis_dial", reconnectErr)
		}
		reply, err = client.roundTrip(op.Command, op.Args)
	}
	elapsed := max(time.Since(start), time.Nanosecond)
	if err != nil {
		var serverErr *redisError
		if errors.As(err, &serverErr) {
			return failed("redis_"+redisErrorClass(serverErr.message), serverErr)
		}
		class, outcome := classifyExecError(ctx, err, "redis")
		if outcome == model.OutcomeSuccess {
			return &exec.HTTPResponse{Elapsed: elapsed, Outcome: model.OutcomeSuccess}
		}
		return &exec.HTTPResponse{Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome}
	}
	body := []byte("null")
	if reply != nil {
		body = marshalJSON(reply)
	}
	return &exec.HTTPResponse{
		Body: body, BytesIn: int64(len(body)), BytesOut: int64(len(op.Command)),
		Elapsed: elapsed, Outcome: model.OutcomeSuccess,
	}
}

// redisConn returns the per-VU connection for conn, creating it lazily. A VU
// runs one goroutine, so holding the mutex across dialing is safe and keeps the
// lazy-init state simple.
func (v *VU) redisConn(conn exec.Connection) (*redisConn, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil, errors.New("VU is closed")
	}
	if client := v.redis[conn.Name]; client != nil {
		return client, nil
	}
	client, err := newRedisConn(*conn.Redis)
	if err != nil {
		return nil, err
	}
	v.redis[conn.Name] = client
	return client, nil
}

func (v *VU) dropRedisConn(name string) {
	v.mu.Lock()
	client := v.redis[name]
	delete(v.redis, name)
	v.mu.Unlock()
	client.close()
}

// isRedisNetworkError reports whether the connection should be discarded.
func isRedisNetworkError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF)
}

// redisErrorClass maps a server error to a stable metric class.
func redisErrorClass(message string) string {
	word := message
	if index := strings.IndexAny(word, " "); index >= 0 {
		word = word[:index]
	}
	var out strings.Builder
	for _, char := range strings.ToLower(word) {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '_' {
			out.WriteRune(char)
		}
	}
	if out.Len() == 0 {
		return "error"
	}
	return out.String()
}
