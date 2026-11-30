package scenario

// v2 YAML/JSON structures. All of these are decoded by the top-level strict
// YAML decoder, so unknown fields are rejected. Compile errors use index/field
// paths; transaction steps keep line numbers through yamlStep.

type yamlConnection struct {
	Name       string                    `yaml:"name"`
	Kind       string                    `yaml:"kind"`
	MySQL      *yamlMySQLConnection      `yaml:"mysql"`
	ClickHouse *yamlClickHouseConnection `yaml:"clickhouse"`
	Kafka      *yamlKafkaConnection      `yaml:"kafka"`
	GRPC       *yamlGRPCConnection       `yaml:"grpc"`
	Postgres   *yamlPostgresConnection   `yaml:"postgres"`
	Redis      *yamlRedisConnection      `yaml:"redis"`
	MQTT       *yamlMQTTConnection       `yaml:"mqtt"`
	RocketMQ   *yamlRocketMQConnection   `yaml:"rocketmq"`
}

type yamlMySQLConnection struct {
	Host              string            `yaml:"host"`
	Port              int               `yaml:"port"`
	User              string            `yaml:"user"`
	Password          string            `yaml:"password"`
	Database          string            `yaml:"database"`
	Params            map[string]string `yaml:"params"`
	TLS               string            `yaml:"tls"`
	MaxOpen           int               `yaml:"max_open"`
	MaxIdle           int               `yaml:"max_idle"`
	ConnMaxLifetimeMS int               `yaml:"conn_max_lifetime_ms"`
	DialTimeoutMS     int               `yaml:"dial_timeout_ms"`
}

type yamlClickHouseConnection struct {
	BaseURL       string            `yaml:"base_url"`
	Database      string            `yaml:"database"`
	Username      string            `yaml:"username"`
	Password      string            `yaml:"password"`
	Headers       map[string]string `yaml:"headers"`
	Params        map[string]string `yaml:"params"`
	TLSSkipVerify bool              `yaml:"tls_skip_verify"`
}

type yamlKafkaConnection struct {
	Brokers       []string       `yaml:"brokers"`
	ClientID      string         `yaml:"client_id"`
	TLSSkipVerify bool           `yaml:"tls_skip_verify"`
	SASL          *yamlKafkaSASL `yaml:"sasl"`
	Acks          string         `yaml:"acks"`
	DialTimeoutMS int            `yaml:"dial_timeout_ms"`
}

type yamlMQTTConnection struct {
	Addr          string `yaml:"addr"`
	Username      string `yaml:"username"`
	Password      string `yaml:"password"`
	TLS           bool   `yaml:"tls"`
	TLSSkipVerify bool   `yaml:"tls_skip_verify"`
	KeepAliveMS   int    `yaml:"keepalive_ms"`
	DialTimeoutMS int    `yaml:"dial_timeout_ms"`
}

type yamlRocketMQConnection struct {
	NameServer    []string `yaml:"name_server"`
	Group         string   `yaml:"group"`
	AccessKey     string   `yaml:"access_key"`
	SecretKey     string   `yaml:"secret_key"`
	Namespace     string   `yaml:"namespace"`
	SendTimeoutMS int      `yaml:"send_timeout_ms"`
	ConsumeWhere  string   `yaml:"consume_where"`
}

type yamlPostgresConnection struct {
	Host              string            `yaml:"host"`
	Port              int               `yaml:"port"`
	User              string            `yaml:"user"`
	Password          string            `yaml:"password"`
	Database          string            `yaml:"database"`
	SSLMode           string            `yaml:"sslmode"`
	Params            map[string]string `yaml:"params"`
	MaxOpen           int               `yaml:"max_open"`
	MaxIdle           int               `yaml:"max_idle"`
	ConnMaxLifetimeMS int               `yaml:"conn_max_lifetime_ms"`
	DialTimeoutMS     int               `yaml:"dial_timeout_ms"`
}

type yamlRedisConnection struct {
	Addr          string `yaml:"addr"`
	Username      string `yaml:"username"`
	Password      string `yaml:"password"`
	DB            int    `yaml:"db"`
	TLS           bool   `yaml:"tls"`
	TLSSkipVerify bool   `yaml:"tls_skip_verify"`
	DialTimeoutMS int    `yaml:"dial_timeout_ms"`
}

