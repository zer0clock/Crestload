package scenario

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/exec"
)

// compileRedisConnection validates one Redis connection declaration.
func (b *builder) compileRedisConnection(def *yamlRedisConnection, name string) *ConnectionDef {
	if strings.TrimSpace(def.Addr) == "" {
		b.errf(0, "connection %q redis requires addr (host:port)", name)
		return nil
	}
	if def.DB < 0 || def.DB > 1000 {
		b.errf(0, "connection %q redis.db must be between 0 and 1000", name)
		return nil
	}
	dialMS := def.DialTimeoutMS
	if dialMS == 0 {
		dialMS = 5000
	}
	if dialMS < 100 || dialMS > 300000 {
		b.errf(0, "connection %q redis.dial_timeout_ms must be between 100 and 300000", name)
		return nil
	}
	addr := b.compileEnvTemplate(def.Addr, "connection "+name+" redis.addr")
	username := b.compileEnvTemplate(def.Username, "connection "+name+" redis.username")
	password := b.compileEnvTemplate(def.Password, "connection "+name+" redis.password")
	if addr == nil || (strings.TrimSpace(def.Username) != "" && username == nil) || (strings.TrimSpace(def.Password) != "" && password == nil) {
		return nil
	}
	if strings.TrimSpace(def.Password) != "" {
		b.warnLiteralSecret(name, "password", password)
	}
	tlsEnabled := def.TLS || def.TLSSkipVerify
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolRedis,
		Redis: &RedisConnectionDef{
			Addr: addr, Username: username, Password: password, DB: def.DB,
			TLS: tlsEnabled, TLSSkipVerify: def.TLSSkipVerify,
			DialTimeout: time.Duration(dialMS) * time.Millisecond,
		},
	}
}

// resolveRedisConnection renders one Redis connection declaration.
func resolveRedisConnection(conn exec.Connection, def *ConnectionDef, render func(string, *Template) (string, error)) (exec.Connection, error) {
	r := def.Redis
	if r == nil {
		return conn, fmt.Errorf("connection %q is missing redis config", def.Name)
	}
	addr, err := render("redis.addr", r.Addr)
	if err != nil {
		return conn, err
	}
	username := ""
	if r.Username != nil {
		if username, err = render("redis.username", r.Username); err != nil {
			return conn, err
		}
	}
	password := ""
	if r.Password != nil {
		if password, err = render("redis.password", r.Password); err != nil {
			return conn, err
		}
	}
	conn.Redis = &exec.RedisConfig{
		Addr: addr, Username: username, Password: password, DB: r.DB,
		TLS: r.TLS, TLSSkipVerify: r.TLSSkipVerify, DialTimeout: r.DialTimeout,
	}
	return conn, nil
}
