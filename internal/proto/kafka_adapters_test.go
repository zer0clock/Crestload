package proto

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func testKafkaConfig(addrs []string) exec.KafkaConfig {
	return exec.KafkaConfig{Brokers: addrs, ClientID: "crestload-test", Acks: "all", DialTimeout: 2 * time.Second}
}

func TestKafkaOptionsErrors(t *testing.T) {
	if _, err := kafkaOptions(exec.KafkaConfig{}); err == nil {
		t.Fatal("expected brokers error")
	}
	if _, err := kafkaOptions(exec.KafkaConfig{Brokers: []string{"b"}, Acks: "bogus"}); err == nil {
		t.Fatal("expected acks error")
	}
	if _, err := kafkaOptions(exec.KafkaConfig{Brokers: []string{"b"}, SASL: &exec.KafkaSASL{Mechanism: "kerberos"}}); err == nil {
		t.Fatal("expected sasl error")
	}
	for _, mechanism := range []string{"plain", "scram-sha-256", "scram-sha-512"} {
		if _, err := kafkaOptions(exec.KafkaConfig{Brokers: []string{"b"}, SASL: &exec.KafkaSASL{Mechanism: mechanism, Username: "u", Password: "p"}}); err != nil {
			t.Fatalf("%s: %v", mechanism, err)
		}
	}
	if _, err := kafkaOptions(exec.KafkaConfig{Brokers: []string{"b"}, TLSSkipVerify: true, Acks: "0"}); err != nil {
		t.Fatalf("tls/noack: %v", err)
	}
	if _, err := kafkaOptions(exec.KafkaConfig{Brokers: []string{"b"}, Acks: "1"}); err != nil {
		t.Fatalf("leader ack: %v", err)
	}
}

