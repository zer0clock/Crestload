package scenario

import (
	"strings"

	"crestload/internal/exec"
)

// compileMQTTEndpoint compiles one MQTT publish or subscribe operation.
func (b *builder) compileMQTTEndpoint(def *yamlMQTTEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolMQTT, name, conns) {
		return nil
	}
	action := strings.ToLower(strings.TrimSpace(def.Action))
	if action == "" {
		action = "publish"
	}
	if action != "publish" && action != "subscribe" {
		b.errf(0, "endpoint %q mqtt.action must be publish or subscribe", name)
		return nil
	}
	if strings.TrimSpace(def.Topic) == "" {
		b.errf(0, "endpoint %q mqtt.topic is required", name)
		return nil
	}
	topic, ok := b.compileOperationTemplate(def.Topic, name, "mqtt.topic")
	if !ok {
		return nil
	}
	if def.QoS < 0 || def.QoS > 1 {
		b.errf(0, "endpoint %q mqtt.qos must be 0 or 1", name)
		return nil
	}
	step := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolMQTT, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	mqttStep := &MQTTStep{Action: action, Topic: topic, QoS: def.QoS, Retain: def.Retain}
	if strings.TrimSpace(def.Payload) != "" {
		if action == "subscribe" {
			b.errf(0, "endpoint %q mqtt.payload is only valid for publish", name)
			return nil
		}
		payload, ok := b.compileOptionalTemplate(def.Payload, maxRequestBody, name, "mqtt.payload")
		if !ok {
			return nil
		}
		mqttStep.Payload = payload
	}
	step.ExpectedStatus, step.Assertions = b.compileExpectations(def.Expect, 0, false)
	step.Extractors = b.compileExtractors(def.Extract, 0, true)
	step.MQTT = mqttStep
	b.requests++
	return step
}

// compileRocketMQEndpoint compiles one RocketMQ produce or consume operation.
func (b *builder) compileRocketMQEndpoint(def *yamlRocketMQEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolRocketMQ, name, conns) {
		return nil
	}
	action := strings.ToLower(strings.TrimSpace(def.Action))
	if action == "" {
		action = "produce"
	}
	if action != "produce" && action != "consume" {
		b.errf(0, "endpoint %q rocketmq.action must be produce or consume", name)
		return nil
	}
	if strings.TrimSpace(def.Topic) == "" {
		b.errf(0, "endpoint %q rocketmq.topic is required", name)
		return nil
	}
	topic, ok := b.compileOperationTemplate(def.Topic, name, "rocketmq.topic")
	if !ok {
		return nil
	}
	step := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolRocketMQ, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	rocket := &RocketMQStep{Action: action, Topic: topic}
	if strings.TrimSpace(def.Tag) != "" {
		tag, ok := b.compileOperationTemplate(def.Tag, name, "rocketmq.tag")
		if !ok {
			return nil
		}
		rocket.Tag = tag
	}
	if strings.TrimSpace(def.Key) != "" {
		key, ok := b.compileOperationTemplate(def.Key, name, "rocketmq.key")
		if !ok {
			return nil
		}
		rocket.Key = key
	}
	if strings.TrimSpace(def.Body) != "" {
		if action == "consume" {
			b.errf(0, "endpoint %q rocketmq.body is only valid for produce", name)
			return nil
		}
		body, ok := b.compileOptionalTemplate(def.Body, maxRequestBody, name, "rocketmq.body")
		if !ok {
			return nil
		}
		rocket.Body = body
	}
	step.ExpectedStatus, step.Assertions = b.compileExpectations(def.Expect, 0, false)
	step.Extractors = b.compileExtractors(def.Extract, 0, true)
	step.RocketMQ = rocket
	b.requests++
	return step
}
