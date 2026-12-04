package proto

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// Runtime owns run-scoped protocol resources: MySQL pools, ClickHouse clients
// and Kafka producers. It is shared by all VUs of one run.
type Runtime struct {
	runID string
	conns map[string]exec.Connection
	deps  deps

	mu           sync.Mutex
	mysql        map[string]sqlPool
	ck           map[string]*clickHouseClient
	producers    map[string]kafkaProducer
	grpc         map[string]*grpcClient
	pg           map[string]sqlPool
	rmqProducers map[string]rocketMQProducer
	closed       bool
}

// NewRuntime validates connection declarations and creates the run-scoped
// protocol runtime. Connections are opened lazily on first use.
func NewRuntime(runID string, conns map[string]exec.Connection) (*Runtime, error) {
	return newRuntime(runID, conns, defaultDeps)
}

func newRuntime(runID string, conns map[string]exec.Connection, d deps) (*Runtime, error) {
	if conns == nil {
		conns = map[string]exec.Connection{}
	}
	if d.openDB == nil {
		d.openDB = defaultDeps.openDB
	}
	if d.newProducer == nil {
		d.newProducer = defaultDeps.newProducer
	}
	if d.newConsumer == nil {
		d.newConsumer = defaultDeps.newConsumer
	}
	if d.scan == nil {
		d.scan = defaultDeps.scan
	}
	if d.columns == nil {
		d.columns = defaultDeps.columns
	}
	for name, conn := range conns {
		if err := validateConnection(conn); err != nil {
			return nil, fmt.Errorf("connection %q: %w", name, err)
		}
	}
	return &Runtime{
		runID: runID, conns: conns, deps: d,
		mysql: map[string]sqlPool{}, ck: map[string]*clickHouseClient{},
		producers:    map[string]kafkaProducer{},
		grpc:         map[string]*grpcClient{},
		pg:           map[string]sqlPool{},
		rmqProducers: map[string]rocketMQProducer{},
	}, nil
}

func validateConnection(conn exec.Connection) error {
	switch conn.Kind {
	case exec.ProtocolMySQL:
		if conn.MySQL == nil {
			return errors.New("missing mysql config")
		}
	case exec.ProtocolClickHouse:
		if conn.ClickHouse == nil {
			return errors.New("missing clickhouse config")
		}
	case exec.ProtocolKafka:
		if conn.Kafka == nil {
			return errors.New("missing kafka config")
		}
	case exec.ProtocolGRPC:
		if conn.GRPC == nil {
			return errors.New("missing grpc config")
		}
	case exec.ProtocolPostgres:
		if conn.Postgres == nil {
			return errors.New("missing postgres config")
		}
	case exec.ProtocolRedis:
		if conn.Redis == nil {
			return errors.New("missing redis config")
		}
	case exec.ProtocolMQTT:
		if conn.MQTT == nil {
			return errors.New("missing mqtt config")
		}
	case exec.ProtocolRocketMQ:
		if conn.RocketMQ == nil {
			return errors.New("missing rocketmq config")
		}
	default:
		return fmt.Errorf("unsupported connection kind %q", conn.Kind)
	}
	return nil
}

func (r *Runtime) connection(name string) (exec.Connection, error) {
	conn, ok := r.conns[name]
	if !ok {
		return exec.Connection{}, fmt.Errorf("unknown connection %q", name)
	}
	return conn, nil
}

func (r *Runtime) mysqlPool(conn exec.Connection) (sqlPool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("protocol runtime closed")
	}
	if pool := r.mysql[conn.Name]; pool != nil {
		return pool, nil
	}
	if conn.MySQL == nil {
		return nil, fmt.Errorf("connection %q is not mysql", conn.Name)
	}
	dsn := buildMySQLDSN(*conn.MySQL)
	pool, err := r.deps.openDB(*conn.MySQL, dsn)
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(conn.MySQL.MaxOpen)
	pool.SetMaxIdleConns(conn.MySQL.MaxIdle)
	pool.SetConnMaxLifetime(conn.MySQL.ConnMaxLifetime)
	r.mysql[conn.Name] = pool
	return pool, nil
}

func (r *Runtime) postgresPool(conn exec.Connection) (sqlPool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("protocol runtime closed")
	}
	if pool := r.pg[conn.Name]; pool != nil {
		return pool, nil
	}
	if conn.Postgres == nil {
		return nil, fmt.Errorf("connection %q is not postgres", conn.Name)
	}
	dsn := buildPostgresDSN(*conn.Postgres)
	pool, err := r.deps.openPostgres(*conn.Postgres, dsn)
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(conn.Postgres.MaxOpen)
	pool.SetMaxIdleConns(conn.Postgres.MaxIdle)
	pool.SetConnMaxLifetime(conn.Postgres.ConnMaxLifetime)
	r.pg[conn.Name] = pool
	return pool, nil
}

