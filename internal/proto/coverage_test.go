package proto

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/coder/websocket"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestProtoCoverageResponseAndRuntime(t *testing.T) {
	if resp := failed("x", nil); resp.Err == nil || resp.ErrorClass != "x" {
		t.Fatalf("failed nil = %+v", resp)
	}
	producer := &fakeKafkaProducer{}
	rt := mustRuntimeWithDeps(t, deps{newProducer: func(exec.KafkaConfig) (kafkaProducer, error) { return producer, nil }})
	if _, err := rt.producer(exec.Connection{Name: "kafka", Kind: exec.ProtocolKafka, Kafka: &exec.KafkaConfig{Brokers: []string{"b"}}}); err != nil {
		t.Fatal(err)
	}
	ckConn := exec.Connection{Name: "ck", Kind: exec.ProtocolClickHouse, ClickHouse: &exec.ClickHouseConfig{BaseURL: "http://127.0.0.1:8123"}}
	if _, err := rt.clickHouseClient(ckConn); err != nil {
		t.Fatal(err)
	}
	rt.Close()
	if producer.closed != 1 {
		t.Fatalf("producer closed = %d", producer.closed)
	}
	if _, err := rt.newConsumer(ckConn, "g", "t", "latest"); err == nil {
		t.Fatal("expected closed runtime error")
	}
	if _, err := rt.newConsumer(exec.Connection{Name: "k", Kind: exec.ProtocolKafka, Kafka: &exec.KafkaConfig{}}, "g", "t", "latest"); err == nil {
		t.Fatal("expected closed runtime error")
	}
}

func TestProtoCoverageLookupErrors(t *testing.T) {
	rt := mustRuntime(t)
	vu := rt.NewVU(1)
	if resp := vu.doKafka(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Connection: "missing", Kafka: &exec.KafkaRequest{Topic: "t"}}); resp.ErrorClass != "connection_missing" {
		t.Fatalf("kafka missing = %+v", resp)
	}
	if resp := vu.doKafka(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Connection: "db", Kafka: &exec.KafkaRequest{Topic: "t"}}); resp.ErrorClass != "connection_kind" {
		t.Fatalf("kafka kind = %+v", resp)
	}
	if resp := vu.doMySQL(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db"}, exec.Connection{}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("mysql missing sql = %+v", resp)
	}
	if resp := vu.doClickHouse(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolClickHouse, Connection: "ck"}, exec.Connection{}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("ck missing sql = %+v", resp)
	}
	if err := errUnsupportedConnection("x"); err == nil {
		t.Fatal("expected unsupported connection error")
	}
	if resp := vu.doKafka(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Connection: "kafka", Kafka: nil}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("nil kafka request = %+v", resp)
	}
	if resp := vu.doKafka(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Connection: "kafka", Kafka: &exec.KafkaRequest{Action: "bogus", Topic: "t"}}); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("bad action = %+v", resp)
	}
}

func TestProtoCoverageKafkaCanceled(t *testing.T) {
	producer := &fakeKafkaProducer{produce: func(ctx context.Context, rec kafkaRecord) (int32, int64, error) {
		return 0, 0, context.Canceled
	}}
	consumer := &fakeKafkaConsumer{poll: func(ctx context.Context, max int) ([]kafkaRecord, error) {
		return nil, context.Canceled
	}}
	rt := mustRuntimeWithDeps(t, deps{
		newProducer: func(exec.KafkaConfig) (kafkaProducer, error) { return producer, nil },
		newConsumer: func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) { return consumer, nil },
	})
	vu := rt.NewVU(1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := &exec.ProtocolRequest{Kind: exec.ProtocolKafka, Connection: "kafka", Kafka: &exec.KafkaRequest{Action: "produce", Topic: "t"}}
	if resp := vu.doKafka(ctx, req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled produce = %+v", resp)
	}
	req.Kafka.Action = "consume"
	req.Kafka.MinRecords = 1
	if resp := vu.doKafka(ctx, req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled consume = %+v", resp)
	}
	empty := &fakeKafkaConsumer{poll: func(context.Context, int) ([]kafkaRecord, error) { return nil, nil }}
	rt2 := mustRuntimeWithDeps(t, deps{newConsumer: func(exec.KafkaConfig, string, string, string) (kafkaConsumer, error) { return empty, nil }})
	vu2 := rt2.NewVU(2)
	if resp := vu2.doKafka(ctx, req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled empty consume = %+v", resp)
	}
}

