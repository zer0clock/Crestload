package proto

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/producer"

	"crestload/internal/exec"
)

type fakeProducerBackend struct {
	startErr error
	sendErr  error
	result   *primitive.SendResult
	messages []*primitive.Message
	shutdown int
}

func (f *fakeProducerBackend) Start() error    { return f.startErr }
func (f *fakeProducerBackend) Shutdown() error { f.shutdown++; return nil }
func (f *fakeProducerBackend) SendSync(_ context.Context, messages ...*primitive.Message) (*primitive.SendResult, error) {
	f.messages = append(f.messages, messages...)
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return f.result, nil
}

type fakeConsumerBackend struct {
	startErr     error
	subscribeErr error
	handler      func(context.Context, ...*primitive.MessageExt) (consumer.ConsumeResult, error)
	topic        string
	selector     consumer.MessageSelector
	shutdown     int
}

func (f *fakeConsumerBackend) Start() error    { return f.startErr }
func (f *fakeConsumerBackend) Shutdown() error { f.shutdown++; return nil }
func (f *fakeConsumerBackend) Subscribe(topic string, selector consumer.MessageSelector, handler func(context.Context, ...*primitive.MessageExt) (consumer.ConsumeResult, error)) error {
	f.topic = topic
	f.selector = selector
	f.handler = handler
	return f.subscribeErr
}

func TestRocketMQDefaultConstructors(t *testing.T) {
	producer, err := defaultRocketMQClientProducer(
		producer.WithNameServer([]string{"127.0.0.1:1"}), producer.WithGroupName("g"))
	if err != nil || producer == nil {
		t.Fatalf("default producer = %v %v", producer, err)
	}
	if err := producer.Shutdown(); err != nil {
		t.Fatalf("producer shutdown: %v", err)
	}
	// The upstream push consumer panics when Shutdown runs before Start, so the
	// unstarted instance is left to process exit (it owns no running goroutines).
	consumerBackend, err := defaultRocketMQPushConsumer(
		consumer.WithNameServer([]string{"127.0.0.1:1"}), consumer.WithGroupName("g"))
	if err != nil || consumerBackend == nil {
		t.Fatalf("default consumer = %v %v", consumerBackend, err)
	}
}

func TestOpenRocketMQProducer(t *testing.T) {
	old := newRocketMQClientProducer
	defer func() { newRocketMQClientProducer = old }()
	newRocketMQClientProducer = func(...producer.Option) (rmqProducerBackend, error) { return nil, errors.New("new boom") }
	if _, err := openRocketMQProducer(exec.RocketMQConfig{}); err == nil {
		t.Fatal("constructor error ignored")
	}
	backend := &fakeProducerBackend{startErr: errors.New("start boom")}
	newRocketMQClientProducer = func(...producer.Option) (rmqProducerBackend, error) { return backend, nil }
	if _, err := openRocketMQProducer(exec.RocketMQConfig{NameServer: []string{"h"}}); err == nil {
		t.Fatal("start error ignored")
	}
	backend.startErr = nil
	producer, err := openRocketMQProducer(exec.RocketMQConfig{
		NameServer: []string{"h"}, Group: "g", Namespace: "ns",
		AccessKey: "ak", SecretKey: "sk", SendTimeout: time.Second,
	})
	if err != nil {
		t.Fatalf("open producer: %v", err)
	}
	if err := producer.Shutdown(); err != nil || backend.shutdown != 1 {
		t.Fatalf("shutdown = %v/%d", err, backend.shutdown)
	}
	var nilProducer *rocketMQProducerClient
	if err := nilProducer.Shutdown(); err != nil {
		t.Fatalf("nil shutdown = %v", err)
	}
}

func TestRocketMQProducerSend(t *testing.T) {
	backend := &fakeProducerBackend{result: &primitive.SendResult{MsgID: "id-1"}}
	producer := &rocketMQProducerClient{producer: backend}
	id, err := producer.Send(context.Background(), &exec.RocketMQRequest{Topic: "t", Tag: "tag", Key: "key", Body: []byte("body")})
	if err != nil || id != "id-1" {
		t.Fatalf("send = %q %v", id, err)
	}
	if len(backend.messages) != 1 || backend.messages[0].Topic != "t" || string(backend.messages[0].Body) != "body" {
		t.Fatalf("messages = %+v", backend.messages)
	}
	if backend.messages[0].GetTags() != "tag" {
		t.Fatalf("tag = %q", backend.messages[0].GetTags())
	}
	backend.result = nil
	if id, err := producer.Send(context.Background(), &exec.RocketMQRequest{Topic: "t"}); err != nil || id != "" {
		t.Fatalf("nil result = %q %v", id, err)
	}
	backend.sendErr = errors.New("send boom")
	if _, err := producer.Send(context.Background(), &exec.RocketMQRequest{Topic: "t"}); err == nil {
		t.Fatal("send error ignored")
	}
}

