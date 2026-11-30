package proto

import (
	"bufio"
	"net"
	"sync"
	"testing"
)

type mqttPublishRecord struct {
	topic   string
	payload string
	qos     int
	retain  bool
}

// fakeMQTTBroker is a minimal MQTT 3.1.1 broker for tests.
type fakeMQTTBroker struct {
	ln                 net.Listener
	addr               string
	connackCode        byte
	deliver            *mqttPublishRecord
	closeOnPublish     bool
	closeConnOnPublish bool
	mu                 sync.Mutex
	publishes          []mqttPublishRecord
	username           string
	password           string
	conns              int
}

func newFakeMQTTBroker(t *testing.T) *fakeMQTTBroker {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	broker := &fakeMQTTBroker{ln: ln, addr: ln.Addr().String()}
	go broker.acceptLoop()
	t.Cleanup(func() { _ = ln.Close() })
	return broker
}

func (b *fakeMQTTBroker) acceptLoop() {
	for {
		conn, err := b.ln.Accept()
		if err != nil {
			return
		}
		b.mu.Lock()
		b.conns++
		b.mu.Unlock()
		go b.serve(conn)
	}
}

func (b *fakeMQTTBroker) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	first, err := readMQTTPacket(reader)
	if err != nil || first.header != mqttCONNECT {
		return
	}
	b.parseConnect(first.payload)
	code := b.connackCode
	if code != 0 {
		_ = writeMQTTPacket(writer, mqttCONNACK, 0, []byte{0, code})
		return
	}
	_ = writeMQTTPacket(writer, mqttCONNACK, 0, []byte{0, 0})
	for {
		packet, err := readMQTTPacket(reader)
		if err != nil {
			return
		}
		switch packet.header {
		case mqttPUBLISH:
			if b.closeOnPublish {
				_ = b.ln.Close()
				return
			}
			if b.closeConnOnPublish {
				return
			}
			publish, err := parseMQTTPublish(packet)
			if err != nil {
				return
			}
			b.record(mqttPublishRecord{topic: publish.topic, payload: string(publish.payload), qos: publish.qos, retain: packet.flags&1 == 1})
			if publish.qos > 0 {
				_ = writeMQTTPacket(writer, mqttPUBACK, 0, mqttUint16(int(publish.packetID)))
			}
		case mqttSUBSCRIBE:
			if len(packet.payload) < 2 {
				return
			}
			packetID := packet.payload[:2]
			topic, rest, err := readMQTTString(packet.payload[2:])
			if err != nil {
				return
			}
			granted := byte(0x80)
			if len(rest) == 1 && rest[0] <= 1 {
				granted = rest[0]
			}
			_ = writeMQTTPacket(writer, mqttSUBACK, 0, append(append([]byte{}, packetID...), byte(granted)))
			if granted != 0x80 && b.deliver != nil {
				body, flags := buildMQTTPublish(topic, []byte(b.deliver.payload), b.deliver.qos, b.deliver.retain, 1)
				_ = writeMQTTPacket(writer, mqttPUBLISH, flags, body)
			}
		case mqttPINGREQ:
			_ = writeMQTTPacket(writer, mqttPINGRESP, 0, nil)
		case mqttDISCONNECT:
			return
		default:
			return
		}
	}
}

func (b *fakeMQTTBroker) record(record mqttPublishRecord) {
	b.mu.Lock()
	b.publishes = append(b.publishes, record)
	b.mu.Unlock()
}

func (b *fakeMQTTBroker) published() []mqttPublishRecord {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mqttPublishRecord(nil), b.publishes...)
}

func (b *fakeMQTTBroker) parseConnect(payload []byte) {
	if len(payload) < 10 {
		return
	}
	flags := payload[7]
	offset := 10
	_, rest, err := readMQTTString(payload[offset:])
	if err != nil {
		return
	}
	offset = len(payload) - len(rest)
	if flags&0x80 != 0 {
		username, rest, err := readMQTTString(payload[offset:])
		if err != nil {
			return
		}
		b.mu.Lock()
		b.username = username
		b.mu.Unlock()
		offset = len(payload) - len(rest)
	}
	if flags&0x40 != 0 {
		password, _, err := readMQTTString(payload[offset:])
		if err != nil {
			return
		}
		b.mu.Lock()
		b.password = password
		b.mu.Unlock()
	}
}
