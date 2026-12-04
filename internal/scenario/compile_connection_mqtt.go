package scenario

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/exec"
)

// compileMQTTConnection validates one MQTT broker declaration.
func (b *builder) compileMQTTConnection(def *yamlMQTTConnection, name string) *ConnectionDef {
	if strings.TrimSpace(def.Addr) == "" {
		b.errf(0, "connection %q mqtt requires addr (host:port)", name)
		return nil
	}
	dialMS := def.DialTimeoutMS
	if dialMS == 0 {
		dialMS = 5000
	}
	if dialMS < 100 || dialMS > 300000 {
		b.errf(0, "connection %q mqtt.dial_timeout_ms must be between 100 and 300000", name)
		return nil
	}
	keepAliveMS := def.KeepAliveMS
	if keepAliveMS == 0 {
		keepAliveMS = 30000
	}
	if keepAliveMS < 5000 || keepAliveMS > 3600000 {
		b.errf(0, "connection %q mqtt.keepalive_ms must be between 5000 and 3600000", name)
		return nil
	}
	addr := b.compileEnvTemplate(def.Addr, "connection "+name+" mqtt.addr")
	username := b.compileEnvTemplate(def.Username, "connection "+name+" mqtt.username")
	password := b.compileEnvTemplate(def.Password, "connection "+name+" mqtt.password")
	if addr == nil ||
		(strings.TrimSpace(def.Username) != "" && username == nil) ||
		(strings.TrimSpace(def.Password) != "" && password == nil) {
		return nil
	}
	if strings.TrimSpace(def.Password) != "" {
		b.warnLiteralSecret(name, "password", password)
	}
	tlsEnabled := def.TLS || def.TLSSkipVerify
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolMQTT,
		MQTT: &MQTTConnectionDef{
			Addr: addr, Username: username, Password: password,
			TLS: tlsEnabled, TLSSkipVerify: def.TLSSkipVerify,
			KeepAlive:   time.Duration(keepAliveMS) * time.Millisecond,
			DialTimeout: time.Duration(dialMS) * time.Millisecond,
		},
	}
}

// resolveMQTTConnection renders one MQTT connection declaration.
func resolveMQTTConnection(conn exec.Connection, def *ConnectionDef, render func(string, *Template) (string, error)) (exec.Connection, error) {
	m := def.MQTT
	if m == nil {
		return conn, fmt.Errorf("connection %q is missing mqtt config", def.Name)
	}
	addr, err := render("mqtt.addr", m.Addr)
	if err != nil {
		return conn, err
	}
	username := ""
	if m.Username != nil {
		if username, err = render("mqtt.username", m.Username); err != nil {
			return conn, err
		}
	}
	password := ""
	if m.Password != nil {
		if password, err = render("mqtt.password", m.Password); err != nil {
			return conn, err
		}
	}
	conn.MQTT = &exec.MQTTConfig{
		Addr: addr, Username: username, Password: password,
		TLS: m.TLS, TLSSkipVerify: m.TLSSkipVerify,
		KeepAlive: m.KeepAlive, DialTimeout: m.DialTimeout,
	}
	return conn, nil
}
