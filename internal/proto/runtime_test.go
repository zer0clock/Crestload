package proto

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func testConnections(t *testing.T) map[string]exec.Connection {
	t.Helper()
	return map[string]exec.Connection{
		"db": {Name: "db", Kind: exec.ProtocolMySQL, MySQL: &exec.MySQLConfig{
			Host: "127.0.0.1", Port: 3306, User: "u", Database: "d", MaxOpen: 4, MaxIdle: 2,
		}},
		"ck": {Name: "ck", Kind: exec.ProtocolClickHouse, ClickHouse: &exec.ClickHouseConfig{BaseURL: "http://127.0.0.1:8123"}},
		"kafka": {Name: "kafka", Kind: exec.ProtocolKafka, Kafka: &exec.KafkaConfig{
			Brokers: []string{"127.0.0.1:9092"}, ClientID: "c", Acks: "all",
		}},
	}
}

func TestNewRuntimeValidation(t *testing.T) {
	cases := []struct {
		name string
		conn exec.Connection
		want string
	}{
		{"mysql nil", exec.Connection{Name: "x", Kind: exec.ProtocolMySQL}, "missing mysql config"},
		{"ck nil", exec.Connection{Name: "x", Kind: exec.ProtocolClickHouse}, "missing clickhouse config"},
		{"kafka nil", exec.Connection{Name: "x", Kind: exec.ProtocolKafka}, "missing kafka config"},
		{"postgres nil", exec.Connection{Name: "x", Kind: exec.ProtocolPostgres}, "missing postgres config"},
		{"redis nil", exec.Connection{Name: "x", Kind: exec.ProtocolRedis}, "missing redis config"},
		{"grpc nil", exec.Connection{Name: "x", Kind: exec.ProtocolGRPC}, "missing grpc config"},
		{"kind", exec.Connection{Name: "x", Kind: "amqp"}, "unsupported connection kind"},
		{"mqtt nil", exec.Connection{Name: "x", Kind: exec.ProtocolMQTT}, "missing mqtt config"},
		{"rocketmq nil", exec.Connection{Name: "x", Kind: exec.ProtocolRocketMQ}, "missing rocketmq config"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewRuntime("run", map[string]exec.Connection{"x": tc.conn})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	rt, err := NewRuntime("run", nil)
	if err != nil {
		t.Fatalf("nil connections: %v", err)
	}
	rt.Close()
}

func TestRuntimeConnectionLookup(t *testing.T) {
	rt := mustRuntime(t)
	if _, err := rt.connection("missing"); err == nil {
		t.Fatal("expected missing connection error")
	}
	conn, err := rt.connection("db")
	if err != nil || conn.Kind != exec.ProtocolMySQL {
		t.Fatalf("conn = %+v %v", conn, err)
	}
	_, err = rt.mysqlPool(exec.Connection{Name: "ck", Kind: exec.ProtocolClickHouse, ClickHouse: &exec.ClickHouseConfig{}})
	if err == nil || !strings.Contains(err.Error(), "not mysql") {
		t.Fatalf("mysql kind: %v", err)
	}
	_, err = rt.clickHouseClient(exec.Connection{Name: "db", Kind: exec.ProtocolMySQL, MySQL: &exec.MySQLConfig{}})
	if err == nil || !strings.Contains(err.Error(), "not clickhouse") {
		t.Fatalf("ck kind: %v", err)
	}
	_, err = rt.producer(exec.Connection{Name: "db", Kind: exec.ProtocolMySQL, MySQL: &exec.MySQLConfig{}})
	if err == nil || !strings.Contains(err.Error(), "not kafka") {
		t.Fatalf("producer kind: %v", err)
	}
	_, err = rt.newConsumer(exec.Connection{Name: "db", Kind: exec.ProtocolMySQL, MySQL: &exec.MySQLConfig{}}, "g", "t", "latest")
	if err == nil || !strings.Contains(err.Error(), "not kafka") {
		t.Fatalf("consumer kind: %v", err)
	}
}

func TestVUDispatchAndClose(t *testing.T) {
	rt := mustRuntime(t)
	vu := rt.NewVU(1)
	if resp := vu.Do(context.Background(), nil); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("nil request = %+v", resp)
	}
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: "grpc"}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("unsupported = %+v", resp)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt2 := mustRuntime(t)
	vu2 := rt2.NewVU(2)
	if resp := vu2.Do(ctx, &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db"}); resp.Outcome != model.OutcomeSuccess || resp.Err != nil {
		t.Fatalf("canceled = %+v", resp)
	}
	vu.Close()
	vu.Close()
	vu3 := rt.NewVU(3)
	vu3.Close()
	if resp := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db"}); resp.ErrorClass != "protocol_closed" {
		t.Fatalf("closed = %+v", resp)
	}
}

