package engine

import (
	"context"
	"fmt"

	"gostress/internal/exec"
	"gostress/internal/model"
	"gostress/internal/scenario"
)

func (x *yamlExecutor) execProtocol(ctx context.Context, step *scenario.ProtocolStep) (model.Outcome, error) {
	req := &exec.ProtocolRequest{
		Kind: step.Kind, Name: step.Name, Connection: step.Connection, Timeout: step.Timeout,
	}
	needCheck := len(step.ExpectedStatus) > 0 || len(step.Extractors) > 0 || len(step.Assertions) > 0
	if needCheck {
		req.Capture = true
		req.Check = func(resp *exec.HTTPResponse) error {
			return step.Check(resp, x.host.Vars())
		}
	}
	switch step.Kind {
	case exec.ProtocolWebSocket:
		if err := x.buildWebSocket(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	case exec.ProtocolMySQL, exec.ProtocolClickHouse, exec.ProtocolPostgres:
		if err := x.buildSQL(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	case exec.ProtocolKafka:
		if err := x.buildKafka(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	case exec.ProtocolRedis:
		if err := x.buildRedis(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	case exec.ProtocolRocketMQ:
		if err := x.buildRocketMQ(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	case exec.ProtocolMQTT:
		if err := x.buildMQTT(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	case exec.ProtocolGRPC:
		if err := x.buildGRPC(ctx, req, step); err != nil {
			x.host.RecordScriptError(ctx, "scenario", err)
			return model.OutcomeTargetError, err
		}
	default:
		err := fmt.Errorf("endpoint %q: unsupported protocol %q", step.Name, step.Kind)
		x.host.RecordScriptError(ctx, "scenario", err)
		return model.OutcomeTargetError, err
	}
	host, ok := x.host.(exec.ProtocolHost)
	if !ok {
		err := fmt.Errorf("endpoint %q: protocol host unavailable", step.Name)
		x.host.RecordScriptError(ctx, "scenario", err)
		return model.OutcomeTargetError, err
	}
	resp := host.DoProtocol(ctx, req)
	if resp.Outcome == model.OutcomeSuccess {
		return model.OutcomeSuccess, nil
	}
	msg := fmt.Sprintf("%s: %s failed", step.Name, step.Kind)
	if resp.Err != nil {
		msg = fmt.Sprintf("%s: %v", step.Name, resp.Err)
	}
	return resp.Outcome, fmt.Errorf("%s", msg)
}

func (x *yamlExecutor) buildWebSocket(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	ws := step.WebSocket
	if ws == nil {
		return fmt.Errorf("endpoint %q: missing websocket definition", step.Name)
	}
	rawURL, err := ws.URL.Render(x.renderCtx())
	if err != nil {
		return x.scriptError(ctx, step.Name, "url", err)
	}
	resolvedURL, err := resolveWSURL(x.factory.wsBaseURL, rawURL)
	if err != nil {
		return x.scriptError(ctx, step.Name, "url", err)
	}
	headers := make(map[string]string, len(ws.Headers))
	if err := x.renderHeaders(headers, ws.Headers); err != nil {
		return x.scriptError(ctx, step.Name, "headers", err)
	}
	op := &exec.WebSocketRequest{
		URL: resolvedURL, Headers: headers, SendType: ws.SendType,
		ExpectReply: ws.ExpectReply, Reuse: ws.Reuse,
	}
	if ws.Send != nil {
		payload, err := ws.Send.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "send", err)
		}
		op.Send = true
		op.Payload = []byte(payload)
	}
	for _, assertion := range step.Assertions {
		if assertion.Kind == scenario.AssertBodyContains {
			op.ExpectContains = assertion.Value
			break
		}
	}
	req.WebSocket = op
	return nil
}

func (x *yamlExecutor) buildSQL(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	sql := step.SQL
	if sql == nil {
		return fmt.Errorf("endpoint %q: missing SQL definition", step.Name)
	}
	query, err := sql.Query.Render(x.renderCtx())
	if err != nil {
		return x.scriptError(ctx, step.Name, "query", err)
	}
	args := make([]any, 0, len(sql.Args))
	for i, arg := range sql.Args {
		v, err := arg.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, fmt.Sprintf("args[%d]", i), err)
		}
		args = append(args, v)
	}
	req.SQL = &exec.SQLRequest{Mode: sql.Mode, Query: query, Args: args, MaxRows: sql.MaxRows}
	return nil
}

func (x *yamlExecutor) buildKafka(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	kafka := step.Kafka
	if kafka == nil {
		return fmt.Errorf("endpoint %q: missing kafka definition", step.Name)
	}
	topic, err := kafka.Topic.Render(x.renderCtx())
	if err != nil {
		return x.scriptError(ctx, step.Name, "topic", err)
	}
	op := &exec.KafkaRequest{
		Action: kafka.Action, Topic: topic, Group: kafka.Group, Start: kafka.Start,
		MaxRecords: kafka.MaxRecords, MinRecords: kafka.MinRecords,
	}
	if kafka.Key != nil {
		key, err := kafka.Key.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "key", err)
		}
		op.Key = key
	}
	if kafka.Value != nil {
		value, err := kafka.Value.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "value", err)
		}
		op.Value = []byte(value)
	}
	if len(kafka.Headers) > 0 {
		headers := make(map[string]string, len(kafka.Headers))
		if err := x.renderHeaders(headers, kafka.Headers); err != nil {
			return x.scriptError(ctx, step.Name, "headers", err)
		}
		op.Headers = headers
	}
	req.Kafka = op
	return nil
}

