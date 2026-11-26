package scenario

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"gostress/internal/exec"
)

type connectionSet struct {
	defs   []*ConnectionDef
	byName map[string]*ConnectionDef
	used   map[string]bool
}

func (b *builder) compileConnections(defs []*yamlConnection) *connectionSet {
	set := &connectionSet{
		defs:   make([]*ConnectionDef, 0, len(defs)),
		byName: make(map[string]*ConnectionDef, len(defs)),
		used:   make(map[string]bool, len(defs)),
	}
	for i, yc := range defs {
		if yc == nil {
			b.errf(0, "connections[%d] is empty", i)
			continue
		}
		name := strings.TrimSpace(yc.Name)
		if name == "" {
			b.errf(0, "connections[%d].name is required", i)
			continue
		}
		if len(name) > 120 {
			b.errf(0, "connection %q name is too long (max 120)", name)
		}
		if _, exists := set.byName[name]; exists {
			b.errf(0, "duplicate connection %q", name)
			continue
		}
		def := b.compileConnection(yc, i, name)
		if def == nil {
			continue
		}
		set.defs = append(set.defs, def)
		set.byName[name] = def
		b.connections++
	}
	return set
}

func (b *builder) compileConnection(yc *yamlConnection, index int, name string) *ConnectionDef {
	blocks := 0
	if yc.MySQL != nil {
		blocks++
	}
	if yc.ClickHouse != nil {
		blocks++
	}
	if yc.Kafka != nil {
		blocks++
	}
	if blocks != 1 {
		b.errf(0, "connections[%d] must contain exactly one connection block", index)
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(yc.Kind)) {
	case "mysql":
		if yc.MySQL == nil {
			b.errf(0, "connection %q kind is mysql but mysql block is missing", name)
			return nil
		}
		return b.compileMySQLConnection(yc.MySQL, name)
	case "clickhouse":
		if yc.ClickHouse == nil {
			b.errf(0, "connection %q kind is clickhouse but clickhouse block is missing", name)
			return nil
		}
		return b.compileClickHouseConnection(yc.ClickHouse, name)
	case "kafka":
		if yc.Kafka == nil {
			b.errf(0, "connection %q kind is kafka but kafka block is missing", name)
			return nil
		}
		return b.compileKafkaConnection(yc.Kafka, name)
	default:
		b.errf(0, "connection %q has unsupported kind %q", name, yc.Kind)
		return nil
	}
}

func (b *builder) compileMySQLConnection(def *yamlMySQLConnection, name string) *ConnectionDef {
	if strings.TrimSpace(def.Host) == "" || strings.TrimSpace(def.User) == "" || strings.TrimSpace(def.Database) == "" {
		b.errf(0, "connection %q mysql requires host, user and database", name)
		return nil
	}
	port := def.Port
	if port == 0 {
		port = 3306
	}
	if port < 1 || port > 65535 {
		b.errf(0, "connection %q mysql.port must be between 1 and 65535", name)
		return nil
	}
	maxOpen := def.MaxOpen
	if maxOpen == 0 {
		maxOpen = 32
	}
	if maxOpen < 1 || maxOpen > 100000 {
		b.errf(0, "connection %q mysql.max_open must be between 1 and 100000", name)
		return nil
	}
	maxIdle := def.MaxIdle
	if maxIdle == 0 {
		maxIdle = 8
	}
	if maxIdle < 0 || maxIdle > maxOpen {
		b.errf(0, "connection %q mysql.max_idle must satisfy 0 <= max_idle <= max_open", name)
		return nil
	}
	lifetimeMS := def.ConnMaxLifetimeMS
	if lifetimeMS == 0 {
		lifetimeMS = 300000
	}
	if lifetimeMS < 0 || lifetimeMS > 86400000 {
		b.errf(0, "connection %q mysql.conn_max_lifetime_ms is out of range", name)
		return nil
	}
	dialMS := def.DialTimeoutMS
	if dialMS == 0 {
		dialMS = 5000
	}
	if dialMS < 100 || dialMS > 300000 {
		b.errf(0, "connection %q mysql.dial_timeout_ms must be between 100 and 300000", name)
		return nil
	}
	tls := strings.ToLower(strings.TrimSpace(def.TLS))
	if tls == "" {
		tls = "disabled"
	}
	switch tls {
	case "disabled", "true", "skip-verify":
	default:
		b.errf(0, "connection %q mysql.tls must be disabled, true or skip-verify", name)
		return nil
	}
	host := b.compileEnvTemplate(def.Host, "connection "+name+" mysql.host")
	user := b.compileEnvTemplate(def.User, "connection "+name+" mysql.user")
	password := b.compileEnvTemplate(def.Password, "connection "+name+" mysql.password")
	database := b.compileEnvTemplate(def.Database, "connection "+name+" mysql.database")
	if host == nil || user == nil || password == nil || database == nil {
		return nil
	}
	b.warnLiteralSecret(name, "password", password)
	params := b.compileEnvMap(def.Params, "connection "+name+" mysql.params")
	if params == nil && len(def.Params) > 0 {
		return nil
	}
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolMySQL,
		MySQL: &MySQLConnectionDef{
			Host: host, Port: port, User: user, Password: password, Database: database,
			Params: params, TLS: tls, MaxOpen: maxOpen, MaxIdle: maxIdle,
			ConnMaxLifetime: time.Duration(lifetimeMS) * time.Millisecond,
			DialTimeout:     time.Duration(dialMS) * time.Millisecond,
		},
	}
}

