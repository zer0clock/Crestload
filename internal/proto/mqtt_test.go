package proto

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func mqttTestRuntime(t *testing.T, broker *fakeMQTTBroker, cfg *exec.MQTTConfig) (*Runtime, *VU) {
	t.Helper()
	mqttCfg := exec.MQTTConfig{Addr: broker.addr, DialTimeout: time.Second}
	if cfg != nil {
		if cfg.Addr == "" {
			cfg.Addr = mqttCfg.Addr
		}
		if cfg.DialTimeout == 0 {
			cfg.DialTimeout = mqttCfg.DialTimeout
		}
		mqttCfg = *cfg
	}
	rt, err := newRuntime("run", map[string]exec.Connection{
		"mqtt": {Name: "mqtt", Kind: exec.ProtocolMQTT, MQTT: &mqttCfg},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, rt.NewVU(1)
}

func mqttRequest(action, topic, payload string, qos int) *exec.ProtocolRequest {
	return &exec.ProtocolRequest{
		Kind: exec.ProtocolMQTT, Connection: "mqtt",
		MQTT: &exec.MQTTRequest{Action: action, Topic: topic, Payload: []byte(payload), QoS: qos},
	}
}

func TestMQTTPublish(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	_, vu := mqttTestRuntime(t, broker, nil)
	if resp := vu.Do(context.Background(), mqttRequest("publish", "load/a", "hello", 0)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("qos0 publish = %+v", resp)
	}
	if resp := vu.Do(context.Background(), mqttRequest("publish", "load/b", "world", 1)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("qos1 publish = %+v", resp)
	}
	records := broker.published()
	if len(records) != 2 || records[0].topic != "load/a" || records[0].payload != "hello" || records[1].qos != 1 || records[1].payload != "world" {
		t.Fatalf("records = %+v", records)
	}
}

func TestMQTTSubscribe(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	broker.deliver = &mqttPublishRecord{topic: "load/c", payload: "delivered", qos: 0}
	_, vu := mqttTestRuntime(t, broker, nil)
	resp := vu.Do(context.Background(), mqttRequest("subscribe", "load/c", "", 0))
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "delivered" {
		t.Fatalf("subscribe = %+v body=%q", resp, resp.Body)
	}
	broker.deliver = &mqttPublishRecord{topic: "load/d", payload: "qos1", qos: 1}
	resp = vu.Do(context.Background(), mqttRequest("subscribe", "load/d", "", 1))
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "qos1" {
		t.Fatalf("qos1 subscribe = %+v body=%q", resp, resp.Body)
	}
}

func TestMQTTAuth(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	_, vu := mqttTestRuntime(t, broker, &exec.MQTTConfig{Username: "user", Password: "pass"})
	if resp := vu.Do(context.Background(), mqttRequest("publish", "t", "x", 0)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("publish = %+v", resp)
	}
	broker.mu.Lock()
	defer broker.mu.Unlock()
	if broker.username != "user" || broker.password != "pass" {
		t.Fatalf("credentials = %q/%q", broker.username, broker.password)
	}
}

func TestMQTTConnackRefused(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	broker.connackCode = 4
	_, vu := mqttTestRuntime(t, broker, nil)
	resp := vu.Do(context.Background(), mqttRequest("publish", "t", "x", 0))
	if resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "mqtt_connack" {
		t.Fatalf("connack refusal = %+v", resp)
	}
}

func TestMQTTErrors(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	_, vu := mqttTestRuntime(t, broker, nil)
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMQTT, Connection: "mqtt"}); resp.ErrorClass != "mqtt_request" {
		t.Fatalf("missing request = %+v", resp)
	}
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMQTT, Connection: "nope", MQTT: &exec.MQTTRequest{Action: "publish"}}); resp.ErrorClass != "connection_missing" {
		t.Fatalf("missing connection = %+v", resp)
	}
	if resp := vu.Do(context.Background(), mqttRequest("bogus", "t", "x", 0)); resp.Outcome == model.OutcomeSuccess {
		t.Fatalf("bogus action = %+v", resp)
	}
	nonMQTT, err := newRuntime("run", map[string]exec.Connection{
		"redis": {Name: "redis", Kind: exec.ProtocolRedis, Redis: &exec.RedisConfig{Addr: "127.0.0.1:1"}},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	if resp := nonMQTT.NewVU(2).Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMQTT, Connection: "redis", MQTT: &exec.MQTTRequest{Action: "publish"}}); resp.ErrorClass != "mqtt_connection" {
		t.Fatalf("non-mqtt connection = %+v", resp)
	}
}

func TestMQTTDialError(t *testing.T) {
	rt, err := newRuntime("run", map[string]exec.Connection{
		"mqtt": {Name: "mqtt", Kind: exec.ProtocolMQTT, MQTT: &exec.MQTTConfig{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond}},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	if resp := rt.NewVU(1).Do(context.Background(), mqttRequest("publish", "t", "x", 0)); resp.Outcome != model.OutcomeGeneratorError || resp.ErrorClass != "mqtt_dial" {
		t.Fatalf("dial error = %+v", resp)
	}
}

func TestMQTTReconnect(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	_, vu := mqttTestRuntime(t, broker, nil)
	if resp := vu.Do(context.Background(), mqttRequest("publish", "t", "one", 0)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("first publish = %+v", resp)
	}
	vu.dropMQTTConn("mqtt")
	if resp := vu.Do(context.Background(), mqttRequest("publish", "t", "two", 0)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("second publish = %+v", resp)
	}
}

func TestMQTTTLS(t *testing.T) {
	certPEM, keyPEM := generateTestCert(t)
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsListener := tls.NewListener(base, &tls.Config{Certificates: []tls.Certificate{cert}})
	broker := &fakeMQTTBroker{ln: tlsListener, addr: tlsListener.Addr().String()}
	go broker.acceptLoop()
	t.Cleanup(func() { _ = tlsListener.Close() })
	_, vu := mqttTestRuntime(t, broker, &exec.MQTTConfig{TLS: true, TLSSkipVerify: true})
	if resp := vu.Do(context.Background(), mqttRequest("publish", "t", "x", 0)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("tls publish = %+v", resp)
	}
}

func TestMQTTVUClose(t *testing.T) {
	broker := newFakeMQTTBroker(t)
	rt, vu := mqttTestRuntime(t, broker, nil)
	if resp := vu.Do(context.Background(), mqttRequest("publish", "t", "x", 0)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("publish = %+v", resp)
	}
	conn, err := rt.connection("mqtt")
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	vu.Close()
	if _, err := vu.mqttConn(conn); err == nil {
		t.Fatal("closed VU returned a connection")
	}
}
