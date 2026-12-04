package proto

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"math"
	"net"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// mqttPipeServer runs handler against one side of a net.Pipe pair.
func mqttPipeServer(t *testing.T, handler func(net.Conn)) (net.Conn, func()) {
	t.Helper()
	server, client := net.Pipe()
	go handler(server)
	t.Cleanup(func() { _ = server.Close(); _ = client.Close() })
	return client, func() { _ = client.Close() }
}

func TestMQTTNewConnReadErrorsAndTruncation(t *testing.T) {
	old := mqttDialConn
	defer func() { mqttDialConn = old }()
	// Server reads CONNECT then closes without CONNACK.
	client, _ := mqttPipeServer(t, func(server net.Conn) {
		_, _ = readMQTTPacket(bufio.NewReader(server))
		_ = server.Close()
	})
	mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return client, nil }
	if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x", DialTimeout: time.Second}, 1); err == nil {
		t.Fatal("connack read error ignored")
	}
	// A huge VU id truncates the client id instead of failing.
	var served bytes.Buffer
	client, _ = mqttPipeServer(t, func(server net.Conn) {
		packet, err := readMQTTPacket(bufio.NewReader(server))
		if err == nil {
			served.Write(packet.payload)
		}
		_ = writeMQTTPacket(bufio.NewWriter(server), mqttCONNACK, 0, []byte{0, 0})
		time.Sleep(20 * time.Millisecond)
	})
	mqttDialConn = func(exec.MQTTConfig, time.Duration) (net.Conn, error) { return client, nil }
	if _, err := newMQTTConn(exec.MQTTConfig{Addr: "x", DialTimeout: time.Second}, math.MaxInt); err != nil {
		t.Fatalf("truncated client id: %v", err)
	}
}

func TestMQTTPacketWriteAndReadErrors(t *testing.T) {
	boom := errors.New("boom")
	buffered := bufio.NewWriterSize(&flushFailWriter{accept: false, err: boom}, 1<<16)
	if err := writeMQTTPacket(buffered, mqttCONNECT, 0, []byte("x")); err == nil {
		t.Fatal("flush error ignored")
	}
	if err := writeMQTTPacket(bufio.NewWriter(&bytes.Buffer{}), mqttCONNECT, 0, make([]byte, mqttMaxRemaining+1)); err == nil {
		t.Fatal("oversized payload accepted")
	}
	readCases := [][]byte{
		{0x30},                         // missing remaining length
		{0x30, 0xFF, 0xFF, 0xFF, 0x7F}, // remaining length exceeds limit
		{0x30, 0x05, 'a', 'b'},         // truncated payload
	}
	for _, input := range readCases {
		if _, err := readMQTTPacket(bufio.NewReader(bytes.NewReader(input))); err == nil {
			t.Fatalf("input %v accepted", input)
		}
	}
}

// mqttFlakyConn fails writes after the first successful one.
type mqttFlakyConn struct {
	*mqttTestConn
	writes int
}

func (c *mqttFlakyConn) Write(p []byte) (int, error) {
	c.writes++
	if c.writes > 1 {
		return 0, errors.New("late write boom")
	}
	return len(p), nil
}

func TestMQTTSubscribeSkipAndPubackFailure(t *testing.T) {
	// Non-PUBLISH packet after SUBACK is skipped, then EOF.
	input := append(mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 0}), mqttPacketBytes(mqttPUBACK, 0, []byte{0, 1})...)
	client := mqttClientFor(t, bytes.NewReader(input))
	if _, err := client.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("unexpected packet accepted")
	}
	// QoS1 delivery whose PUBACK write fails after SUBSCRIBE succeeded.
	tc := &mqttTestConn{write: true, r: bytes.NewReader(append(
		mqttPacketBytes(mqttSUBACK, 0, []byte{0, 1, 1}),
		mqttPacketBytes(mqttPUBLISH, 0x02, append(mqttString("t"), 0, 1))...))}
	flaky := &mqttFlakyConn{mqttTestConn: tc}
	conn := &mqttConn{conn: flaky, r: bufio.NewReader(flaky), w: bufio.NewWriter(flaky)}
	if _, err := conn.subscribe(context.Background(), &exec.MQTTRequest{Topic: "t"}); err == nil {
		t.Fatal("puback write error ignored")
	}
}

func TestMQTTRetryPaths(t *testing.T) {
	// First connection closes on PUBLISH and the broker goes away entirely:
	// reconnect fails.
	broker := newFakeMQTTBroker(t)
	broker.closeOnPublish = true
	_, vu := mqttTestRuntime(t, broker, nil)
	resp := vu.Do(context.Background(), mqttRequest("publish", "t", "x", 1))
	if resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "mqtt_dial" {
		t.Fatalf("reconnect failure = %+v", resp)
	}
}

func TestMQTTRetrySecondFailure(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	broker.closeConnOnPublish = true
	_, vu := mqttTestRuntime(t, broker, nil)
	resp := vu.Do(context.Background(), mqttRequest("publish", "t", "x", 1))
	if resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "mqtt" {
		t.Fatalf("second attempt failure = %+v", resp)
	}
}

func TestMQTTNetworkError(t *testing.T) {
	if !isMQTTNetworkError(&net.OpError{Op: "read", Err: errors.New("reset")}) {
		t.Fatal("net.Error not classified as network")
	}
	if !isMQTTNetworkError(net.ErrClosed) {
		t.Fatal("net.ErrClosed not classified")
	}
	if isMQTTNetworkError(errors.New("plain")) {
		t.Fatal("plain error classified as network")
	}
}

func TestMQTTCanceledDuringSubscribe(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	_, vu := mqttTestRuntime(t, broker, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	// The broker never delivers a message; the read fails immediately because
	// the context deadline is already past, and the cancellation must stay neutral.
	cancel()
	resp := vu.doMQTT(ctx, &exec.ProtocolRequest{
		Kind: exec.ProtocolMQTT, Connection: "mqtt",
		MQTT: &exec.MQTTRequest{Action: "subscribe", Topic: "t"},
	})
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled doMQTT = %+v", resp)
	}
}