func (b *builder) compileClickHouseConnection(def *yamlClickHouseConnection, name string) *ConnectionDef {
	base := b.compileEnvTemplate(def.BaseURL, "connection "+name+" clickhouse.base_url")
	if base == nil {
		return nil
	}
	if raw, ok := base.Static(); ok {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			b.errf(0, "connection %q clickhouse.base_url must be a valid http(s) URL", name)
			return nil
		}
	}
	database := b.compileEnvTemplate(def.Database, "connection "+name+" clickhouse.database")
	username := b.compileEnvTemplate(def.Username, "connection "+name+" clickhouse.username")
	password := b.compileEnvTemplate(def.Password, "connection "+name+" clickhouse.password")
	if database == nil || username == nil || password == nil {
		return nil
	}
	b.warnLiteralSecret(name, "password", password)
	headers := b.compileEnvMap(def.Headers, "connection "+name+" clickhouse.headers")
	if headers == nil && len(def.Headers) > 0 {
		return nil
	}
	params := b.compileEnvMap(def.Params, "connection "+name+" clickhouse.params")
	if params == nil && len(def.Params) > 0 {
		return nil
	}
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolClickHouse,
		ClickHouse: &ClickHouseConnectionDef{
			BaseURL: base, Database: database, Username: username, Password: password,
			Headers: headers, Params: params, TLSSkipVerify: def.TLSSkipVerify,
		},
	}
}