func TestProtoCoverageMySQLBranches(t *testing.T) {
	cfg := exec.MySQLConfig{Host: "127.0.0.1", Port: 3306, User: "u", Database: "d", DialTimeout: time.Second}
	pool, err := openMySQLPool(cfg, "u@tcp(127.0.0.1:3306)/d")
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	pool.Close()
	if pool, err := openMySQLPool(cfg, "bad@@dsn"); err == nil {
		pool.Close()
	} else if pool != nil {
		t.Fatal("expected nil pool")
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	columnsErr := errors.New("columns")
	rt := mustRuntimeWithDeps(t, deps{
		openDB:  func(exec.MySQLConfig, string) (sqlPool, error) { return db, nil },
		columns: func(*sql.Rows) ([]string, error) { return nil, columnsErr },
	})
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	vu := rt.NewVU(1)
	req := &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db", Capture: true, SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"}}
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("columns error = %+v", resp)
	}

	db2, mock2, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	rt2 := mustRuntimeWithDeps(t, deps{
		openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return db2, nil },
		scan:   func(*sql.Rows, ...any) error { return errors.New("scan") },
	})
	mock2.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	vu2 := rt2.NewVU(2)
	if resp := vu2.Do(context.Background(), req); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("scan error = %+v", resp)
	}

	db3, mock3, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db3.Close()
	rt3 := newRuntimeForDB(t, db3)
	mock3.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
	vu3 := rt3.NewVU(3)
	reqNoMax := &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db", Capture: true, SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"}}
	if resp := vu3.Do(context.Background(), reqNoMax); resp.Outcome != model.OutcomeSuccess || len(resp.Body) == 0 {
		t.Fatalf("max rows default = %+v", resp)
	}

	pool2 := &fakeSQLPool{query: func(context.Context, string, ...any) (*sql.Rows, error) { return nil, context.Canceled }}
	rt4 := mustRuntimeWithDeps(t, deps{openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return pool2, nil }})
	vu4 := rt4.NewVU(4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if resp := vu4.Do(ctx, req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled mysql = %+v", resp)
	}
}

func newRuntimeForDB(t *testing.T, db *sql.DB) *Runtime {
	t.Helper()
	rt := mustRuntimeWithDeps(t, deps{openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return db, nil }})
	return rt
}

func TestProtoCoverageClickHouseCanceled(t *testing.T) {
	var calls atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte("{}"))
	}))
	defer slow.Close()
	rt, conn := chRuntime(t, slow.URL)
	vu := rt.NewVU(1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if resp := vu.doClickHouse(ctx, chRequest(true, 0), conn); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled ck = %+v", resp)
	}
	cancel()

	partial := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			_, _ = w.Write([]byte("a"))
			f.Flush()
		}
		<-r.Context().Done()
	}))
	defer partial.Close()
	rt2, conn2 := chRuntime(t, partial.URL)
	vu2 := rt2.NewVU(2)
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel2() }()
	if resp := vu2.doClickHouse(ctx2, chRequest(true, 0), conn2); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled read = %+v", resp)
	}
	cancel2()
}

func TestProtoCoverageWebSocketExtras(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		_ = c.Write(ctx, typ, data)
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.Name = ""
	req.WebSocket.Headers = map[string]string{"X-Test": "1"}
	req.WebSocket.SendType = "binary"
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess || resp.Header.Get("X-WebSocket-Type") != "binary" {
		t.Fatalf("binary/name = %+v", resp)
	}
	if resp := wsFailure(context.Background(), errors.New("x"), "ws_test", time.Now(), 0, 0); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("ws failure = %+v", resp)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if resp := wsFailure(ctx, errors.New("x"), "ws_test", time.Now(), 0, 0); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("ws canceled failure = %+v", resp)
	}
}

func TestProtoCoverageWebSocketReuseCleanup(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		c.CloseNow()
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.Reuse = true
	req.WebSocket.ExpectReply = true
	resp := vu.Do(context.Background(), req)
	if resp.Outcome == model.OutcomeSuccess {
		t.Fatalf("expected read failure: %+v", resp)
	}
	if len(vu.ws) != 0 {
		t.Fatalf("reuse map = %d", len(vu.ws))
	}
}

func TestProtoCoverageAdaptersCanceled(t *testing.T) {
	consumer, err := newKafkaConsumer(exec.KafkaConfig{Brokers: []string{"127.0.0.1:1"}}, "g", "t", "latest")
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := consumer.Poll(ctx, 1); err == nil {
		t.Fatal("expected canceled poll error")
	}
}

func TestProtoCoverageRemaining(t *testing.T) {
	rt := mustRuntime(t)
	vu := rt.NewVU(1)
	if resp := vu.doSql(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "missing"}); resp.ErrorClass != "connection_missing" {
		t.Fatalf("sql missing = %+v", resp)
	}
	if resp := vu.doSql(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "kafka"}); resp.ErrorClass != "connection_kind" {
		t.Fatalf("sql kind = %+v", resp)
	}
	pool := &fakeSQLPool{query: func(context.Context, string, ...any) (*sql.Rows, error) { return nil, context.Canceled }}
	rt2 := mustRuntimeWithDeps(t, deps{openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return pool, nil }})
	vu2 := rt2.NewVU(2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conn, _ := rt2.connection("db")
	if resp := vu2.doMySQL(ctx, &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db", Capture: true, SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"}}, conn); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled sql = %+v", resp)
	}
}

func TestProtoCoverageWebSocketReuseBranches(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, c *websocket.Conn) {
		_, _, _ = c.Read(ctx)
		_ = c.Write(ctx, websocket.MessageText, []byte("ok"))
		<-ctx.Done()
	})
	defer srv.Close()
	_, vu := wsRuntime(t, srv.URL)
	req := wsRequest(srv.URL)
	req.WebSocket.Reuse = true
	if resp := vu.Do(context.Background(), req); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("first = %+v", resp)
	}
	// Close the cached connection locally: the next write must fail through
	// the ws_send cleanup path.
	for _, c := range vu.ws {
		c.conn.CloseNow()
	}
	req2 := wsRequest(srv.URL)
	req2.WebSocket.Reuse = true
	req2.WebSocket.ExpectReply = false
	if resp := vu.Do(context.Background(), req2); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("send after close = %+v", resp)
	}
}
