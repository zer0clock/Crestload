package proto

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

type kafkaProduceResult struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
}

func (v *VU) doKafka(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	conn, err := v.rt.connection(req.Connection)
	if err != nil {
		return generatorFailed("connection_missing", err)
	}
	if conn.Kind != exec.ProtocolKafka {
		return generatorFailed("connection_kind", errUnsupportedConnection(conn.Kind))
	}
	kreq := req.Kafka
	if kreq == nil {
		return generatorFailed("kafka_request", errors.New("missing kafka request"))
	}
	if strings.TrimSpace(kreq.Topic) == "" {
		return generatorFailed("kafka_request", errors.New("missing kafka topic"))
	}
	switch kreq.Action {
	case "produce":
		return v.doKafkaProduce(ctx, req, conn, kreq)
	case "consume":
		return v.doKafkaConsume(ctx, req, conn, kreq)
	default:
		return generatorFailed("kafka_action", fmt.Errorf("unsupported kafka action %q", kreq.Action))
	}
}

func (v *VU) doKafkaProduce(ctx context.Context, req *exec.ProtocolRequest, conn exec.Connection, kreq *exec.KafkaRequest) *exec.HTTPResponse {
	producer, err := v.rt.producer(conn)
	if err != nil {
		return generatorFailed("kafka_producer", err)
	}
	record := kafkaRecord{
		Topic: kreq.Topic, Key: []byte(kreq.Key), Value: kreq.Value,
		Headers: kreq.Headers,
	}
	start := time.Now()
	partition, offset, err := producer.Produce(ctx, record)
	elapsed := time.Since(start)
	bytesOut := int64(len(record.Key) + len(record.Value))
	for k, value := range record.Headers {
		bytesOut += int64(len(k) + len(value))
	}
	if err != nil {
		class, outcome := classifyExecError(ctx, err, "kafka_produce")
		if outcome == model.OutcomeSuccess {
			return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
		}
		return &exec.HTTPResponse{Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome, BytesOut: bytesOut}
	}
	res := &exec.HTTPResponse{Elapsed: elapsed, BytesOut: bytesOut, Outcome: model.OutcomeSuccess}
	if req.Capture {
		res.Body = marshalJSON(kafkaProduceResult{Topic: kreq.Topic, Partition: partition, Offset: offset})
		res.BytesIn = int64(len(res.Body))
	}
	return res
}

func (v *VU) doKafkaConsume(ctx context.Context, req *exec.ProtocolRequest, conn exec.Connection, kreq *exec.KafkaRequest) *exec.HTTPResponse {
	maxRecords := kreq.MaxRecords
	if maxRecords <= 0 {
		maxRecords = 1
	}
	minRecords := kreq.MinRecords
	group := kreq.Group
	if group == "" {
		group = fmt.Sprintf("crestload-%s-vu%d", v.rt.runID, v.id)
	}
	start := time.Now()
	consumer, err := v.getConsumer(conn, group, kreq.Topic, kreq.Start)
	if err != nil {
		return generatorFailed("kafka_consumer", err)
	}
	records, err := consumer.Poll(ctx, maxRecords)
	elapsed := time.Since(start)
	if err != nil {
		class, outcome := classifyExecError(ctx, err, "kafka_consume")
		if outcome == model.OutcomeSuccess {
			return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
		}
		return &exec.HTTPResponse{Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome}
	}
	if len(records) < minRecords {
		if canceled(ctx) {
			return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
		}
		return &exec.HTTPResponse{
			Elapsed: elapsed, Outcome: model.OutcomeTargetError, ErrorClass: "kafka_empty",
			Err: fmt.Errorf("kafka consumed %d records, want at least %d", len(records), minRecords),
		}
	}
	if len(records) == 0 {
		return &exec.HTTPResponse{Elapsed: elapsed, Outcome: model.OutcomeSuccess}
	}
	first := records[0]
	res := &exec.HTTPResponse{
		Elapsed: elapsed, Status: 0, Outcome: model.OutcomeSuccess,
		BytesIn: int64(len(first.Key) + len(first.Value)),
	}
	if req.Capture {
		res.Body = first.Value
	}
	header := http.Header{}
	header.Set("X-Kafka-Topic", first.Topic)
	header.Set("X-Kafka-Partition", strconv.Itoa(int(first.Partition)))
	header.Set("X-Kafka-Offset", strconv.FormatInt(first.Offset, 10))
	header.Set("X-Kafka-Key", string(first.Key))
	header.Set("X-Kafka-Timestamp", first.Timestamp.UTC().Format(time.RFC3339Nano))
	header.Set("X-Kafka-Count", strconv.Itoa(len(records)))
	res.Header = header
	return res
}

func (v *VU) getConsumer(conn exec.Connection, group, topic, start string) (kafkaConsumer, error) {
	key := conn.Name + "|" + group + "|" + topic + "|" + start
	v.mu.Lock()
	if c := v.kc[key]; c != nil {
		v.mu.Unlock()
		return c, nil
	}
	c, err := v.rt.newConsumer(conn, group, topic, start)
	if err != nil {
		v.mu.Unlock()
		return nil, err
	}
	v.kc[key] = c
	v.mu.Unlock()
	return c, nil
}