func (b *builder) compileKafkaConnection(def *yamlKafkaConnection, name string) *ConnectionDef {
	if len(def.Brokers) == 0 || len(def.Brokers) > maxBrokers {
		b.errf(0, "connection %q kafka.brokers must have between 1 and %d entries", name, maxBrokers)
		return nil
	}
	brokers := make([]*Template, 0, len(def.Brokers))
	for i, raw := range def.Brokers {
		if strings.TrimSpace(raw) == "" {
			b.errf(0, "connection %q kafka.brokers[%d] is empty", name, i)
			return nil
		}
		t := b.compileEnvTemplate(raw, fmt.Sprintf("connection %s kafka.brokers[%d]", name, i))
		if t == nil {
			return nil
		}
		brokers = append(brokers, t)
	}
	clientIDRaw := strings.TrimSpace(def.ClientID)
	if clientIDRaw == "" {
		clientIDRaw = "gostress"
	}
	clientID := b.compileEnvTemplate(clientIDRaw, "connection "+name+" kafka.client_id")
	if clientID == nil {
		return nil
	}
	acks := strings.ToLower(strings.TrimSpace(def.Acks))
	if acks == "" {
		acks = "all"
	}
	switch acks {
	case "all", "1", "0":
	default:
		b.errf(0, "connection %q kafka.acks must be all, 1 or 0", name)
		return nil
	}
	dialMS := def.DialTimeoutMS
	if dialMS == 0 {
		dialMS = 5000
	}
	if dialMS < 100 || dialMS > 300000 {
		b.errf(0, "connection %q kafka.dial_timeout_ms must be between 100 and 300000", name)
		return nil
	}
	var sasl *KafkaSASLDef
	if def.SASL != nil {
		mechanism := strings.ToLower(strings.TrimSpace(def.SASL.Mechanism))
		if mechanism == "" {
			mechanism = "plain"
		}
		switch mechanism {
		case "plain", "scram-sha-256", "scram-sha-512":
		default:
			b.errf(0, "connection %q kafka.sasl.mechanism must be plain, scram-sha-256 or scram-sha-512", name)
			return nil
		}
		username := b.compileEnvTemplate(def.SASL.Username, "connection "+name+" kafka.sasl.username")
		password := b.compileEnvTemplate(def.SASL.Password, "connection "+name+" kafka.sasl.password")
		if username == nil || password == nil {
			return nil
		}
		b.warnLiteralSecret(name, "sasl.password", password)
		sasl = &KafkaSASLDef{Mechanism: mechanism, Username: username, Password: password}
	}
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolKafka,
		Kafka: &KafkaConnectionDef{
			Brokers: brokers, ClientID: clientID, TLSSkipVerify: def.TLSSkipVerify,
			SASL: sasl, Acks: acks, DialTimeout: time.Duration(dialMS) * time.Millisecond,
		},
	}
}

// compileEnvTemplate compiles a connection field and rejects placeholders other
// than env.* because connections are resolved once per run, before any VU.
func (b *builder) compileEnvTemplate(raw, field string) *Template {
	if len(raw) > 8192 {
		b.errf(0, "%s is too long", field)
		return nil
	}
	t, err := CompileTemplate(raw)
	if err != nil {
		b.errf(0, "%s: %v", field, err)
		return nil
	}
	for _, p := range t.Placeholders() {
		if !strings.HasPrefix(p, "env.") {
			b.errf(0, "%s: only {{env.X}} placeholders are allowed in connection fields", field)
			return nil
		}
	}
	return t
}

func (b *builder) compileEnvMap(raw map[string]string, field string) map[string]*Template {
	if len(raw) == 0 {
		return map[string]*Template{}
	}
	if len(raw) > maxHeaderCount {
		b.errf(0, "%s has too many entries (max %d)", field, maxHeaderCount)
		return nil
	}
	out := make(map[string]*Template, len(raw))
	for k, v := range raw {
		if strings.TrimSpace(k) == "" || len(k) > 256 {
			b.errf(0, "%s has an invalid key %q", field, k)
			return nil
		}
		t := b.compileEnvTemplate(v, field+"."+k)
		if t == nil {
			return nil
		}
		out[k] = t
	}
	return out
}

func (b *builder) warnLiteralSecret(connection, field string, t *Template) {
	if t == nil {
		return
	}
	if raw, ok := t.Static(); ok && raw != "" {
		b.warnf("connection %q %s is a literal value; prefer {{env.NAME}} because script content is saved with reports", connection, field)
	}
}

// ResolveConnections renders env-only connection templates into concrete
// driver configurations. It is called before a run starts.
func (s *Scenario) ResolveConnections(env func(string) string) (map[string]exec.Connection, error) {
	if env == nil {
		env = func(string) string { return "" }
	}
	out := make(map[string]exec.Connection, len(s.Connections))
	for _, def := range s.Connections {
		conn, err := resolveConnection(def, env)
		if err != nil {
			return nil, err
		}
		out[def.Name] = conn
	}
	return out, nil
}

