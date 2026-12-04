package proto

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"crestload/internal/exec"
)

func kafkaOptions(cfg exec.KafkaConfig) ([]kgo.Opt, error) {
	if len(cfg.Brokers) == 0 {
		return nil, errors.New("kafka brokers are required")
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ClientID(cfg.ClientID),
	}
	if cfg.DialTimeout > 0 {
		opts = append(opts, kgo.DialTimeout(cfg.DialTimeout))
	}
	switch cfg.Acks {
	case "", "all":
		opts = append(opts, kgo.RequiredAcks(kgo.AllISRAcks()))
	case "1":
		opts = append(opts, kgo.RequiredAcks(kgo.LeaderAck()))
	case "0":
		opts = append(opts, kgo.RequiredAcks(kgo.NoAck()))
	default:
		return nil, fmt.Errorf("unsupported kafka acks %q", cfg.Acks)
	}
	if cfg.TLSSkipVerify {
		opts = append(opts, kgo.DialTLSConfig(&tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true,
		}))
	}
	if cfg.SASL != nil {
		auth := cfg.SASL
		switch auth.Mechanism {
		case "", "plain":
			opts = append(opts, kgo.SASL(plain.Auth{User: auth.Username, Pass: auth.Password}.AsMechanism()))
		case "scram-sha-256":
			opts = append(opts, kgo.SASL(scram.Auth{User: auth.Username, Pass: auth.Password}.AsSha256Mechanism()))
		case "scram-sha-512":
			opts = append(opts, kgo.SASL(scram.Auth{User: auth.Username, Pass: auth.Password}.AsSha512Mechanism()))
		default:
			return nil, fmt.Errorf("unsupported kafka sasl mechanism %q", auth.Mechanism)
		}
	}
	return opts, nil
}

type franzProducer struct {
	client *kgo.Client
}

func newKafkaProducer(cfg exec.KafkaConfig) (kafkaProducer, error) {
	opts, err := kafkaOptions(cfg)
	if err != nil {
		return nil, err
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka client: %w", err)
	}
	return &franzProducer{client: client}, nil
}

func (p *franzProducer) Produce(ctx context.Context, rec kafkaRecord) (int32, int64, error) {
	headers := make([]kgo.RecordHeader, 0, len(rec.Headers))
	for k, value := range rec.Headers {
		headers = append(headers, kgo.RecordHeader{Key: k, Value: []byte(value)})
	}
	result, err := p.client.ProduceSync(ctx, &kgo.Record{
		Topic: rec.Topic, Key: rec.Key, Value: rec.Value, Headers: headers,
	}).First()
	if err != nil {
		return 0, 0, err
	}
	return result.Partition, result.Offset, nil
}

func (p *franzProducer) Close() {
	p.client.Close()
}

type franzConsumer struct {
	client *kgo.Client
}

func newKafkaConsumer(cfg exec.KafkaConfig, group, topic, start string) (kafkaConsumer, error) {
	opts, err := kafkaOptions(cfg)
	if err != nil {
		return nil, err
	}
	reset := kgo.NewOffset().AtEnd()
	if start == "earliest" {
		reset = kgo.NewOffset().AtStart()
	}
	opts = append(opts,
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(reset),
		kgo.DisableAutoCommit(),
		kgo.FetchMaxWait(kafkaPollWait),
	)
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka client: %w", err)
	}
	return &franzConsumer{client: client}, nil
}

// kafkaPollWait bounds one Poll round. PollRecords only wakes on records or
// context completion (empty broker fetches do not return), so each round
// gets its own short deadline instead of the caller's operation deadline.
const kafkaPollWait = 500 * time.Millisecond

func (c *franzConsumer) Poll(ctx context.Context, maxRecords int) ([]kafkaRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Bounded poll: an empty round returns immediately so the caller decides
	// success vs kafka_empty from min_records instead of waiting for the
	// operation deadline. Buffered records are still returned on timeout.
	pollCtx, cancel := context.WithTimeout(ctx, kafkaPollWait)
	defer cancel()
	fetches := c.client.PollRecords(pollCtx, maxRecords)
	if err := fetches.Err(); err != nil {
		// The poll budget expiring with the caller context still alive is
		// an empty round, not an operation failure; a canceled caller
		// context or any driver error propagates.
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			if ctx.Err() == nil {
				return nil, nil
			}
		}
		return nil, err
	}
	records := fetches.Records()
	out := make([]kafkaRecord, 0, len(records))
	for _, record := range records {
		headers := make(map[string]string, len(record.Headers))
		for _, header := range record.Headers {
			headers[header.Key] = string(header.Value)
		}
		out = append(out, kafkaRecord{
			Topic: record.Topic, Partition: record.Partition, Offset: record.Offset,
			Key: record.Key, Value: record.Value, Headers: headers,
			Timestamp: record.Timestamp,
		})
	}
	return out, nil
}

func (c *franzConsumer) Close() {
	c.client.Close()
}
