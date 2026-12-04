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

type fakeRMQProducer struct {
	sendErr   error
	messageID string
	sent      []*exec.RocketMQRequest
	shutdown  int
}

func (f *fakeRMQProducer) Send(_ context.Context, req *exec.RocketMQRequest) (string, error) {
	f.sent = append(f.sent, req)
	if f.sendErr != nil {
		return "", f.sendErr
	}
	return f.messageID, nil
}

func (f *fakeRMQProducer) Shutdown() error { f.shutdown++; return nil }

type fakeRMQConsumer struct {
	body     []byte
	err      error
	shutdown int
	polls    int
}

func (f *fakeRMQConsumer) Poll(context.Context, time.Duration) ([]byte, error) {
	f.polls++
	if f.err != nil {
		return nil, f.err
	}
	return f.body, nil
}

func (f *fakeRMQConsumer) Shutdown() error { f.shutdown++; return nil }

func rocketMQTestRuntime(t *testing.T, conn exec.Connection, producer rocketMQProducer, consumer *fakeRMQConsumer, producerErr error) (*Runtime, *VU) {
	t.Helper()
	oldProducer, oldConsumer := newRocketMQProducer, newRocketMQConsumer
	t.Cleanup(func() { newRocketMQProducer, newRocketMQConsumer = oldProducer, oldConsumer })
	newRocketMQProducer = func(exec.RocketMQConfig) (rocketMQProducer, error) {
		if producerErr != nil {
			return nil, producerErr
		}
		return producer, nil
	}
	newRocketMQConsumer = func(exec.RocketMQConfig, string, string) (rocketMQConsumer, error) {
		if consumer == nil {
			return nil, errors.New("consumer boom")
		}
		return consumer, nil
	}
	rt, err := newRuntime("run", map[string]exec.Connection{"mq": conn}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt, rt.NewVU(1)
}

func rocketMQConn() exec.Connection {
	return exec.Connection{Name: "mq", Kind: exec.ProtocolRocketMQ, RocketMQ: &exec.RocketMQConfig{
		NameServer: []string{"127.0.0.1:9876"}, Group: "g", SendTimeout: time.Second,
	}}
}

func rocketMQRequest(action string) *exec.ProtocolRequest {
	return &exec.ProtocolRequest{
		Kind: exec.ProtocolRocketMQ, Connection: "mq",
		RocketMQ: &exec.RocketMQRequest{Action: action, Topic: "topic", Tag: "tag", Key: "key", Body: []byte("payload")},
	}
}

func TestRocketMQProduceAndConsume(t *testing.T) {
	producer := &fakeRMQProducer{messageID: "msg-1"}
	consumer := &fakeRMQConsumer{body: []byte("consumed")}
	rt, vu := rocketMQTestRuntime(t, rocketMQConn(), producer, consumer, nil)
	resp := vu.Do(context.Background(), rocketMQRequest("produce"))
	if resp.Outcome != model.OutcomeSuccess || !strings.Contains(string(resp.Body), "msg-1") {
		t.Fatalf("produce = %+v body=%s", resp, resp.Body)
	}
	if len(producer.sent) != 1 || producer.sent[0].Body == nil || string(producer.sent[0].Body) != "payload" {
		t.Fatalf("sent = %+v", producer.sent)
	}
	consume := vu.Do(context.Background(), rocketMQRequest("consume"))
	if consume.Outcome != model.OutcomeSuccess || string(consume.Body) != "consumed" {
		t.Fatalf("consume = %+v body=%s", consume, consume.Body)
	}
	if consumer.polls != 1 {
		t.Fatalf("polls = %d", consumer.polls)
	}
	rt.Close()
	if producer.shutdown != 1 {
		t.Fatalf("producer shutdown = %d", producer.shutdown)
	}
	vu.Close()
	if consumer.shutdown != 1 {
		t.Fatalf("consumer shutdown = %d", consumer.shutdown)
	}
}

func TestRocketMQErrors(t *testing.T) {
	producer := &fakeRMQProducer{sendErr: errors.New("send boom")}
	consumer := &fakeRMQConsumer{err: errors.New("poll boom")}
	rt, vu := rocketMQTestRuntime(t, rocketMQConn(), producer, consumer, nil)
	if resp := vu.Do(context.Background(), rocketMQRequest("produce")); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "rocketmq" {
		t.Fatalf("produce error = %+v", resp)
	}
	if resp := vu.Do(context.Background(), rocketMQRequest("consume")); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "rocketmq" {
		t.Fatalf("consume error = %+v", resp)
	}
	if resp := vu.Do(context.Background(), rocketMQRequest("bogus")); resp.ErrorClass != "rocketmq_action" {
		t.Fatalf("bogus action = %+v", resp)
	}
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolRocketMQ, Connection: "mq"}); resp.ErrorClass != "rocketmq_request" {
		t.Fatalf("missing request = %+v", resp)
	}
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolRocketMQ, Connection: "nope", RocketMQ: &exec.RocketMQRequest{Action: "produce"}}); resp.ErrorClass != "connection_missing" {
		t.Fatalf("missing connection = %+v", resp)
	}
	nonMQ, err := newRuntime("run", map[string]exec.Connection{
		"mq": {Name: "mq", Kind: exec.ProtocolRedis, Redis: &exec.RedisConfig{Addr: "127.0.0.1:1"}},
	}, deps{})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	if resp := nonMQ.NewVU(2).Do(context.Background(), rocketMQRequest("produce")); resp.ErrorClass != "rocketmq_connection" {
		t.Fatalf("non-rocketmq connection = %+v", resp)
	}
	rt.Close()
	if resp := vu.Do(context.Background(), rocketMQRequest("produce")); resp.ErrorClass != "rocketmq_producer" {
		t.Fatalf("closed runtime producer = %+v", resp)
	}
}

