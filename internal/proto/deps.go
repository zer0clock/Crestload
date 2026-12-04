package proto

import (
	"context"
	"database/sql"
	"time"

	"crestload/internal/exec"
)

// sqlPool is the subset of *sql.DB used by the MySQL driver. Tests inject a
// sqlmock pool through deps.
type sqlPool interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	Close() error
	SetMaxOpenConns(n int)
	SetMaxIdleConns(n int)
	SetConnMaxLifetime(d time.Duration)
}

// kafkaRecord is the protocol-neutral Kafka message representation.
type kafkaRecord struct {
	Topic     string
	Partition int32
	Offset    int64
	Key       []byte
	Value     []byte
	Headers   map[string]string
	Timestamp time.Time
}

type kafkaProducer interface {
	Produce(ctx context.Context, rec kafkaRecord) (partition int32, offset int64, err error)
	Close()
}

type kafkaConsumer interface {
	Poll(ctx context.Context, maxRecords int) ([]kafkaRecord, error)
	Close()
}

// deps holds the injectable driver seams. Production uses defaultDeps; tests
// replace only the expensive/external pieces.
type deps struct {
	openDB       func(cfg exec.MySQLConfig, dsn string) (sqlPool, error)
	openPostgres func(cfg exec.PostgresConfig, dsn string) (sqlPool, error)
	newProducer  func(cfg exec.KafkaConfig) (kafkaProducer, error)
	newConsumer  func(cfg exec.KafkaConfig, group, topic, start string) (kafkaConsumer, error)
	scan         func(rows *sql.Rows, dest ...any) error
	columns      func(rows *sql.Rows) ([]string, error)
}

var defaultDeps = deps{
	openDB:       openMySQLPool,
	openPostgres: openPostgresPool,
	newProducer:  newKafkaProducer,
	newConsumer:  newKafkaConsumer,
	scan:         func(rows *sql.Rows, dest ...any) error { return rows.Scan(dest...) },
	columns:      func(rows *sql.Rows) ([]string, error) { return rows.Columns() },
}