func resolveConnection(def *ConnectionDef, env func(string) string) (exec.Connection, error) {
	render := func(field string, t *Template) (string, error) {
		if t == nil {
			return "", nil
		}
		v, err := t.Render(&RenderContext{Env: env})
		if err != nil {
			return "", fmt.Errorf("connection %q %s: %w", def.Name, field, err)
		}
		return v, nil
	}
	conn := exec.Connection{Name: def.Name, Kind: def.Kind}
	switch def.Kind {
	case exec.ProtocolMySQL:
		m := def.MySQL
		if m == nil {
			return conn, fmt.Errorf("connection %q is missing mysql config", def.Name)
		}
		host, err := render("mysql.host", m.Host)
		if err != nil {
			return conn, err
		}
		user, err := render("mysql.user", m.User)
		if err != nil {
			return conn, err
		}
		password, err := render("mysql.password", m.Password)
		if err != nil {
			return conn, err
		}
		database, err := render("mysql.database", m.Database)
		if err != nil {
			return conn, err
		}
		params := make(map[string]string, len(m.Params))
		for k, t := range m.Params {
			v, err := render("mysql.params."+k, t)
			if err != nil {
				return conn, err
			}
			params[k] = v
		}
		conn.MySQL = &exec.MySQLConfig{
			Host: host, Port: m.Port, User: user, Password: password, Database: database,
			Params: params, TLS: m.TLS, MaxOpen: m.MaxOpen, MaxIdle: m.MaxIdle,
			ConnMaxLifetime: m.ConnMaxLifetime, DialTimeout: m.DialTimeout,
		}
	case exec.ProtocolClickHouse:
		c := def.ClickHouse
		if c == nil {
			return conn, fmt.Errorf("connection %q is missing clickhouse config", def.Name)
		}
		base, err := render("clickhouse.base_url", c.BaseURL)
		if err != nil {
			return conn, err
		}
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return conn, fmt.Errorf("connection %q clickhouse.base_url must be a valid http(s) URL", def.Name)
		}
		database, err := render("clickhouse.database", c.Database)
		if err != nil {
			return conn, err
		}
		username, err := render("clickhouse.username", c.Username)
		if err != nil {
			return conn, err
		}
		password, err := render("clickhouse.password", c.Password)
		if err != nil {
			return conn, err
		}
		headers := make(map[string]string, len(c.Headers))
		for k, t := range c.Headers {
			v, err := render("clickhouse.headers."+k, t)
			if err != nil {
				return conn, err
			}
			headers[k] = v
		}
		params := make(map[string]string, len(c.Params))
		for k, t := range c.Params {
			v, err := render("clickhouse.params."+k, t)
			if err != nil {
				return conn, err
			}
			params[k] = v
		}
		conn.ClickHouse = &exec.ClickHouseConfig{
			BaseURL: base, Database: database, Username: username, Password: password,
			Headers: headers, Params: params, TLSSkipVerify: c.TLSSkipVerify,
		}
	case exec.ProtocolKafka:
		k := def.Kafka
		if k == nil {
			return conn, fmt.Errorf("connection %q is missing kafka config", def.Name)
		}
		brokers := make([]string, 0, len(k.Brokers))
		for i, t := range k.Brokers {
			v, err := render(fmt.Sprintf("kafka.brokers[%d]", i), t)
			if err != nil {
				return conn, err
			}
			if strings.TrimSpace(v) == "" {
				return conn, fmt.Errorf("connection %q kafka.brokers[%d] is empty after rendering", def.Name, i)
			}
			brokers = append(brokers, v)
		}
		clientID, err := render("kafka.client_id", k.ClientID)
		if err != nil {
			return conn, err
		}
		var sasl *exec.KafkaSASL
		if k.SASL != nil {
			username, err := render("kafka.sasl.username", k.SASL.Username)
			if err != nil {
				return conn, err
			}
			password, err := render("kafka.sasl.password", k.SASL.Password)
			if err != nil {
				return conn, err
			}
			sasl = &exec.KafkaSASL{Mechanism: k.SASL.Mechanism, Username: username, Password: password}
		}
		conn.Kafka = &exec.KafkaConfig{
			Brokers: brokers, ClientID: clientID, TLSSkipVerify: k.TLSSkipVerify,
			SASL: sasl, Acks: k.Acks, DialTimeout: k.DialTimeout,
		}
	default:
		return conn, fmt.Errorf("connection %q has unsupported kind %q", def.Name, def.Kind)
	}
	return conn, nil
}
