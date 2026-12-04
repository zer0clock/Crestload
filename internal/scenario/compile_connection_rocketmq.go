package scenario

import (
	"fmt"
	"strings"
	"time"

	"crestload/internal/exec"
)

// compileRocketMQConnection validates one RocketMQ cluster declaration.
func (b *builder) compileRocketMQConnection(def *yamlRocketMQConnection, name string) *ConnectionDef {
	if len(def.NameServer) == 0 {
		b.errf(0, "connection %q rocketmq requires name_server", name)
		return nil
	}
	if len(def.NameServer) > 20 {
		b.errf(0, "connection %q rocketmq.name_server has too many entries (max 20)", name)
		return nil
	}
	if strings.TrimSpace(def.Group) == "" {
		b.errf(0, "connection %q rocketmq.group is required", name)
		return nil
	}
	sendMS := def.SendTimeoutMS
	if sendMS == 0 {
		sendMS = 3000
	}
	if sendMS < 100 || sendMS > 60000 {
		b.errf(0, "connection %q rocketmq.send_timeout_ms must be between 100 and 60000", name)
		return nil
	}
	where := strings.ToLower(strings.TrimSpace(def.ConsumeWhere))
	if where == "" {
		where = "last"
	}
	if where != "first" && where != "last" {
		b.errf(0, "connection %q rocketmq.consume_where must be first or last", name)
		return nil
	}
	servers := make([]*Template, 0, len(def.NameServer))
	for i, server := range def.NameServer {
		t := b.compileEnvTemplate(server, fmt.Sprintf("connection %s rocketmq.name_server[%d]", name, i))
		if t == nil {
			return nil
		}
		servers = append(servers, t)
	}
	group := b.compileEnvTemplate(def.Group, "connection "+name+" rocketmq.group")
	if group == nil {
		return nil
	}
	accessKey := b.compileEnvTemplate(def.AccessKey, "connection "+name+" rocketmq.access_key")
	secretKey := b.compileEnvTemplate(def.SecretKey, "connection "+name+" rocketmq.secret_key")
	namespace := b.compileEnvTemplate(def.Namespace, "connection "+name+" rocketmq.namespace")
	if (strings.TrimSpace(def.AccessKey) != "" && accessKey == nil) ||
		(strings.TrimSpace(def.SecretKey) != "" && secretKey == nil) ||
		(strings.TrimSpace(def.Namespace) != "" && namespace == nil) {
		return nil
	}
	if strings.TrimSpace(def.SecretKey) != "" {
		b.warnLiteralSecret(name, "secret_key", secretKey)
	}
	return &ConnectionDef{
		Name: name, Kind: exec.ProtocolRocketMQ,
		RocketMQ: &RocketMQConnectionDef{
			NameServer: servers, Group: group, AccessKey: accessKey, SecretKey: secretKey,
			Namespace: namespace, SendTimeout: time.Duration(sendMS) * time.Millisecond,
			ConsumeWhere: where,
		},
	}
}

// resolveRocketMQConnection renders one RocketMQ connection declaration.
func resolveRocketMQConnection(conn exec.Connection, def *ConnectionDef, render func(string, *Template) (string, error)) (exec.Connection, error) {
	rm := def.RocketMQ
	if rm == nil {
		return conn, fmt.Errorf("connection %q is missing rocketmq config", def.Name)
	}
	servers := make([]string, 0, len(rm.NameServer))
	for i, t := range rm.NameServer {
		value, err := render(fmt.Sprintf("rocketmq.name_server[%d]", i), t)
		if err != nil {
			return conn, err
		}
		if strings.TrimSpace(value) == "" {
			return conn, fmt.Errorf("connection %q rocketmq.name_server[%d] is empty after rendering", def.Name, i)
		}
		servers = append(servers, value)
	}
	group, err := render("rocketmq.group", rm.Group)
	if err != nil {
		return conn, err
	}
	if strings.TrimSpace(group) == "" {
		return conn, fmt.Errorf("connection %q rocketmq.group is empty after rendering", def.Name)
	}
	accessKey := ""
	if rm.AccessKey != nil {
		if accessKey, err = render("rocketmq.access_key", rm.AccessKey); err != nil {
			return conn, err
		}
	}
	secretKey := ""
	if rm.SecretKey != nil {
		if secretKey, err = render("rocketmq.secret_key", rm.SecretKey); err != nil {
			return conn, err
		}
	}
	namespace := ""
	if rm.Namespace != nil {
		if namespace, err = render("rocketmq.namespace", rm.Namespace); err != nil {
			return conn, err
		}
	}
	conn.RocketMQ = &exec.RocketMQConfig{
		NameServer: servers, Group: group, AccessKey: accessKey, SecretKey: secretKey,
		Namespace: namespace, SendTimeout: rm.SendTimeout, ConsumeWhere: rm.ConsumeWhere,
	}
	return conn, nil
}