func TestKafkaAdaptersWithKfake(t *testing.T) {
	cluster, err := kfake.NewCluster(kfake.SeedTopics(1, "topic"), kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	defer cluster.Close()
	cfg := testKafkaConfig(cluster.ListenAddrs())

	consumer, err := newKafkaConsumer(cfg, "test-group", "topic", "latest")
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	// Establish the group and the initial end offset before producing.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	_, _ = consumer.Poll(ctx, 1)
	cancel()

	producer, err := newKafkaProducer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	partition, offset, err := producer.Produce(context.Background(), kafkaRecord{
		Topic: "topic", Key: []byte("k"), Value: []byte("v"),
		Headers: map[string]string{"h": "x"},
	})
	producer.Close()
	if err != nil {
		t.Fatalf("produce: %v", err)
	}
	if partition != 0 || offset != 0 {
		t.Fatalf("partition/offset = %d/%d", partition, offset)
	}

	ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	records, err := consumer.Poll(ctx, 1)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if len(records) != 1 || string(records[0].Value) != "v" || string(records[0].Key) != "k" || records[0].Headers["h"] != "x" {
		t.Fatalf("records = %+v", records)
	}
}

func TestKafkaAdapterErrors(t *testing.T) {
	cluster, err := kfake.NewCluster(kfake.SeedTopics(1, "topic"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := testKafkaConfig(cluster.ListenAddrs())
	producer, err := newKafkaProducer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	consumer, err := newKafkaConsumer(cfg, "g", "topic", "latest")
	if err != nil {
		t.Fatal(err)
	}
	cluster.Close()
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, _, err := producer.Produce(ctx, kafkaRecord{Topic: "topic"}); err == nil {
		t.Fatal("expected produce error after close")
	}
	if _, err := consumer.Poll(ctx, 1); err == nil {
		t.Fatal("expected poll error after close")
	}
	producer.Close()
	consumer.Close()
}

func TestKafkaAdapterCreationErrors(t *testing.T) {
	if _, err := newKafkaProducer(exec.KafkaConfig{}); err == nil || !strings.Contains(err.Error(), "brokers") {
		t.Fatalf("producer config = %v", err)
	}
	if _, err := newKafkaConsumer(exec.KafkaConfig{Brokers: []string{"127.0.0.1:1"}, Acks: "bogus"}, "g", "t", "latest"); err == nil {
		t.Fatal("expected consumer config error")
	}
}

func TestKafkaAdapterInvalidBrokerAddress(t *testing.T) {
	// kgo.NewClient rejects malformed seed broker addresses; the adapters
	// must surface the error instead of wrapping a nil client that panics
	// on first Produce/Poll.
	cfg := exec.KafkaConfig{Brokers: []string{"127.0.0.1:notaport"}, ClientID: "crestload-test"}
	if _, err := newKafkaProducer(cfg); err == nil || !strings.Contains(err.Error(), "kafka client") {
		t.Fatalf("producer invalid broker = %v", err)
	}
	if _, err := newKafkaConsumer(cfg, "g", "t", "latest"); err == nil || !strings.Contains(err.Error(), "kafka client") {
		t.Fatalf("consumer invalid broker = %v", err)
	}
}

func kafkaVU(t *testing.T, cfg exec.KafkaConfig) *VU {
	t.Helper()
	rt, err := newRuntime("run", map[string]exec.Connection{
		"kafka": {Name: "kafka", Kind: exec.ProtocolKafka, Kafka: &cfg},
	}, deps{})
	if err != nil {
		t.Fatal(err)
	}
	vu := rt.NewVU(1)
	t.Cleanup(vu.Close)
	return vu
}

func TestKafkaConsumeEarliestReadsExistingRecords(t *testing.T) {
	cluster, err := kfake.NewCluster(kfake.SeedTopics(1, "topic"), kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	defer cluster.Close()
	cfg := testKafkaConfig(cluster.ListenAddrs())
	producer, err := newKafkaProducer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := producer.Produce(context.Background(), kafkaRecord{Topic: "topic", Value: []byte("stock")}); err != nil {
		t.Fatalf("produce stock: %v", err)
	}
	producer.Close()

	vu := kafkaVU(t, cfg)
	req := &exec.ProtocolRequest{
		Kind: exec.ProtocolKafka, Connection: "kafka", Capture: true,
		Kafka: &exec.KafkaRequest{Action: "consume", Topic: "topic", Group: "earliest-group", Start: "earliest", MinRecords: 1},
	}
	// Group join and partition assignment are asynchronous; bounded polls
	// may return empty until the pre-existing record is fetched.
	deadline := time.Now().Add(5 * time.Second)
	var resp *exec.HTTPResponse
	for {
		resp = vu.Do(context.Background(), req)
		if resp.Outcome == model.OutcomeSuccess || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resp.Outcome != model.OutcomeSuccess || string(resp.Body) != "stock" {
		t.Fatalf("earliest consume = %+v body=%s", resp, resp.Body)
	}
}

func TestKafkaConsumeEmptyTopicMinZeroSucceeds(t *testing.T) {
	cluster, err := kfake.NewCluster(kfake.SeedTopics(1, "topic"), kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	defer cluster.Close()
	vu := kafkaVU(t, testKafkaConfig(cluster.ListenAddrs()))
	req := &exec.ProtocolRequest{
		Kind: exec.ProtocolKafka, Connection: "kafka",
		Kafka: &exec.KafkaRequest{Action: "consume", Topic: "topic", Group: "empty-group", MinRecords: 0},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	resp := vu.Do(ctx, req)
	if resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("empty min0 = %+v", resp)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("empty poll took %v, want a bounded fast return", elapsed)
	}
}

func TestKafkaPollCallerDeadlineMidRoundPropagates(t *testing.T) {
	cluster, err := kfake.NewCluster(kfake.SeedTopics(1, "topic"), kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	defer cluster.Close()
	consumer, err := newKafkaConsumer(testKafkaConfig(cluster.ListenAddrs()), "g", "topic", "latest")
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	// The caller deadline (100ms) fires inside the 500ms poll round: the
	// operation timeout must propagate, not be swallowed as an empty round.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := consumer.Poll(ctx, 1); err == nil {
		t.Fatal("expected caller deadline error")
	}
}
