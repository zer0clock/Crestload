package proto

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// mqttConnackError is a broker refusal returned in CONNACK.
type mqttConnackError struct{ code byte }

func (e *mqttConnackError) Error() string {
	return fmt.Sprintf("mqtt: connection refused by broker (code %d)", e.code)
}

// mqttConn is one per-VU MQTT 3.1.1 connection.
type mqttConn struct {
	cfg  exec.MQTTConfig
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
}

var mqttClientSeq atomic.Uint64

// mqttDialConn is a seam for tests.
var mqttDialConn = func(cfg exec.MQTTConfig, timeout time.Duration) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	if cfg.TLS {
		return tls.DialWithDialer(dialer, "tcp", cfg.Addr, &tls.Config{
			MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.TLSSkipVerify,
		})
	}
	return dialer.Dial("tcp", cfg.Addr)
}

// newMQTTConn dials the broker and completes the CONNECT/CONNACK handshake.
func newMQTTConn(cfg exec.MQTTConfig, vuID int) (*mqttConn, error) {
	timeout := cfg.DialTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := mqttDialConn(cfg, timeout)
	if err != nil {
		return nil, fmt.Errorf("mqtt dial %s: %w", cfg.Addr, err)
	}
	client := &mqttConn{cfg: cfg, conn: conn, r: bufio.NewReader(conn), w: bufio.NewWriter(conn)}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	clientID := fmt.Sprintf("crestload-%d-%d", vuID, mqttClientSeq.Add(1))
	if len(clientID) > mqttMaxClientID {
		clientID = clientID[:mqttMaxClientID]
	}
	keepAlive := int(cfg.KeepAlive / time.Second)
	if keepAlive <= 0 {
		keepAlive = 30
	}
	// The client ID is truncated above, so the encoder cannot reject it.
	payload, _ := mqttConnectPacket(clientID, cfg.Username, cfg.Password, keepAlive)
	if err := writeMQTTPacket(client.w, mqttCONNECT, 0, payload); err != nil {
		client.close()
		return nil, fmt.Errorf("mqtt connect: %w", err)
	}
	ack, err := readMQTTPacket(client.r)
	if err != nil {
		client.close()
		return nil, fmt.Errorf("mqtt connack: %w", err)
	}
	if ack.header != mqttCONNACK || len(ack.payload) < 2 {
		client.close()
		return nil, fmt.Errorf("mqtt: malformed CONNACK")
	}
	if ack.payload[1] != 0 {
		client.close()
		return nil, &mqttConnackError{code: ack.payload[1]}
	}
	_ = conn.SetDeadline(time.Time{})
	return client, nil
}

func (c *mqttConn) close() {
	if c == nil || c.conn == nil {
		return
	}
	_ = c.conn.Close()
}

// deadline converts the request context into a socket deadline.
func (c *mqttConn) deadline(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(30 * time.Second)
}

func (c *mqttConn) nextPacketID() uint16 {
	return uint16(mqttClientSeq.Add(1)%65535 + 1)
}

// publish sends one PUBLISH packet, waiting for PUBACK on QoS 1.
func (c *mqttConn) publish(ctx context.Context, op *exec.MQTTRequest) error {
	_ = c.conn.SetDeadline(c.deadline(ctx))
	packetID := uint16(0)
	if op.QoS > 0 {
		packetID = c.nextPacketID()
	}
	body, flags := buildMQTTPublish(op.Topic, op.Payload, op.QoS, op.Retain, packetID)
	if err := writeMQTTPacket(c.w, mqttPUBLISH, flags, body); err != nil {
		return err
	}
	if op.QoS == 0 {
		return nil
	}
	ack, err := c.readExpected(ctx, mqttPUBACK)
	if err != nil {
		return err
	}
	if len(ack.payload) < 2 {
		return errors.New("mqtt: malformed PUBACK")
	}
	return nil
}

