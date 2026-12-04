package proto

import (
	"context"
	"errors"
	"fmt"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// rocketMQProducer is the run-scoped producer surface (seam for tests).
type rocketMQProducer interface {
	Send(ctx context.Context, req *exec.RocketMQRequest) (messageID string, err error)
	Shutdown() error
}

// rocketMQConsumer is the per-VU pull consumer surface (seam for tests).
type rocketMQConsumer interface {
	Poll(ctx context.Context, timeout time.Duration) ([]byte, error)
	Shutdown() error
}

// newRocketMQProducer/newRocketMQConsumer are seams for tests.
var (
	newRocketMQProducer = openRocketMQProducer
	newRocketMQConsumer = openRocketMQConsumer
)

// rocketMQProducerFor returns the shared producer for a connection.
func (r *Runtime) rocketMQProducerFor(conn exec.Connection) (rocketMQProducer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("protocol runtime closed")
	}
	if producer := r.rmqProducers[conn.Name]; producer != nil {
		return producer, nil
	}
	if conn.RocketMQ == nil {
		return nil, fmt.Errorf("connection %q is not rocketmq", conn.Name)
	}
	producer, err := newRocketMQProducer(*conn.RocketMQ)
	if err != nil {
		return nil, err
	}
	r.rmqProducers[conn.Name] = producer
	return producer, nil
}

// rocketMQConsumerFor returns (and lazily starts) the per-VU consumer for a
// topic/tag pair.
func (v *VU) rocketMQConsumerFor(conn exec.Connection, topic, tag string) (rocketMQConsumer, error) {
	key := conn.Name + "|" + topic + "|" + tag
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil, errors.New("VU is closed")
	}
	if consumer := v.rmqConsumers[key]; consumer != nil {
		return consumer, nil
	}
	if conn.RocketMQ == nil {
		return nil, fmt.Errorf("connection %q is not rocketmq", conn.Name)
	}
	consumer, err := newRocketMQConsumer(*conn.RocketMQ, topic, tag)
	if err != nil {
		return nil, err
	}
	v.rmqConsumers[key] = consumer
	return consumer, nil
}

// doRocketMQ executes one RocketMQ produce or consume operation.
func (v *VU) doRocketMQ(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	op := req.RocketMQ
	if op == nil {
		return generatorFailed("rocketmq_request", errors.New("missing rocketmq request"))
	}
	conn, err := v.rt.connection(req.Connection)
	if err != nil {
		return generatorFailed("connection_missing", err)
	}
	if conn.RocketMQ == nil {
		return generatorFailed("rocketmq_connection", fmt.Errorf("connection %q is not rocketmq", conn.Name))
	}
	start := time.Now()
	switch op.Action {
	case "produce":
		producer, err := v.rt.rocketMQProducerFor(conn)
		if err != nil {
			return generatorFailed("rocketmq_producer", err)
		}
		messageID, err := producer.Send(ctx, op)
		elapsed := max(time.Since(start), time.Nanosecond)
		if err != nil {
			class, outcome := classifyExecError(ctx, err, "rocketmq")
			if outcome == model.OutcomeSuccess {
				return &exec.HTTPResponse{Elapsed: elapsed, Outcome: model.OutcomeSuccess}
			}
			return &exec.HTTPResponse{Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome}
		}
		body := marshalJSON(map[string]string{"message_id": messageID})
		return &exec.HTTPResponse{
			Body: body, BytesIn: int64(len(body)), BytesOut: int64(len(op.Body)),
			Elapsed: elapsed, Outcome: model.OutcomeSuccess,
		}
	case "consume":
		consumer, err := v.rocketMQConsumerFor(conn, op.Topic, op.Tag)
		if err != nil {
			return generatorFailed("rocketmq_consumer", err)
		}
		timeout := 5 * time.Second
		if deadline, ok := ctx.Deadline(); ok {
			if remaining := time.Until(deadline); remaining > 0 {
				timeout = remaining
			}
		}
		payload, err := consumer.Poll(ctx, timeout)
		elapsed := max(time.Since(start), time.Nanosecond)
		if err != nil {
			class, outcome := classifyExecError(ctx, err, "rocketmq")
			if outcome == model.OutcomeSuccess {
				return &exec.HTTPResponse{Elapsed: elapsed, Outcome: model.OutcomeSuccess}
			}
			return &exec.HTTPResponse{Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome}
		}
		return &exec.HTTPResponse{
			Body: payload, BytesIn: int64(len(payload)), Elapsed: elapsed,
			Outcome: model.OutcomeSuccess,
		}
	default:
		return generatorFailed("rocketmq_action", fmt.Errorf("unsupported rocketmq action %q", op.Action))
	}
}
