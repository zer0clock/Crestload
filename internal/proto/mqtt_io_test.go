package proto

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"crestload/internal/exec"
)

// mqttTestConn is a net.Conn backed by scripted reads and a byte buffer.
type mqttTestConn struct {
	r     io.Reader
	w     bytes.Buffer
	write bool
}

func (c *mqttTestConn) Read(p []byte) (int, error) { return c.r.Read(p) }
func (c *mqttTestConn) Write(p []byte) (int, error) {
	if c.write {
		return 0, errors.New("write boom")
	}
	return c.w.Write(p)
}
func (c *mqttTestConn) Close() error                     { return nil }
func (c *mqttTestConn) LocalAddr() net.Addr              { return testAddr{} }
func (c *mqttTestConn) RemoteAddr() net.Addr             { return testAddr{} }
func (c *mqttTestConn) SetDeadline(time.Time) error      { return nil }
func (c *mqttTestConn) SetReadDeadline(time.Time) error  { return nil }
func (c *mqttTestConn) SetWriteDeadline(time.Time) error { return nil }

type testAddr struct{}

func (testAddr) Network() string { return "test" }
func (testAddr) String() string  { return "test" }

func mqttClientFor(t *testing.T, reader io.Reader) *mqttConn {
	t.Helper()
	conn := &mqttTestConn{r: reader}
	return &mqttConn{cfg: exec.MQTTConfig{}, conn: conn, r: bufio.NewReader(reader), w: bufio.NewWriter(&conn.w)}
}

func mqttPacketBytes(header, flags byte, payload []byte) []byte {
	var out bytes.Buffer
	_ = writeMQTTPacket(bufio.NewWriter(&out), header, flags, payload)
	return out.Bytes()
}

func TestMQTTNewConnHandshakeErrors(t *testing.T) {
	old := mqttDialConn
	defer func() { mqttDialConn = old }()
	mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return nil, errors.New("dial boom") }
	if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x"}, 1); err == nil {
		t.Fatal("dial error ignored")
	}
	// CONNECT write fails.
	server, client := net.Pipe()
	_ = server.Close()
	mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return client, nil }
	if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x", DialTimeout: time.Second}, 1); err == nil {
		t.Fatal("connect write error ignored")
	}
	// CONNACK read fails.
	server, client = net.Pipe()
	go func() { _ = server.Close() }()
	mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return client, nil }
	if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x", DialTimeout: time.Second}, 1); err == nil {
		t.Fatal("connack read error ignored")
	}
	// Malformed CONNACK variants.
	for _, payload := range [][]byte{{0}, {0, 0x03}} {
		server, client = net.Pipe()
		go func(server net.Conn, payload []byte) {
			reader := bufio.NewReader(server)
			_, _ = readMQTTPacket(reader)
			_ = writeMQTTPacket(bufio.NewWriter(server), mqttCONNACK, 0, payload)
			_ = server.Close()
		}(server, payload)
		mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return client, nil }
		if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x", DialTimeout: time.Second}, 1); err == nil {
			t.Fatalf("malformed CONNACK %v accepted", payload)
		}
	}
	// Wrong packet type.
	server, client = net.Pipe()
	go func(server net.Conn) {
		reader := bufio.NewReader(server)
		_, _ = readMQTTPacket(reader)
		_ = writeMQTTPacket(bufio.NewWriter(server), mqttPUBLISH, 0, []byte{0, 1})
		_ = server.Close()
	}(server)
	mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return client, nil }
	if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x", DialTimeout: time.Second}, 1); err == nil {
		t.Fatal("wrong CONNACK type accepted")
	}
}

func TestMQTTConnackErrorText(t *testing.T) {
	if got := (&mqttConnackError{code: 4}).Error(); got == "" {
		t.Fatal("empty connack error text")
	}
}

func TestMQTTPublishBranches(t *testing.T) {
	// Write error.
	tc := &mqttTestConn{write: true, r: bytes.NewReader(nil)}
	client := &mqttConn{conn: tc, r: bufio.NewReader(tc), w: bufio.NewWriter(tc)}
	if err := client.publish(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("publish write error ignored")
	}
	// QoS1 read error.
	client = mqttClientFor(t, bytes.NewReader(nil))
	if err := client.publish(context.Background(), &exec.MQTTRequest{Topic: "t", QoS: 1}); err == nil {
		t.Fatal("puback read error ignored")
	}
	// Malformed PUBACK.
	client = mqttClientFor(t, bytes.NewReader(mqttPacketBytes(mqttPUBACK, 0, []byte{0})))
	if err := client.publish(context.Background(), &exec.MQTTRequest{Topic: "t", QoS: 1}); err == nil {
		t.Fatal("malformed PUBACK accepted")
	}
	// Unexpected packet type.
	client = mqttClientFor(t, bytes.NewReader(mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 0})))
	if err := client.publish(context.Background(), &exec.MQTTRequest{Topic: "t", QoS: 1}); err == nil {
		t.Fatal("unexpected packet type accepted")
	}
	// Deadline from context is applied.
	client = mqttClientFor(t, bytes.NewReader(nil))
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := client.publish(ctx, &exec.MQTTRequest{Topic: "t", QoS: 1}); err == nil {
		t.Fatal("timeout error ignored")
	}
}

func TestMQTTSubscribeBranches(t *testing.T) {
	// Write error.
	tc := &mqttTestConn{write: true, r: bytes.NewReader(nil)}
	client := &mqttConn{conn: tc, r: bufio.NewReader(tc), w: bufio.NewWriter(tc)}
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("subscribe write error ignored")
	}
	// SUBACK read error.
	client = mqttClientFor(t, bytes.NewReader(nil))
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("suback read error ignored")
	}
	// Malformed SUBACK.
	client = mqttClientFor(t, bytes.NewReader(mqttPacketBytes(mqttSUBACK, 0, []byte{0})))
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("malformed SUBACK accepted")
	}
	// Rejected subscription.
	client = mqttClientFor(t, bytes.NewReader(mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 0x80})))
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("rejected subscription accepted")
	}
	// PINGRESP is skipped, then a non-PUBLISH packet is returned as an error by
	// the next read (EOF).
	reader := bytes.NewReader(append(mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 0}), mqttPacketBytes(mqttPINGRESP, 0, nil)...))
	client = mqttClientFor(t, reader)
	body, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"})
	if err == nil || body != nil {
		t.Fatalf("unexpected packet accepted: %v", err)
	}
	// Malformed PUBLISH after SUBACK.
	client = mqttClientFor(t, bytes.NewReader(append(
		mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 0}),
		mqttPacketBytes(mqttPUBLISH, 0, []byte{0})...)))
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("malformed PUBLISH accepted")
	}
	// QoS1 delivery and PUBACK write failure.
	deliveryConn := &mqttTestConn{write: true, r: bytes.NewReader(append(
		mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 1}),
		mqttPacketBytes(mqttPUBLISH, 0x02, append(mqttString("t"), 0, 1))...))}
	client = &mqttConn{conn: deliveryConn, r: bufio.NewReader(deliveryConn), w: bufio.NewWriter(deliveryConn)}
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("puback write error ignored")
	}
}

func TestMQTTSmallHelpers(t *testing.T) {
	var nilConn *mqttConn
	nilConn.close()
	(&mqttConn{}).close()
}