type yamlGRPCConnection struct {
	Target        string   `yaml:"target"`
	Authority     string   `yaml:"authority"`
	TLS           bool     `yaml:"tls"`
	TLSSkipVerify bool     `yaml:"tls_skip_verify"`
	ProtoFiles    []string `yaml:"proto_files"`
	ProtoImports  []string `yaml:"proto_imports"`
	Reflection    bool     `yaml:"reflection"`
	DialTimeoutMS int      `yaml:"dial_timeout_ms"`
}

type yamlKafkaSASL struct {
	Mechanism string `yaml:"mechanism"`
	Username  string `yaml:"username"`
	Password  string `yaml:"password"`
}

type yamlEndpoint struct {
	Name       string                  `yaml:"name"`
	Group      string                  `yaml:"group"`
	Protocol   string                  `yaml:"protocol"`
	HTTP       *yamlHTTPEndpoint       `yaml:"http"`
	WebSocket  *yamlWebSocketEndpoint  `yaml:"websocket"`
	MySQL      *yamlMySQLEndpoint      `yaml:"mysql"`
	ClickHouse *yamlClickHouseEndpoint `yaml:"clickhouse"`
	Kafka      *yamlKafkaEndpoint      `yaml:"kafka"`
	GRPC       *yamlGRPCEndpoint       `yaml:"grpc"`
	Postgres   *yamlPostgresEndpoint   `yaml:"postgres"`
	Redis      *yamlRedisEndpoint      `yaml:"redis"`
	MQTT       *yamlMQTTEndpoint       `yaml:"mqtt"`
	RocketMQ   *yamlRocketMQEndpoint   `yaml:"rocketmq"`
}

type yamlHTTPEndpoint struct {
	Method          string                  `yaml:"method"`
	Path            string                  `yaml:"path"`
	Headers         map[string]string       `yaml:"headers"`
	Body            string                  `yaml:"body"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlWebSocketEndpoint struct {
	URL             string                  `yaml:"url"`
	Headers         map[string]string       `yaml:"headers"`
	SendType        string                  `yaml:"send_type"`
	Send            string                  `yaml:"send"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	Reuse           bool                    `yaml:"reuse"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlMySQLEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Mode            string                  `yaml:"mode"`
	SQL             string                  `yaml:"sql"`
	Args            []string                `yaml:"args"`
	MaxRows         int                     `yaml:"max_rows"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlClickHouseEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Query           string                  `yaml:"query"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlKafkaEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Action          string                  `yaml:"action"`
	Topic           string                  `yaml:"topic"`
	Key             string                  `yaml:"key"`
	Value           string                  `yaml:"value"`
	Headers         map[string]string       `yaml:"headers"`
	Group           string                  `yaml:"group"`
	Start           string                  `yaml:"start"`
	MaxRecords      int                     `yaml:"max_records"`
	MinRecords      int                     `yaml:"min_records"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlMQTTEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Action          string                  `yaml:"action"`
	Topic           string                  `yaml:"topic"`
	Payload         string                  `yaml:"payload"`
	QoS             int                     `yaml:"qos"`
	Retain          bool                    `yaml:"retain"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlRocketMQEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Action          string                  `yaml:"action"`
	Topic           string                  `yaml:"topic"`
	Tag             string                  `yaml:"tag"`
	Key             string                  `yaml:"key"`
	Body            string                  `yaml:"body"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlPostgresEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Mode            string                  `yaml:"mode"`
	SQL             string                  `yaml:"sql"`
	Args            []string                `yaml:"args"`
	MaxRows         int                     `yaml:"max_rows"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlRedisEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Command         string                  `yaml:"command"`
	Args            []string                `yaml:"args"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlGRPCEndpoint struct {
	Connection      string                  `yaml:"connection"`
	Method          string                  `yaml:"method"`
	Body            string                  `yaml:"body"`
	Metadata        map[string]string       `yaml:"metadata"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlTransactionDef struct {
	Name            string      `yaml:"name"`
	Group           string      `yaml:"group"`
	Weight          int         `yaml:"weight"`
	WaitMS          *yamlWait   `yaml:"wait_ms"`
	ContinueOnError bool        `yaml:"continue_on_error"`
	Steps           []*yamlStep `yaml:"steps"`
}
