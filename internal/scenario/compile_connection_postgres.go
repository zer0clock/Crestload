package scenario

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/exec"
)

// compilePostgresConnection validates one PostgreSQL connection declaration.
func (b *builder) compilePostgresConnection(def *yamlPostgresConnection, name string) *ConnectionDef {
	if strings.TrimSpace(def.Host) == "" || strings.TrimSpace(def.User) == "" || strings.TrimSpace(def.Database) == "" {
		b.errf(0, "connection %q postgres requires host, user and database", name)
		return nil
	}
	port := def.Port
	if port == 0 {
		port = 5432
	}
	if port < 1 || port > 65535 {
		b.errf(0, "connection %q postgres.port must be between 1 and 65535", name)
		return nil
	}
	maxOpen := def.MaxOpen
	if maxOpen == 0 {
		maxOpen = 32
	}
	if maxOpen < 1 || maxOpen > 100000 {
		b.errf(0, "connection %q postgres.max_open must be between 1 and 100000", name)
		return nil
	}
	maxIdle := def.MaxIdle
	if maxIdle == 0 {
		maxIdle = 8
	}
	if maxIdle < 0 || maxIdle > maxOpen {
		b.errf(0, "connection %q postgres.max_idle must satisfy 0 <= max_idle <= max_open", name)
		return nil
	}
	lifetimeMS := def.ConnMaxLifetimeMS
	if lifetimeMS == 0 {
		lifetimeMS = 300000
	}
	if lifetimeMS < 0 || lifetimeMS > 86400000 {
		b.errf(0, "connection %q postgres.conn_max_lifetime_ms is out of range", name)
		return nil
	}
	dialMS := def.DialTimeoutMS
	if dialMS == 0 {
		dialMS = 5000
	}
	if dialMS < 100 || dialMS > 300000 {
		b.errf(0, "connection %q postgres.dial_timeout_ms must be between 100 and 300000", name)
		return nil
	}
	sslMode := strings.ToLower(strings.TrimSpace(def.SSLMode))
	if sslMode == "" {
		sslMode = "disable"
	}
	switch sslMode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		b.errf(0, "connection %q postgres.sslmode is invalid", name)
		return nil
	}
	host := b.compileEnvTemplate(def.Host, "connection "+name+" postgres.host")
	user := b.compileEnvTemplate(def.User, "connection "+name+" postgres.user")
	password := b.compileEnvTemplate(def.Password, "connection "+name+" postgres.password")
	database := b.compileEnvTemplate(def.Database, "connection "+name+" postgres.database")
	if host == nil || user == nil || password == nil || database == nil {
		return nil
	}
	b.warnLiteralSecret(name, "password", password)
	params := b.compileEnvMap(def.Params, "connection "+name+" postgres.params")
	if params == nil && len(def.Params) > 0 {
		return nil
	}
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolPostgres,
		Postgres: &PostgresConnectionDef{
			Host: host, Port: port, User: user, Password: password, Database: database,
			SSLMode: sslMode, Params: params, MaxOpen: maxOpen, MaxIdle: maxIdle,
			ConnMaxLifetime: time.Duration(lifetimeMS) * time.Millisecond,
			DialTimeout:     time.Duration(dialMS) * time.Millisecond,
		},
	}
}

// resolvePostgresConnection renders one PostgreSQL connection declaration.
func resolvePostgresConnection(conn exec.Connection, def *ConnectionDef, render func(string, *Template) (string, error)) (exec.Connection, error) {
	p := def.Postgres
	if p == nil {
		return conn, fmt.Errorf("connection %q is missing postgres config", def.Name)
	}
	host, err := render("postgres.host", p.Host)
	if err != nil {
		return conn, err
	}
	user, err := render("postgres.user", p.User)
	if err != nil {
		return conn, err
	}
	password, err := render("postgres.password", p.Password)
	if err != nil {
		return conn, err
	}
	database, err := render("postgres.database", p.Database)
	if err != nil {
		return conn, err
	}
	params := make(map[string]string, len(p.Params))
	for k, t := range p.Params {
		value, err := render("postgres.params."+k, t)
		if err != nil {
			return conn, err
		}
		params[k] = value
	}
	conn.Postgres = &exec.PostgresConfig{
		Host: host, Port: p.Port, User: user, Password: password, Database: database,
		SSLMode: p.SSLMode, Params: params, MaxOpen: p.MaxOpen, MaxIdle: p.MaxIdle,
		ConnMaxLifetime: p.ConnMaxLifetime, DialTimeout: p.DialTimeout,
	}
	return conn, nil
}
