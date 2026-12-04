package engine

import (
	"context"
	"strings"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestYAMLProtocolMQTT(t *testing.T) {
	scn := parseV2(t, `version: 2
name: mqtt
connections:
  - name: broker
    kind: mqtt
    mqtt: {addr: "127.0.0.1:1883"}
endpoints:
  - name: pub
    protocol: mqtt
    mqtt:
      connection: broker
      action: publish
      topic: "load/{{vu.id}}"
      payload: '{"id": {{vu.id}}}'
      qos: 1
      retain: true
      expect: {body_contains: accepted}
      timeout_ms: 1200
transactions:
  - name: t
    steps: [{endpoint: pub}]
`)
	host := newProtoStubHost()
	host.vuID = 5
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	req := host.protocolReqs[0]
	if req.Kind != exec.ProtocolMQTT || req.MQTT == nil {
		t.Fatalf("req = %+v", req)
	}
	if req.MQTT.Action != "publish" || req.MQTT.Topic != "load/5" || string(req.MQTT.Payload) != `{"id": 5}` || req.MQTT.QoS != 1 || !req.MQTT.Retain {
		t.Fatalf("mqtt op = %+v", req.MQTT)
	}
	if !req.Capture || req.Check == nil {
		t.Fatalf("capture = %+v", req)
	}
	if err := req.Check(&exec.HTTPResponse{Body: []byte("accepted")}); err != nil {
		t.Fatalf("check: %v", err)
	}
	host.doFn = func(*exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, ErrorClass: "mqtt"}
	}
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if outcome, err := ex.execProtocol(context.Background(), step); err == nil || outcome != model.OutcomeTargetError {
		t.Fatalf("error outcome = %v err=%v", outcome, err)
	}
}

func TestBuildMQTTErrors(t *testing.T) {
	scn := parseV2(t, `version: 2
connections:
  - name: broker
    kind: mqtt
    mqtt: {addr: "127.0.0.1:1883"}
endpoints:
  - name: sub
    protocol: mqtt
    mqtt: {connection: broker, action: subscribe, topic: "load/{{missing.value}}"}
transactions:
  - name: t
    steps: [{endpoint: sub}]
`)
	ex := newCovExecutor(t, scn, newProtoStubHost())
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if _, err := ex.execProtocol(context.Background(), step); err == nil || !strings.Contains(err.Error(), "topic") {
		t.Fatalf("topic template error = %v", err)
	}
	missing := &scenario.ProtocolStep{Name: "mqtt", Kind: exec.ProtocolMQTT}
	if _, err := ex.execProtocol(context.Background(), missing); err == nil || !strings.Contains(err.Error(), "missing mqtt definition") {
		t.Fatalf("missing definition = %v", err)
	}
	topicFail := &scenario.ProtocolStep{Name: "mqtt", Kind: exec.ProtocolMQTT, MQTT: &scenario.MQTTStep{
		Action: "publish", Topic: failingTemplate(t), Payload: failingTemplate(t),
	}}
	if _, err := ex.execProtocol(context.Background(), topicFail); err == nil || !strings.Contains(err.Error(), "topic") {
		t.Fatalf("topic template error = %v", err)
	}
	validTopic, err := scenario.CompileTemplate("load/x")
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	payloadFail := &scenario.ProtocolStep{Name: "mqtt", Kind: exec.ProtocolMQTT, MQTT: &scenario.MQTTStep{
		Action: "publish", Topic: validTopic, Payload: failingTemplate(t),
	}}
	if _, err := ex.execProtocol(context.Background(), payloadFail); err == nil || !strings.Contains(err.Error(), "payload") {
		t.Fatalf("payload template error = %v", err)
	}
}