func TestRocketMQCreationErrors(t *testing.T) {
	rt, vu := rocketMQTestRuntime(t, rocketMQConn(), nil, nil, errors.New("producer boom"))
	if resp := vu.Do(context.Background(), rocketMQRequest("produce")); resp.ErrorClass != "rocketmq_producer" {
		t.Fatalf("producer creation error = %+v", resp)
	}
	rt.Close()
	rt2, vu2 := rocketMQTestRuntime(t, rocketMQConn(), &fakeRMQProducer{}, nil, nil)
	if resp := vu2.Do(context.Background(), rocketMQRequest("consume")); resp.ErrorClass != "rocketmq_consumer" {
		t.Fatalf("consumer creation error = %+v", resp)
	}
	vu2.Close()
	rt2.Close()
	if _, err := rt2.rocketMQProducerFor(rocketMQConn()); err == nil {
		t.Fatal("closed runtime accepted")
	}
	if _, err := vu2.rocketMQConsumerFor(rocketMQConn(), "t", ""); err == nil {
		t.Fatal("closed VU accepted")
	}
}

func TestRocketMQConsumerTimeoutClassification(t *testing.T) {
	producer := &fakeRMQProducer{}
	consumer := &fakeRMQConsumer{err: context.DeadlineExceeded}
	_, vu := rocketMQTestRuntime(t, rocketMQConn(), producer, consumer, nil)
	resp := vu.Do(context.Background(), rocketMQRequest("consume"))
	if resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "rocketmq_timeout" {
		t.Fatalf("timeout classification = %+v", resp)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	consumer.err = errors.New("boom")
	if resp := vu.Do(ctx, rocketMQRequest("consume")); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled consume = %+v", resp)
	}
}

func TestRocketMQProducerCacheAndKind(t *testing.T) {
	producer := &fakeRMQProducer{messageID: "id"}
	rt, vu := rocketMQTestRuntime(t, rocketMQConn(), producer, &fakeRMQConsumer{}, nil)
	if resp := vu.Do(context.Background(), rocketMQRequest("produce")); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("first produce = %+v", resp)
	}
	if resp := vu.Do(context.Background(), rocketMQRequest("produce")); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("cached produce = %+v", resp)
	}
	if fromCache, err := rt.rocketMQProducerFor(rocketMQConn()); err != nil || fromCache != producer {
		t.Fatalf("producer cache = %v %v", fromCache, err)
	}
	if _, err := rt.rocketMQProducerFor(exec.Connection{Name: "other", Kind: exec.ProtocolRocketMQ}); err == nil {
		t.Fatal("kind mismatch producer accepted")
	}
	if _, err := vu.rocketMQConsumerFor(exec.Connection{Name: "other", Kind: exec.ProtocolRocketMQ}, "t", ""); err == nil {
		t.Fatal("kind mismatch consumer accepted")
	}
}

func TestRocketMQCanceledDirect(t *testing.T) {
	producer := &fakeRMQProducer{sendErr: errors.New("boom")}
	consumer := &fakeRMQConsumer{err: errors.New("boom")}
	_, vu := rocketMQTestRuntime(t, rocketMQConn(), producer, consumer, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp := vu.doRocketMQ(ctx, rocketMQRequest("produce"))
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled produce = %+v", resp)
	}
	resp = vu.doRocketMQ(ctx, rocketMQRequest("consume"))
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled consume = %+v", resp)
	}
	deadlineCtx, deadlineCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer deadlineCancel()
	if resp := vu.doRocketMQ(deadlineCtx, rocketMQRequest("consume")); resp.Outcome == model.OutcomeSuccess {
		t.Fatalf("deadline consume unexpectedly succeeded: %+v", resp)
	}
}
