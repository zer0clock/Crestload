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
	ProtocolGRPC       ProtocolKind = "grpc"
	ProtocolPostgres   ProtocolKind = "postgres"
	ProtocolRedis      ProtocolKind = "redis"
	ProtocolMQTT       ProtocolKind = "mqtt"
	ProtocolRocketMQ   ProtocolKind = "rocketmq"
)

// Connection is a resolved, run-scoped connection configuration. Exactly one
// of the protocol-specific pointers is set, matching Kind.
type Connection struct {
	Name       string
	Kind       ProtocolKind
	MySQL      *MySQLConfig
	ClickHouse *ClickHouseConfig
	Kafka      *KafkaConfig
	GRPC       *GRPCConfig
	Postgres   *PostgresConfig
	Redis      *RedisConfig
	MQTT       *MQTTConfig
	RocketMQ   *RocketMQConfig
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

// GRPCConfig describes one gRPC target connection.
type GRPCConfig struct {
	Target        string
	Authority     string
	TLS           bool
	TLSSkipVerify bool
	// ProtoFiles/ProtoImports compile descriptors from local .proto files.
	ProtoFiles   []string
	ProtoImports []string
	// Reflection discovers descriptors from the server (default when no files).
	Reflection  bool
	DialTimeout time.Duration
}

// GRPCRequest is one rendered gRPC unary call. Body is a protojson message.
type GRPCRequest struct {
	Method   string
	Body     []byte
	Metadata map[string]string
}

// PostgresConfig describes one PostgreSQL connection.
type PostgresConfig struct {
	Host            string
	Port            int
	User            string
	Password        string
	Database        string
	SSLMode         string
	Params          map[string]string
	MaxOpen         int
	MaxIdle         int
	ConnMaxLifetime time.Duration
	DialTimeout     time.Duration
}

// RedisConfig describes one Redis connection.
type RedisConfig struct {
	Addr          string
	Username      string
	Password      string
	DB            int
	TLS           bool
	TLSSkipVerify bool
	DialTimeout   time.Duration
}

// MQTTConfig describes one MQTT 3.1.1 broker connection.
type MQTTConfig struct {
	Addr          string
	Username      string
	Password      string
	TLS           bool
	TLSSkipVerify bool
	KeepAlive     time.Duration
	DialTimeout   time.Duration
}

// MQTTRequest is one rendered MQTT publish or subscribe operation.
type MQTTRequest struct {
	Action  string // publish|subscribe
	Topic   string
	Payload []byte
	QoS     int
	Retain  bool
}

// RocketMQConfig describes one RocketMQ cluster connection.
type RocketMQConfig struct {
	NameServer   []string
	Group        string
	AccessKey    string
	SecretKey    string
	Namespace    string
	SendTimeout  time.Duration
	ConsumeWhere string // first|last (consumer start offset)
}

// RocketMQRequest is one rendered RocketMQ produce or consume operation.
type RocketMQRequest struct {
	Action string // produce|consume
	Topic  string
	Tag    string
	Key    string
	Body   []byte
}

// WebSocketRequest is one rendered WebSocket operation.
type WebSocketRequest struct {
	// OmitTypeHeader is set when the caller only consumes the frame body.
	OmitTypeHeader bool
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

// RedisRequest is one rendered Redis command.
type RedisRequest struct {
	Command string
	Args    []string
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
	GRPC         *GRPCRequest
	Redis        *RedisRequest
	MQTT         *MQTTRequest
	RocketMQ     *RocketMQRequest
}

// ProtocolHost is implemented per VU by the engine when non-HTTP protocols are
// available. It is optional so existing Host implementations keep working.
type ProtocolHost interface {
	DoProtocol(ctx context.Context, req *ProtocolRequest) *HTTPResponse
}