func (r *Runtime) clickHouseClient(conn exec.Connection) (*clickHouseClient, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("protocol runtime closed")
	}
	if c := r.ck[conn.Name]; c != nil {
		return c, nil
	}
	if conn.ClickHouse == nil {
		return nil, fmt.Errorf("connection %q is not clickhouse", conn.Name)
	}
	c, err := newClickHouseClient(*conn.ClickHouse)
	if err != nil {
		return nil, err
	}
	r.ck[conn.Name] = c
	return c, nil
}

func (r *Runtime) producer(conn exec.Connection) (kafkaProducer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("protocol runtime closed")
	}
	if p := r.producers[conn.Name]; p != nil {
		return p, nil
	}
	if conn.Kafka == nil {
		return nil, fmt.Errorf("connection %q is not kafka", conn.Name)
	}
	p, err := r.deps.newProducer(*conn.Kafka)
	if err != nil {
		return nil, err
	}
	r.producers[conn.Name] = p
	return p, nil
}

func (r *Runtime) newConsumer(conn exec.Connection, group, topic, start string) (kafkaConsumer, error) {
	if r.closed {
		return nil, errors.New("protocol runtime closed")
	}
	if conn.Kafka == nil {
		return nil, fmt.Errorf("connection %q is not kafka", conn.Name)
	}
	return r.deps.newConsumer(*conn.Kafka, group, topic, start)
}

// Close releases run-scoped resources. It is idempotent.
func (r *Runtime) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	mysql := r.mysql
	producers := r.producers
	ck := r.ck
	grpcClients := r.grpc
	pgPools := r.pg
	rmqProducers := r.rmqProducers
	r.mysql = map[string]sqlPool{}
	r.producers = map[string]kafkaProducer{}
	r.ck = map[string]*clickHouseClient{}
	r.grpc = map[string]*grpcClient{}
	r.pg = map[string]sqlPool{}
	r.rmqProducers = map[string]rocketMQProducer{}
	r.mu.Unlock()
	for _, pool := range mysql {
		_ = pool.Close()
	}
	for _, p := range producers {
		p.Close()
	}
	for _, c := range ck {
		c.closeIdle()
	}
	for _, client := range grpcClients {
		client.close()
	}
	for _, pool := range pgPools {
		_ = pool.Close()
	}
	for _, producer := range rmqProducers {
		_ = producer.Shutdown()
	}
}

// NewVU creates the per-VU protocol state.
func (r *Runtime) NewVU(id int) *VU {
	return &VU{rt: r, id: id, ws: map[string]*webSocketConn{}, kc: map[string]kafkaConsumer{}, redis: map[string]*redisConn{}, mqtt: map[string]*mqttConn{}, rmqConsumers: map[string]rocketMQConsumer{}}
}

// VU owns per-VU protocol resources: WebSocket connections and Kafka
// consumers. The engine calls Close when the VU stops.
type VU struct {
	rt           *Runtime
	id           int
	mu           sync.Mutex
	ws           map[string]*webSocketConn
	kc           map[string]kafkaConsumer
	redis        map[string]*redisConn
	mqtt         map[string]*mqttConn
	rmqConsumers map[string]rocketMQConsumer
	closed       bool
}

// Do executes one rendered protocol operation.
func (v *VU) Do(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	if req == nil {
		return generatorFailed("protocol_request", errors.New("nil protocol request"))
	}
	v.mu.Lock()
	closed := v.closed
	v.mu.Unlock()
	if closed {
		return generatorFailed("protocol_closed", errors.New("VU is closed"))
	}
	if canceled(ctx) {
		return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
	}
	switch req.Kind {
	case exec.ProtocolWebSocket:
		return v.doWebSocket(ctx, req)
	case exec.ProtocolMySQL, exec.ProtocolClickHouse, exec.ProtocolPostgres:
		return v.doSql(ctx, req)
	case exec.ProtocolRedis:
		return v.doRedis(ctx, req)
	case exec.ProtocolMQTT:
		return v.doMQTT(ctx, req)
	case exec.ProtocolRocketMQ:
		return v.doRocketMQ(ctx, req)
	case exec.ProtocolKafka:
		return v.doKafka(ctx, req)
	case exec.ProtocolGRPC:
		return v.doGRPC(ctx, req)
	default:
		return generatorFailed("protocol_kind", fmt.Errorf("unsupported protocol %q", req.Kind))
	}
}

// Close releases per-VU protocol resources. It is idempotent.
func (v *VU) Close() {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.closed = true
	ws := v.ws
	kc := v.kc
	redisConns := v.redis
	mqttConns := v.mqtt
	rmqConsumers := v.rmqConsumers
	v.ws = map[string]*webSocketConn{}
	v.kc = map[string]kafkaConsumer{}
	v.redis = map[string]*redisConn{}
	v.mqtt = map[string]*mqttConn{}
	v.rmqConsumers = map[string]rocketMQConsumer{}
	v.mu.Unlock()
	for _, c := range ws {
		c.close()
	}
	for _, c := range kc {
		c.Close()
	}
	for _, c := range redisConns {
		c.close()
	}
	for _, c := range mqttConns {
		c.close()
	}
	for _, consumer := range rmqConsumers {
		_ = consumer.Shutdown()
	}
}
