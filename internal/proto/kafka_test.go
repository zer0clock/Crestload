package proto

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func kafkaRuntime(t *testing.T, d deps) (*Runtime, *VU) {
	t.Helper()
	rt, err := newRuntime("run", testConnections(t), d)
	if err != nil {
		t.Fatal(err)
	}
	return rt, rt.NewVU(7)
}

func kafkaReq(action string) *exec.ProtocolRequest {
	req := &exec.ProtocolRequest{
		Kind: exec.ProtocolKafka, Connection: "kafka", Capture: true,
		Kafka: &exec.KafkaRequest{Action: action, Topic: "topic"},
	}
	if action == "consume" {
		req.Kafka.MinRecords = 1
	}
	return req
}

func TestKafkaProduce(t *testing.T) {
	var got kafkaRecord
	producer := &fakeKafkaProducer{produce: func(_ context.Context, rec kafkaRecord) (int32, int64, error) {
		got = rec
		return 3, 9, nil
	}}
	_, vu := kafkaRuntime(t, deps{newProducer: func(exec.KafkaConfig) (kafkaProducer, error) { return producer, nil }})
	req := kafkaReq("produce")
	req.Kafka.Key = "k"
	req.Kafka.Value = []byte("v")
	req.Kafka.Headers = map[string]string{"h": "x"}
	resp := vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || !strings.Contains(string(resp.Body), "offset") || resp.BytesOut != 4 {
		t.Fatalf("resp = %+v body=%s", resp, resp.Body)
	}
	if got.Topic != "topic" || string(got.Key) != "k" || string(got.Value) != "v" || got.Headers["h"] != "x" || producer.calls != 1 {
		t.Fatalf("record = %+v calls=%d", got, producer.calls)
	}
	req.Capture = false
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess || len(resp.Body) != 0 {
		t.Fatalf("no capture = %+v", resp)
	}
}

func TestKafkaProduceErrors(t *testing.T) {
	_, vu := kafkaRuntime(t, deps{newProducer: func(exec.KafkaConfig) (kafkaProducer, error) { return nil, errors.New("client") }})
	if resp := vu.Do(context.Background(), kafkaReq("produce")); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("client = %+v", resp)
	}
	producer := &fakeKafkaProducer{produce: func(context.Context, kafkaRecord) (int32, int64, error) {
		return 0, 0, errors.New("send boom")
	}}
	_, vu2 := kafkaRuntime(t, deps{newProducer: func(exec.KafkaConfig) (kafkaProducer, error) { return producer, nil }})
	if resp := vu2.Do(context.Background(), kafkaReq("produce")); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "kafka_produce" {
		t.Fatalf("produce = %+v", resp)
	}
	if resp := vu2.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Connection: "kafka"}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("nil kafka = %+v", resp)
	}
	req := kafkaReq("produce")
	req.Kafka.Topic = ""
	if resp := vu2.Do(context.Background(), req); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("empty topic = %+v", resp)
	}
	req = kafkaReq("bogus")
	if resp := vu2.Do(context.Background(), req); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("action = %+v", resp)
	}
}

func TestKafkaConsume(t *testing.T) {
	consumer := &fakeKafkaConsumer{poll: func(context.Context, int) ([]kafkaRecord, error) {
		return []kafkaRecord{{
			Topic: "topic", Partition: 2, Offset: 11, Key: []byte("k"), Value: []byte("v"),
			Timestamp: time.Unix(100, 0).UTC(),
		}}, nil
	}}
	created := 0
	gotStart := ""
	newFn := func(_ exec.KafkaConfig, _, _, start string) (kafkaConsumer, error) {
		created++
		gotStart = start
		return consumer, nil
	}
	_, vu := kafkaRuntime(t, deps{newConsumer: newFn})
	req := kafkaReq("consume")
	resp := vu.Do(context.Background(), req)
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "v" {
		t.Fatalf("consume = %+v body=%s", resp, resp.Body)
	}
	if resp.Header.Get("X-Kafka-Topic") != "topic" || resp.Header.Get("X-Kafka-Partition") != "2" || resp.Header.Get("X-Kafka-Offset") != "11" || resp.Header.Get("X-Kafka-Key") != "k" {
		t.Fatalf("headers = %v", resp.Header)
	}
	// The consumer is cached per VU/connection/topic/group.
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("cached consume = %+v", resp)
	}
	if created != 1 {
		t.Fatalf("consumers created = %d", created)
	}
	// A different start offset must create a new consumer, not reuse the cache.
	req.Kafka.Start = "earliest"
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("earliest consume = %+v", resp)
	}
	if created != 2 || gotStart != "earliest" {
		t.Fatalf("created = %d start = %q", created, gotStart)
	}
}

func TestKafkaConsumeEmptyAndErrors(t *testing.T) {
	consumer := &fakeKafkaConsumer{poll: func(context.Context, int) ([]kafkaRecord, error) { return nil, nil }}
	_, vu := kafkaRuntime(t, deps{newConsumer: func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) { return consumer, nil }})
	if resp := vu.Do(context.Background(), kafkaReq("consume")); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "kafka_empty" {
		t.Fatalf("empty = %+v", resp)
	}
	req := kafkaReq("consume")
	req.Kafka.MinRecords = 0
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("min zero = %+v", resp)
	}
	consumer.poll = func(context.Context, int) ([]kafkaRecord, error) { return nil, errors.New("poll boom") }
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "kafka_consume" {
		t.Fatalf("poll = %+v", resp)
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt2, _ := kafkaRuntime(t, deps{newConsumer: func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) { return consumer, nil }})
	vu2 := rt2.NewVU(8)
	cancel()
	if resp := vu2.Do(ctx, req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled = %+v", resp)
	}
	_, vu3 := kafkaRuntime(t, deps{newConsumer: func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) {
		return nil, errors.New("factory")
	}})
	if resp := vu3.Do(context.Background(), kafkaReq("consume")); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("factory = %+v", resp)
	}
}

func TestVUCloseClosesKafkaConsumer(t *testing.T) {
	consumer := &fakeKafkaConsumer{}
	_, vu := kafkaRuntime(t, deps{newConsumer: func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) { return consumer, nil }})
	_ = vu.Do(context.Background(), kafkaReq("consume"))
	vu.Close()
	if consumer.closed != 1 {
		t.Fatalf("closed = %d", consumer.closed)
	}
}