// subscribe subscribes to one topic and waits for the next message payload.
func (c *mqttConn) subscribe(ctx context.Context, op *exec.MQTTRequest) ([]byte, error) {
	_ = c.conn.SetDeadline(c.deadline(ctx))
	packetID := c.nextPacketID()
	if err := writeMQTTPacket(c.w, mqttSUBSCRIBE, 0x02, mqttSubscribePacket(packetID, op.Topic, op.QoS)); err != nil {
		return nil, err
	}
	suback, err := c.readExpected(ctx, mqttSUBACK)
	if err != nil {
		return nil, err
	}
	if len(suback.payload) < 3 {
		return nil, errors.New("mqtt: malformed SUBACK")
	}
	granted := suback.payload[2]
	if granted == 0x80 {
		return nil, fmt.Errorf("mqtt: subscription to %q rejected", op.Topic)
	}
	for {
		packet, err := c.readExpected(ctx, 0)
		if err != nil {
			return nil, err
		}
		if packet.header != mqttPUBLISH {
			continue
		}
		publish, err := parseMQTTPublish(packet)
		if err != nil {
			return nil, err
		}
		if publish.qos > 0 {
			if err := writeMQTTPacket(c.w, mqttPUBACK, 0, mqttUint16(int(publish.packetID))); err != nil {
				return nil, err
			}
		}
		return publish.payload, nil
	}
}

// readExpected reads packets until one with the given type (0 means any, PINGRESP
// is skipped). Unexpected control packets are protocol errors.
func (c *mqttConn) readExpected(ctx context.Context, expected byte) (*mqttPacket, error) {
	for {
		_ = c.conn.SetDeadline(c.deadline(ctx))
		packet, err := readMQTTPacket(c.r)
		if err != nil {
			return nil, err
		}
		if packet.header == mqttPINGRESP {
			continue
		}
		if expected != 0 && packet.header != expected {
			return nil, fmt.Errorf("mqtt: expected packet type %d, got %d", expected, packet.header)
		}
		return packet, nil
	}
}

// doMQTT executes one MQTT publish or subscribe operation.
func (v *VU) doMQTT(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	op := req.MQTT
	if op == nil {
		return generatorFailed("mqtt_request", errors.New("missing mqtt request"))
	}
	conn, err := v.rt.connection(req.Connection)
	if err != nil {
		return generatorFailed("connection_missing", err)
	}
	if conn.MQTT == nil {
		return generatorFailed("mqtt_connection", fmt.Errorf("connection %q is not mqtt", conn.Name))
	}
	start := time.Now()
	client, err := v.mqttConn(conn)
	if err != nil {
		var connack *mqttConnackError
		if errors.As(err, &connack) {
			return failed("mqtt_connack", err)
		}
		return generatorFailed("mqtt_dial", err)
	}
	var body []byte
	err = func() error {
		switch op.Action {
		case "publish":
			return client.publish(ctx, op)
		case "subscribe":
			payload, err := client.subscribe(ctx, op)
			body = payload
			return err
		default:
			return fmt.Errorf("mqtt: unsupported action %q", op.Action)
		}
	}()
	if err != nil && isMQTTNetworkError(err) {
		v.dropMQTTConn(conn.Name)
		client, reconnectErr := v.mqttConn(conn)
		if reconnectErr != nil {
			return generatorFailed("mqtt_dial", reconnectErr)
		}
		body = nil
		err = func() error {
			if op.Action == "subscribe" {
				payload, err := client.subscribe(ctx, op)
				body = payload
				return err
			}
			return client.publish(ctx, op)
		}()
	}
	elapsed := max(time.Since(start), time.Nanosecond)
	if err != nil {
		class, outcome := classifyExecError(ctx, err, "mqtt")
		if outcome == model.OutcomeSuccess {
			return &exec.HTTPResponse{Elapsed: elapsed, Outcome: model.OutcomeSuccess}
		}
		return &exec.HTTPResponse{Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome}
	}
	return &exec.HTTPResponse{
		Body: body, BytesIn: int64(len(body)), BytesOut: int64(len(op.Payload)),
		Elapsed: elapsed, Outcome: model.OutcomeSuccess,
	}
}

// mqttConn returns the per-VU MQTT connection, dialing lazily.
func (v *VU) mqttConn(conn exec.Connection) (*mqttConn, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil, errors.New("VU is closed")
	}
	if client := v.mqtt[conn.Name]; client != nil {
		return client, nil
	}
	client, err := newMQTTConn(*conn.MQTT, v.id)
	if err != nil {
		return nil, err
	}
	v.mqtt[conn.Name] = client
	return client, nil
}

func (v *VU) dropMQTTConn(name string) {
	v.mu.Lock()
	client := v.mqtt[name]
	delete(v.mqtt, name)
	v.mu.Unlock()
	client.close()
}

// isMQTTNetworkError reports whether the MQTT connection should be discarded.
func isMQTTNetworkError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF)
}
