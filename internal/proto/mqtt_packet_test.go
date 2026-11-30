package proto

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestMQTTRemainingLength(t *testing.T) {
	cases := map[int]int{0: 1, 127: 1, 128: 2, 16383: 2, 16384: 3, 2097151: 3, 2097152: 4}
	for length, wantBytes := range cases {
		encoded := encodeMQTTRemaining(length)
		if len(encoded) != wantBytes {
			t.Fatalf("encode %d = %d bytes, want %d", length, len(encoded), wantBytes)
		}
		decoded, err := readMQTTRemaining(bufio.NewReader(bytes.NewReader(encoded)))
		if err != nil || decoded != length {
			t.Fatalf("decode %d = %d %v", length, decoded, err)
		}
	}
	if _, err := readMQTTRemaining(bufio.NewReader(strings.NewReader("\x80\x80\x80\x80\x01"))); err == nil {
		t.Fatal("5-byte remaining length accepted")
	}
	if _, err := readMQTTRemaining(bufio.NewReader(strings.NewReader("\xff\xff\xff\xff"))); err == nil {
		t.Fatal("malformed remaining length accepted")
	}
}

func TestMQTTString(t *testing.T) {
	encoded := mqttString("topic/a")
	value, rest, err := readMQTTString(encoded)
	if err != nil || value != "topic/a" || len(rest) != 0 {
		t.Fatalf("roundtrip = %q %v %v", value, rest, err)
	}
	if _, _, err := readMQTTString([]byte{0}); err == nil {
		t.Fatal("truncated length accepted")
	}
	if _, _, err := readMQTTString([]byte{0, 5, 'a'}); err == nil {
		t.Fatal("truncated value accepted")
	}
}

func TestMQTTPublishEncoding(t *testing.T) {
	body, flags := buildMQTTPublish("t", []byte("payload"), 1, true, 7)
	if flags != 0x03 {
		t.Fatalf("flags = %#x", flags)
	}
	packet := &mqttPacket{header: mqttPUBLISH, flags: flags, payload: body}
	parsed, err := parseMQTTPublish(packet)
	if err != nil || parsed.topic != "t" || string(parsed.payload) != "payload" || parsed.qos != 1 || parsed.packetID != 7 {
		t.Fatalf("parsed = %+v %v", parsed, err)
	}
	if _, err := parseMQTTPublish(&mqttPacket{header: mqttPUBACK}); err == nil {
		t.Fatal("wrong packet type accepted")
	}
	if _, err := parseMQTTPublish(&mqttPacket{header: mqttPUBLISH, flags: 0x06, payload: mqttString("t")}); err == nil {
		t.Fatal("qos 3 accepted")
	}
	if _, err := parseMQTTPublish(&mqttPacket{header: mqttPUBLISH, flags: 0x02, payload: mqttString("t")}); err == nil {
		t.Fatal("missing packet id accepted")
	}
	if _, err := parseMQTTPublish(&mqttPacket{header: mqttPUBLISH, payload: []byte{0}}); err == nil {
		t.Fatal("truncated topic accepted")
	}
}

func TestMQTTConnectPacket(t *testing.T) {
	payload, err := mqttConnectPacket("client-1", "user", "pass", 30)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if payload[0] != 0 || payload[1] != 4 || string(payload[2:6]) != "MQTT" {
		t.Fatalf("protocol header = %x", payload[:6])
	}
	flags := payload[7]
	if flags&0x80 == 0 || flags&0x40 == 0 {
		t.Fatalf("credentials flags = %#x", flags)
	}
	if _, err := mqttConnectPacket(strings.Repeat("x", mqttMaxClientID+1), "", "", 30); err == nil {
		t.Fatal("long client id accepted")
	}
}

func TestMQTTPacketRoundTrip(t *testing.T) {
	var out bytes.Buffer
	w := bufio.NewWriter(&out)
	if err := writeMQTTPacket(w, mqttCONNECT, 0, []byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}
	packet, err := readMQTTPacket(bufio.NewReader(&out))
	if err != nil || packet.header != mqttCONNECT || string(packet.payload) != "hello" {
		t.Fatalf("read = %+v %v", packet, err)
	}
	if err := writeMQTTPacket(bufio.NewWriterSize(failingWriter{err: errTestWrite}, 1), mqttCONNECT, 0, nil); err == nil {
		t.Fatal("write error ignored")
	}
	if err := writeMQTTPacket(bufio.NewWriter(&out), mqttCONNECT, 0, make([]byte, mqttMaxRemaining+1)); err == nil {
		t.Fatal("oversized payload accepted")
	}
}

var errTestWrite = errors.New("write boom")
