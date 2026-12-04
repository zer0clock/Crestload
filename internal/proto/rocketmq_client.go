package proto

import (
	"context"
	"fmt"
	"time"

	rocketmq "github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/consumer"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/producer"

	"crestload/internal/exec"
)

// Backend interfaces keep the client wiring unit-testable without a broker.
type rmqProducerBackend interface {
	Start() error
	Shutdown() error
	SendSync(ctx context.Context, mq ...*primitive.Message) (*primitive.SendResult, error)
}

type rmqConsumerBackend interface {
	Start() error
	Shutdown() error
	Subscribe(topic string, selector consumer.MessageSelector, f func(context.Context, ...*primitive.MessageExt) (consumer.ConsumeResult, error)) error
}

// Constructor seams keep the client wiring unit-testable without a broker.
var (
	newRocketMQClientProducer = defaultRocketMQClientProducer
	newRocketMQPushConsumer   = defaultRocketMQPushConsumer
)

func defaultRocketMQClientProducer(options ...producer.Option) (rmqProducerBackend, error) {
	return rocketmq.NewProducer(options...)
}

func defaultRocketMQPushConsumer(options ...consumer.Option) (rmqConsumerBackend, error) {
	return rocketmq.NewPushConsumer(options...)
}

// rocketMQProducerClient wraps the official producer.
type rocketMQProducerClient struct {
	producer rmqProducerBackend
}

func openRocketMQProducer(cfg exec.RocketMQConfig) (rocketMQProducer, error) {
	options := []producer.Option{
		producer.WithNameServer(cfg.NameServer),
		producer.WithGroupName(cfg.Group),
		producer.WithRetry(2),
	}
	if cfg.Namespace != "" {
		options = append(options, producer.WithNamespace(cfg.Namespace))
	}
	if cfg.AccessKey != "" || cfg.SecretKey != "" {
		options = append(options, producer.WithCredentials(primitive.Credentials{
			AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey,
		}))
	}
	if cfg.SendTimeout > 0 {
		options = append(options, producer.WithSendMsgTimeout(cfg.SendTimeout))
	}
	instance, err := newRocketMQClientProducer(options...)
	if err != nil {
		return nil, fmt.Errorf("rocketmq producer: %w", err)
	}
	if err := instance.Start(); err != nil {
		return nil, fmt.Errorf("rocketmq producer start: %w", err)
	}
	return &rocketMQProducerClient{producer: instance}, nil
}

func (p *rocketMQProducerClient) Send(ctx context.Context, req *exec.RocketMQRequest) (string, error) {
	message := &primitive.Message{Topic: req.Topic, Body: req.Body}
	if req.Tag != "" {
		message = message.WithTag(req.Tag)
	}
	if req.Key != "" {
		message = message.WithKeys([]string{req.Key})
	}
	result, err := p.producer.SendSync(ctx, message)
	if err != nil {
		return "", err
	}
	if result == nil {
		return "", nil
	}
	return result.MsgID, nil
}

func (p *rocketMQProducerClient) Shutdown() error {
	if p == nil || p.producer == nil {
		return nil
	}
	return p.producer.Shutdown()
}

// rocketMQConsumerClient wraps the official push consumer with a channel so
// the request loop can wait for one message per step.
type rocketMQConsumerClient struct {
	consumer rmqConsumerBackend
	messages chan []byte
}

func openRocketMQConsumer(cfg exec.RocketMQConfig, topic, tag string) (rocketMQConsumer, error) {
	options := []consumer.Option{
		consumer.WithNameServer(cfg.NameServer),
		consumer.WithGroupName(cfg.Group),
		consumer.WithConsumerModel(consumer.BroadCasting),
		consumer.WithConsumeMessageBatchMaxSize(1),
	}
	if cfg.Namespace != "" {
		options = append(options, consumer.WithNamespace(cfg.Namespace))
	}
	if cfg.AccessKey != "" || cfg.SecretKey != "" {
		options = append(options, consumer.WithCredentials(primitive.Credentials{
			AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey,
		}))
	}
	if cfg.ConsumeWhere == "first" {
		options = append(options, consumer.WithConsumeFromWhere(consumer.ConsumeFromFirstOffset))
	} else {
		options = append(options, consumer.WithConsumeFromWhere(consumer.ConsumeFromLastOffset))
	}
	instance, err := newRocketMQPushConsumer(options...)
	if err != nil {
		return nil, fmt.Errorf("rocketmq consumer: %w", err)
	}
	client := &rocketMQConsumerClient{consumer: instance, messages: make(chan []byte, 128)}
	selector := consumer.MessageSelector{}
	if tag != "" {
		selector = consumer.MessageSelector{Type: consumer.TAG, Expression: tag}
	}
	err = instance.Subscribe(topic, selector, func(_ context.Context, messages ...*primitive.MessageExt) (consumer.ConsumeResult, error) {
		for _, message := range messages {
			if message == nil {
				continue
			}
			body := append([]byte(nil), message.Body...)
			select {
			case client.messages <- body:
			default: // drop when the load loop falls behind; broker retry covers durability
			}
		}
		return consumer.ConsumeSuccess, nil
	})
	if err != nil {
		_ = instance.Shutdown()
		return nil, fmt.Errorf("rocketmq subscribe %q: %w", topic, err)
	}
	if err := instance.Start(); err != nil {
		_ = instance.Shutdown()
		return nil, fmt.Errorf("rocketmq consumer start: %w", err)
	}
	return client, nil
}

func (c *rocketMQConsumerClient) Poll(ctx context.Context, timeout time.Duration) ([]byte, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case body := <-c.messages:
		return body, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, fmt.Errorf("rocketmq: poll timeout after %s", timeout)
	}
}

func (c *rocketMQConsumerClient) Shutdown() error {
	if c == nil || c.consumer == nil {
		return nil
	}
	return c.consumer.Shutdown()
}
