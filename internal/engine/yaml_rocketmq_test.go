package engine

import (
	"context"
	"strings"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

func TestYAMLProtocolRocketMQ(t *testing.T) {
	scn := parseV2(t, `version: 2
name: rmq
connections:
  - name: rmq
    kind: rocketmq
    rocketmq: {name_server: ["127.0.0.1:9876"], group: g}
endpoints:
  - name: produce
    protocol: rocketmq
    rocketmq:
      connection: rmq
      action: produce
      topic: "load/{{vu.id}}"
      tag: "t{{vu.id}}"
      key: "k{{vu.id}}"
      body: '{"id": {{vu.id}}}'
      expect: {body_contains: message_id}
      timeout_ms: 1500
transactions:
  - name: t
    steps: [{endpoint: produce}]
`)
	host := newProtoStubHost()
	host.vuID = 6
	ex := newCovExecutor(t, scn, host)
	if err := ex.Iterate(context.Background()); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	req := host.protocolReqs[0]
	if req.Kind != exec.ProtocolRocketMQ || req.RocketMQ == nil {
		t.Fatalf("req = %+v", req)
	}
	if req.RocketMQ.Action != "produce" || req.RocketMQ.Topic != "load/6" || req.RocketMQ.Tag != "t6" || req.RocketMQ.Key != "k6" {
		t.Fatalf("rocketmq op = %+v", req.RocketMQ)
	}
	if string(req.RocketMQ.Body) != `{"id": 6}` || req.Timeout <= 0 {
		t.Fatalf("body/timeout = %q %v", req.RocketMQ.Body, req.Timeout)
	}
	if !req.Capture || req.Check == nil {
		t.Fatalf("capture = %+v", req)
	}
	if err := req.Check(&exec.HTTPResponse{Body: []byte(`{"message_id":"x"}`)}); err != nil {
		t.Fatalf("check: %v", err)
	}
	host.doFn = func(*exec.ProtocolRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{Outcome: model.OutcomeTargetError, ErrorClass: "rocketmq"}
	}
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if outcome, err := ex.execProtocol(context.Background(), step); err == nil || outcome != model.OutcomeTargetError {
		t.Fatalf("error outcome = %v err=%v", outcome, err)
	}
}

func TestBuildRocketMQErrors(t *testing.T) {
	scn := parseV2(t, `version: 2
connections:
  - name: rmq
    kind: rocketmq
    rocketmq: {name_server: ["h"], group: g}
endpoints:
  - name: produce
    protocol: rocketmq
    rocketmq:
      connection: rmq
      action: produce
      topic: "load/{{missing.value}}"
      tag: "x/{{missing.value}}"
      key: "x/{{missing.value}}"
      body: "{{missing.value}}"
transactions:
  - name: t
    steps: [{endpoint: produce}]
`)
	ex := newCovExecutor(t, scn, newProtoStubHost())
	step := scn.Flows[0].Steps[0].(*scenario.TransactionStep).Steps[0].(*scenario.ProtocolStep)
	if _, err := ex.execProtocol(context.Background(), step); err == nil || !strings.Contains(err.Error(), "topic") {
		t.Fatalf("topic error = %v", err)
	}
	validTopic, _ := scenario.CompileTemplate("t")
	cases := []struct {
		field  string
		step   *scenario.ProtocolStep
		expect string
	}{
		{"tag", &scenario.ProtocolStep{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &scenario.RocketMQStep{Action: "produce", Topic: validTopic, Tag: failingTemplate(t)}}, "tag"},
		{"key", &scenario.ProtocolStep{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &scenario.RocketMQStep{Action: "produce", Topic: validTopic, Key: failingTemplate(t)}}, "key"},
		{"body", &scenario.ProtocolStep{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &scenario.RocketMQStep{Action: "produce", Topic: validTopic, Body: failingTemplate(t)}}, "body"},
	}
	for _, tc := range cases {
		if _, err := ex.execProtocol(context.Background(), tc.step); err == nil || !strings.Contains(err.Error(), tc.expect) {
			t.Fatalf("%s error = %v", tc.field, err)
		}
	}
	missing := &scenario.ProtocolStep{Name: "rmq", Kind: exec.ProtocolRocketMQ}
	if _, err := ex.execProtocol(context.Background(), missing); err == nil || !strings.Contains(err.Error(), "missing rocketmq definition") {
		t.Fatalf("missing definition = %v", err)
	}
}