func TestOpenRocketMQConsumer(t *testing.T) {
	old := newRocketMQPushConsumer
	defer func() { newRocketMQPushConsumer = old }()
	newRocketMQPushConsumer = func(...consumer.Option) (rmqConsumerBackend, error) { return nil, errors.New("new boom") }
	if _, err := openRocketMQConsumer(exec.RocketMQConfig{}, "t", ""); err == nil {
		t.Fatal("constructor error ignored")
	}
	subErr := &fakeConsumerBackend{subscribeErr: errors.New("subscribe boom")}
	newRocketMQPushConsumer = func(...consumer.Option) (rmqConsumerBackend, error) { return subErr, nil }
	if _, err := openRocketMQConsumer(exec.RocketMQConfig{}, "t", "tag"); err == nil {
		t.Fatal("subscribe error ignored")
	}
	startErr := &fakeConsumerBackend{startErr: errors.New("start boom")}
	newRocketMQPushConsumer = func(...consumer.Option) (rmqConsumerBackend, error) { return startErr, nil }
	if _, err := openRocketMQConsumer(exec.RocketMQConfig{}, "t", ""); err == nil {
		t.Fatal("start error ignored")
	}
	backend := &fakeConsumerBackend{}
	newRocketMQPushConsumer = func(...consumer.Option) (rmqConsumerBackend, error) { return backend, nil }
	consumerClient, err := openRocketMQConsumer(exec.RocketMQConfig{
		NameServer: []string{"h"}, Group: "g", Namespace: "ns", AccessKey: "ak", SecretKey: "sk", ConsumeWhere: "first",
	}, "topic", "tag")
	if err != nil {
		t.Fatalf("open consumer: %v", err)
	}
	if backend.topic != "topic" || backend.selector.Expression != "tag" || backend.selector.Type != consumer.TAG {
		t.Fatalf("subscription = %+v", backend)
	}
	handler := backend.handler
	if _, err := openRocketMQConsumer(exec.RocketMQConfig{ConsumeWhere: "last"}, "topic", ""); err != nil {
		t.Fatalf("open consumer without tag: %v", err)
	}
	clientImpl, ok := consumerClient.(*rocketMQConsumerClient)
	if !ok {
		t.Fatalf("unexpected client type %T", consumerClient)
	}
	result, err := handler(context.Background(), nil, &primitive.MessageExt{Message: primitive.Message{Body: []byte("hello")}})
	if err != nil || result != consumer.ConsumeSuccess {
		t.Fatalf("handler = %v %v", result, err)
	}
	if body := <-clientImpl.messages; string(body) != "hello" {
		t.Fatalf("delivered body = %q", body)
	}
	for i := 0; i < cap(clientImpl.messages); i++ {
		clientImpl.messages <- []byte("full")
	}
	if _, err := handler(context.Background(), &primitive.MessageExt{Message: primitive.Message{Body: []byte("dropped")}}); err != nil {
		t.Fatalf("full handler error: %v", err)
	}
	if len(clientImpl.messages) != cap(clientImpl.messages) {
		t.Fatalf("full channel length = %d", len(clientImpl.messages))
	}
	if err := consumerClient.Shutdown(); err != nil || backend.shutdown != 1 {
		t.Fatalf("shutdown = %v/%d", err, backend.shutdown)
	}
	var nilConsumer *rocketMQConsumerClient
	if err := nilConsumer.Shutdown(); err != nil {
		t.Fatalf("nil shutdown = %v", err)
	}
}

func TestRocketMQConsumerPoll(t *testing.T) {
	backend := &fakeConsumerBackend{}
	realClient := &rocketMQConsumerClient{consumer: backend, messages: make(chan []byte, 2)}
	go func() {
		time.Sleep(10 * time.Millisecond)
		realClient.messages <- []byte("payload")
	}()
	body, err := realClient.Poll(context.Background(), time.Second)
	if err != nil || string(body) != "payload" {
		t.Fatalf("poll = %q %v", body, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := realClient.Poll(ctx, time.Second); err == nil {
		t.Fatal("canceled poll accepted")
	}
	if _, err := realClient.Poll(context.Background(), time.Millisecond); err == nil {
		t.Fatal("timeout poll accepted")
	}
}
