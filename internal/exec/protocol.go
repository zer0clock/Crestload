package exec

import (
	"context"
	"time"
)

// ProtocolKind identifies a wire protocol or a reusable connection kind.
type ProtocolKind string

const (
	ProtocolWebSocket  ProtocolKind = "websocket"
	ProtocolMySQL      ProtocolKind = "mysql"
	ProtocolClickHouse ProtocolKind = "clickhouse"
	ProtocolKafka      ProtocolKind = "kafka"
)

// Connection is a resolved, run-scoped connection configuration. Exactly one
// of the protocol-specific pointers is set, matching Kind.
type Connection struct {
	Name       string
	Kind       ProtocolKind
	MySQL      *MySQLConfig
	ClickHouse *ClickHouseConfig
	Kafka      *KafkaConfig
}

// MySQLConfig describes one database/sql MySQL pool.
type MySQLConfig struct {
	Host            string
	Port            int
	User            string
	Password        string
	Database        string
	Params          map[string]string
	TLS             string // disabled|true|skip-verify
	MaxOpen         int
	MaxIdle         int
	ConnMaxLifetime time.Duration
	DialTimeout     time.Duration
}

// ClickHouseConfig describes a ClickHouse HTTP endpoint.
type ClickHouseConfig struct {
	BaseURL       string
	Database      string
	Username      string
	Password      string
	Headers       map[string]string
	Params        map[string]string
	TLSSkipVerify bool
}

// KafkaSASL is the SASL configuration accepted by the Kafka driver.
type KafkaSASL struct {
	Mechanism string // plain|scram-sha-256|scram-sha-512
	Username  string
	Password  string
}

// KafkaConfig describes a Kafka cluster connection.
type KafkaConfig struct {
	Brokers       []string
	ClientID      string
	TLSSkipVerify bool
	SASL          *KafkaSASL
	Acks          string // all|1|0
	DialTimeout   time.Duration
}

// WebSocketRequest is one rendered WebSocket operation.
type WebSocketRequest struct {
	URL            string
	Headers        map[string]string
	SendType       string // text|binary
	Send           bool
	Payload        []byte
	ExpectReply    bool
	ExpectContains string
	Reuse          bool
}

// SQLRequest is one rendered MySQL or ClickHouse operation.
type SQLRequest struct {
	Mode    string // query|exec (MySQL); ClickHouse is always query
	Query   string
	Args    []any
	MaxRows int
}

// KafkaRequest is one rendered Kafka produce or consume operation.
type KafkaRequest struct {
	Action     string // produce|consume
	Topic      string
	Key        string
	Value      []byte
	Headers    map[string]string
	Group      string
	Start      string // earliest|latest (consume)
	MaxRecords int
	MinRecords int
}

// ProtocolRequest is a fully rendered non-HTTP operation. The Host executes it
// exactly once, records request metrics and applies Check.
type ProtocolRequest struct {
	Kind         ProtocolKind
	Name         string
	Connection   string
	Timeout      time.Duration
	Capture      bool
	MaxBodyBytes int64
	Check        func(*HTTPResponse) error
	WebSocket    *WebSocketRequest
	SQL          *SQLRequest
	Kafka        *KafkaRequest
}

// ProtocolHost is implemented per VU by the engine when non-HTTP protocols are
// available. It is optional so existing Host implementations keep working.
type ProtocolHost interface {
	DoProtocol(ctx context.Context, req *ProtocolRequest) *HTTPResponse
}
