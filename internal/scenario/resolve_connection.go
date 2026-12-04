package scenario

import (
	"fmt"
	"net/url"
	"strings"

	"crestload/internal/exec"
)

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
	case exec.ProtocolGRPC:
		return resolveGRPCConnection(conn, def, render)
	case exec.ProtocolPostgres:
		return resolvePostgresConnection(conn, def, render)
	case exec.ProtocolRedis:
		return resolveRedisConnection(conn, def, render)
	case exec.ProtocolMQTT:
		return resolveMQTTConnection(conn, def, render)
	case exec.ProtocolRocketMQ:
		return resolveRocketMQConnection(conn, def, render)
	default:
		return conn, fmt.Errorf("connection %q has unsupported kind %q", def.Name, def.Kind)
	}
	return conn, nil
}