func TestRuntimeCloseIdempotent(t *testing.T) {
	pool := &fakeSQLPool{}
	rt := mustRuntimeWithDeps(t, deps{openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return pool, nil }})
	conn, _ := rt.connection("db")
	if _, err := rt.mysqlPool(conn); err != nil {
		t.Fatal(err)
	}
	rt.Close()
	rt.Close()
	if pool.closed != 1 {
		t.Fatalf("pool close = %d", pool.closed)
	}
	if _, err := rt.mysqlPool(conn); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("closed pool: %v", err)
	}
	if _, err := rt.clickHouseClient(conn); err == nil {
		t.Fatal("closed ck")
	}
	if _, err := rt.producer(conn); err == nil {
		t.Fatal("closed producer")
	}
}

func mustRuntime(t *testing.T) *Runtime {
	t.Helper()
	rt, err := NewRuntime("run", testConnections(t))
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func mustRuntimeWithDeps(t *testing.T, d deps) *Runtime {
	t.Helper()
	if d.openDB == nil {
		d.openDB = func(exec.MySQLConfig, string) (sqlPool, error) { return &fakeSQLPool{}, nil }
	}
	if d.newProducer == nil {
		d.newProducer = func(exec.KafkaConfig) (kafkaProducer, error) { return &fakeKafkaProducer{}, nil }
	}
	if d.newConsumer == nil {
		d.newConsumer = func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) {
			return &fakeKafkaConsumer{}, nil
		}
	}
	if d.scan == nil {
		d.scan = func(rows *sql.Rows, dest ...any) error { return rows.Scan(dest...) }
	}
	if d.columns == nil {
		d.columns = func(rows *sql.Rows) ([]string, error) { return rows.Columns() }
	}
	rt, err := newRuntime("run", testConnections(t), d)
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func TestErrorHelpers(t *testing.T) {
	if class, outcome := classifyExecError(context.Background(), nil, "x"); class != "" || outcome != model.OutcomeSuccess {
		t.Fatalf("nil = %s %s", class, outcome)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if class, outcome := classifyExecError(ctx, errors.New("boom"), "x"); class != "" || outcome != model.OutcomeSuccess {
		t.Fatalf("canceled = %s %s", class, outcome)
	}
	dctx, dcancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer dcancel()
	if class, outcome := classifyExecError(dctx, errors.New("boom"), "x"); class != "x_timeout" || outcome != model.OutcomeTargetError {
		t.Fatalf("deadline = %s %s", class, outcome)
	}
	if class, outcome := classifyExecError(context.Background(), errors.New("connection refused"), "x"); class != "x_conn_refused" || outcome != model.OutcomeTargetError {
		t.Fatalf("network = %s %s", class, outcome)
	}
	if class, outcome := classifyExecError(context.Background(), errors.New("syntax"), "x"); class != "x" || outcome != model.OutcomeTargetError {
		t.Fatalf("plain = %s %s", class, outcome)
	}
	if got := exec.TruncateString(strings.Repeat("a", 2000), 1024); len(got) != 1027 {
		t.Fatalf("truncate = %d", len(got))
	}
	if containsFold("PONG", "pong") != true || containsFold("x", "") != true || containsFold("x", "y") {
		t.Fatal("containsFold")
	}
}
