package proto

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// MQTT 3.1.1 control packet types.
const (
	mqttCONNECT    byte = 1
	mqttCONNACK    byte = 2
	mqttPUBLISH    byte = 3
	mqttPUBACK     byte = 4
	mqttSUBSCRIBE  byte = 8
	mqttSUBACK     byte = 9
	mqttPINGREQ    byte = 12
	mqttPINGRESP   byte = 13
	mqttDISCONNECT byte = 14
)

// MQTT protocol limits used to reject malformed packets early.
const (
	mqttMaxRemaining = 64 << 20
	mqttMaxClientID  = 23
)

// mqttPacket is one decoded control packet.
type mqttPacket struct {
	header  byte
	flags   byte
	payload []byte
}

// writeMQTTPacket writes one packet assembled in memory with one syscall.
func writeMQTTPacket(w *bufio.Writer, header, flags byte, payload []byte) error {
	if len(payload) > mqttMaxRemaining {
		return fmt.Errorf("mqtt: payload too large")
	}
	packet := make([]byte, 0, 5+len(payload))
	packet = append(packet, header<<4|flags)
	packet = append(packet, encodeMQTTRemaining(len(payload))...)
	packet = append(packet, payload...)
	if _, err := w.Write(packet); err != nil {
		return err
	}
	return w.Flush()
}

// encodeMQTTRemaining encodes the variable length remaining-length field.
func encodeMQTTRemaining(length int) []byte {
	out := make([]byte, 0, 4)
	for {
		digit := byte(length % 128)
		length /= 128
		if length > 0 {
			digit |= 0x80
		}
		out = append(out, digit)
		if length == 0 {
			return out
		}
	}
}

// readMQTTRemaining decodes the variable length remaining-length field.
func readMQTTRemaining(r *bufio.Reader) (int, error) {
	value := 0
	multiplier := 1
	for i := 0; i < 4; i++ {
		digit, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		value += int(digit&0x7f) * multiplier
		if digit&0x80 == 0 {
			if value > mqttMaxRemaining {
				return 0, fmt.Errorf("mqtt: remaining length %d exceeds limit", value)
			}
			return value, nil
		}
		multiplier *= 128
	}
	return 0, errors.New("mqtt: malformed remaining length")
}

// readMQTTPacket reads one control packet.
func readMQTTPacket(r *bufio.Reader) (*mqttPacket, error) {
	first, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	remaining, err := readMQTTRemaining(r)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, remaining)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return &mqttPacket{header: first >> 4, flags: first & 0x0f, payload: payload}, nil
}

// mqttString encodes a UTF-8 length-prefixed string.
func mqttString(value string) []byte {
	out := make([]byte, 2+len(value))
	binary.BigEndian.PutUint16(out, uint16(len(value)))
	copy(out[2:], value)
	return out
}

// readMQTTString decodes a UTF-8 length-prefixed string from payload.
func readMQTTString(payload []byte) (string, []byte, error) {
	if len(payload) < 2 {
		return "", nil, errors.New("mqtt: truncated string")
	}
	length := int(binary.BigEndian.Uint16(payload))
	if len(payload) < 2+length {
		return "", nil, errors.New("mqtt: truncated string value")
	}
	return string(payload[2 : 2+length]), payload[2+length:], nil
}

// parseMQTTPublish decodes a PUBLISH payload.
type mqttPublishPacket struct {
	topic    string
	payload  []byte
	qos      int
	packetID uint16
}

func parseMQTTPublish(packet *mqttPacket) (*mqttPublishPacket, error) {
	if packet.header != mqttPUBLISH {
		return nil, fmt.Errorf("mqtt: expected PUBLISH, got type %d", packet.header)
	}
	topic, rest, err := readMQTTString(packet.payload)
	if err != nil {
		return nil, err
	}
	qos := int(packet.flags>>1) & 0x3
	if qos == 3 {
		return nil, errors.New("mqtt: invalid publish QoS")
	}
	publish := &mqttPublishPacket{topic: topic, qos: qos}
	if qos > 0 {
		if len(rest) < 2 {
			return nil, errors.New("mqtt: truncated packet id")
		}
		publish.packetID = binary.BigEndian.Uint16(rest)
		rest = rest[2:]
	}
	publish.payload = rest
	return publish, nil
}

// mqttUint16 encodes a big-endian uint16.
func mqttUint16(value int) []byte {
	out := make([]byte, 2)
	binary.BigEndian.PutUint16(out, uint16(value))
	return out
}

// mqttConnectPacket builds a CONNECT packet.
func mqttConnectPacket(clientID, username, password string, keepAlive int) ([]byte, error) {
	if len(clientID) > mqttMaxClientID {
		return nil, fmt.Errorf("mqtt: client id longer than %d bytes", mqttMaxClientID)
	}
	var payload []byte
	payload = append(payload, mqttString("MQTT")...)
	payload = append(payload, 4) // protocol level 3.1.1
	flags := byte(0x02)          // clean session
	if username != "" {
		flags |= 0x80
	}
	if password != "" {
		flags |= 0x40
	}
	payload = append(payload, flags)
	payload = append(payload, mqttUint16(keepAlive)...)
	payload = append(payload, mqttString(clientID)...)
	if username != "" {
		payload = append(payload, mqttString(username)...)
	}
	if password != "" {
		payload = append(payload, mqttString(password)...)
	}
	return payload, nil
}

// mqttPublishPacket builds a PUBLISH packet body.
func buildMQTTPublish(topic string, payload []byte, qos int, retain bool, packetID uint16) ([]byte, byte) {
	headerFlags := byte(0)
	if retain {
		headerFlags |= 0x01
	}
	headerFlags |= byte(qos << 1)
	body := mqttString(topic)
	if qos > 0 {
		body = append(body, mqttUint16(int(packetID))...)
	}
	body = append(body, payload...)
	return body, headerFlags
}

// mqttSubscribePacket builds a SUBSCRIBE packet body with one topic filter.
func mqttSubscribePacket(packetID uint16, topic string, qos int) []byte {
	body := mqttUint16(int(packetID))
	body = append(body, mqttString(topic)...)
	body = append(body, byte(qos))
	return body
}