func (x *yamlExecutor) scriptError(ctx context.Context, endpoint, field string, err error) error {
	wrapped := fmt.Errorf("endpoint %q %s: %w", endpoint, field, err)
	x.host.RecordScriptError(ctx, "scenario", wrapped)
	return wrapped
}

func (x *yamlExecutor) buildGRPC(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	grpcStep := step.GRPC
	if grpcStep == nil {
		return fmt.Errorf("endpoint %q: missing grpc definition", step.Name)
	}
	op := &exec.GRPCRequest{Method: grpcStep.Method}
	if grpcStep.Body != nil {
		body, err := grpcStep.Body.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "body", err)
		}
		op.Body = []byte(body)
	}
	if len(grpcStep.Metadata) > 0 {
		md := make(map[string]string, len(grpcStep.Metadata))
		if err := x.renderHeaders(md, grpcStep.Metadata); err != nil {
			return x.scriptError(ctx, step.Name, "metadata", err)
		}
		op.Metadata = md
	}
	req.GRPC = op
	return nil
}

func (x *yamlExecutor) buildRedis(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	redisStep := step.Redis
	if redisStep == nil {
		return fmt.Errorf("endpoint %q: missing redis definition", step.Name)
	}
	args := make([]string, 0, len(redisStep.Args))
	for i, arg := range redisStep.Args {
		value, err := arg.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, fmt.Sprintf("args[%d]", i), err)
		}
		args = append(args, value)
	}
	req.Redis = &exec.RedisRequest{Command: redisStep.Command, Args: args}
	return nil
}

func (x *yamlExecutor) buildMQTT(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	mqttStep := step.MQTT
	if mqttStep == nil {
		return fmt.Errorf("endpoint %q: missing mqtt definition", step.Name)
	}
	topic, err := mqttStep.Topic.Render(x.renderCtx())
	if err != nil {
		return x.scriptError(ctx, step.Name, "topic", err)
	}
	op := &exec.MQTTRequest{Action: mqttStep.Action, Topic: topic, QoS: mqttStep.QoS, Retain: mqttStep.Retain}
	if mqttStep.Payload != nil {
		payload, err := mqttStep.Payload.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "payload", err)
		}
		op.Payload = []byte(payload)
	}
	req.MQTT = op
	return nil
}

func (x *yamlExecutor) buildRocketMQ(ctx context.Context, req *exec.ProtocolRequest, step *scenario.ProtocolStep) error {
	rocketConfig := step.RocketMQ
	if rocketConfig == nil {
		return fmt.Errorf("endpoint %q: missing rocketmq definition", step.Name)
	}
	topic, err := rocketConfig.Topic.Render(x.renderCtx())
	if err != nil {
		return x.scriptError(ctx, step.Name, "topic", err)
	}
	op := &exec.RocketMQRequest{Action: rocketConfig.Action, Topic: topic}
	if rocketConfig.Tag != nil {
		if op.Tag, err = rocketConfig.Tag.Render(x.renderCtx()); err != nil {
			return x.scriptError(ctx, step.Name, "tag", err)
		}
	}
	if rocketConfig.Key != nil {
		if op.Key, err = rocketConfig.Key.Render(x.renderCtx()); err != nil {
			return x.scriptError(ctx, step.Name, "key", err)
		}
	}
	if rocketConfig.Body != nil {
		body, err := rocketConfig.Body.Render(x.renderCtx())
		if err != nil {
			return x.scriptError(ctx, step.Name, "body", err)
		}
		op.Body = []byte(body)
	}
	req.RocketMQ = op
	return nil
}
