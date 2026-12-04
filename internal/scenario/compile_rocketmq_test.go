package scenario

import (
	"errors"
	"strings"
	"testing"

	"crestload/internal/exec"
)

func TestCompileRocketMQScenario(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: rmq
    kind: rocketmq
    rocketmq:
      name_server: ["{{env.RMQ_NS}}", "127.0.0.1:9876"]
      group: load-group
      access_key: ak
      secret_key: "{{env.RMQ_SECRET}}"
      namespace: ns
      send_timeout_ms: 2000
      consume_where: first
endpoints:
  - name: produce
    protocol: rocketmq
    rocketmq:
      connection: rmq
      action: produce
      topic: "load/{{vu.id}}"
      tag: tag-a
      key: "key-{{vu.id}}"
      body: '{"id": {{vu.id}}}'
      expect: {body_contains: message_id}
  - name: consume
    protocol: rocketmq
    rocketmq: {connection: rmq, action: consume, topic: load/topic, tag: tag-a}
transactions:
  - name: t
    steps: [{endpoint: produce}, {endpoint: consume}]
`)
	conn := scn.Connections[0]
	if conn.Kind != exec.ProtocolRocketMQ || conn.RocketMQ == nil || conn.RocketMQ.ConsumeWhere != "first" {
		t.Fatalf("connection = %+v", conn)
	}
	steps := scn.Flows[0].Steps[0].(*TransactionStep).Steps
	produce := steps[0].(*ProtocolStep)
	if produce.Kind != exec.ProtocolRocketMQ || produce.RocketMQ == nil || produce.RocketMQ.Action != "produce" || produce.RocketMQ.Body == nil || produce.RocketMQ.Tag == nil {
		t.Fatalf("produce step = %+v", produce)
	}
	consume := steps[1].(*ProtocolStep)
	if consume.RocketMQ.Action != "consume" || consume.RocketMQ.Body != nil {
		t.Fatalf("consume step = %+v", consume.RocketMQ)
	}
}

func TestCompileRocketMQDefaultAction(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: rmq
    kind: rocketmq
    rocketmq: {name_server: ["h:9876"], group: g}
endpoints:
  - name: e
    protocol: rocketmq
    rocketmq: {connection: rmq, topic: t}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	step := scn.Flows[0].Steps[0].(*TransactionStep).Steps[0].(*ProtocolStep)
	if step.RocketMQ == nil || step.RocketMQ.Action != "produce" {
		t.Fatalf("default action = %+v", step.RocketMQ)
	}
}

func TestCompileRocketMQConnectionErrors(t *testing.T) {
	cases := []struct{ conn, want string }{
		{"rocketmq: {group: g}", "requires name_server"},
		{"rocketmq: {name_server: [h], group: g, send_timeout_ms: 5}", "send_timeout_ms"},
		{"rocketmq: {name_server: [h], group: g, consume_where: middle}", "consume_where"},
		{"rocketmq: {name_server: [h]}", "group is required"},
		{"rocketmq: {name_server: [\"{{vu.id}}\"], group: g}", "only {{env.X}}"},
		{"rocketmq: {name_server: [h], group: \"{{vu.id}}\"}", "only {{env.X}}"},
		{"rocketmq: {name_server: [h], group: g, access_key: \"{{vu.id}}\"}", "only {{env.X}}"},
		{"rocketmq: {name_server: [h], group: g, secret_key: \"{{vu.id}}\"}", "only {{env.X}}"},
		{"rocketmq: {name_server: [h], group: g, namespace: \"{{vu.id}}\"}", "only {{env.X}}"},
	}
	for i, tc := range cases {
		src := "version: 2\nconnections: [{name: c, kind: rocketmq, " + tc.conn + "}]\n"
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "h"
	}
	src := "version: 2\nconnections: [{name: c, kind: rocketmq, rocketmq: {name_server: [" + strings.Join(many, ",") + "], group: g}}]\n"
	if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("too many servers err = %v", err)
	}
	missingBlock := "version: 2\nconnections: [{name: c, kind: rocketmq, mysql: {host: h, user: u, database: d}}]\n"
	if _, err := Parse([]byte(missingBlock)); err == nil || !strings.Contains(err.Error(), "rocketmq block is missing") {
		t.Fatalf("missing block err = %v", err)
	}
}

func TestCompileRocketMQEndpointErrors(t *testing.T) {
	base := `version: 2
connections:
  - name: rmq
    kind: rocketmq
    rocketmq: {name_server: ["h"], group: g}
  - name: db
    kind: mysql
    mysql: {host: h, user: u, database: d}
endpoints:
  - name: e
    protocol: rocketmq
    rocketmq: {connection: rmq, %s}
transactions:
  - name: t
    steps: [{endpoint: e}]
`
	cases := []struct{ field, want string }{
		{"action: wat, topic: t", "action must be produce or consume"},
		{"action: produce", "topic is required"},
		{"action: produce, topic: \"{{bad\"", "rocketmq.topic"},
		{"action: produce, topic: t, tag: \"{{bad\"", "rocketmq.tag"},
		{"action: produce, topic: t, key: \"{{bad\"", "rocketmq.key"},
		{"action: consume, topic: t, body: x", "body is only valid for produce"},
		{"action: produce, topic: t, body: \"{{bad\"", "rocketmq.body"},
	}
	for i, tc := range cases {
		src := strings.Replace(base, "%s", tc.field, 1)
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
	wrongKind := strings.Replace(base, "connection: rmq", "connection: db", 1)
	wrongKind = strings.Replace(wrongKind, "%s", "action: produce, topic: t", 1)
	if _, err := Parse([]byte(wrongKind)); err == nil || !strings.Contains(err.Error(), "requires a rocketmq connection") {
		t.Fatalf("wrong kind err = %v", err)
	}
	missingBlock := "version: 2\nconnections: [{name: c, kind: rocketmq, rocketmq: {name_server: [h], group: g}}]\nendpoints: [{name: e, protocol: rocketmq, http: {path: /}}]\n"
	if _, err := Parse([]byte(missingBlock)); err == nil || !strings.Contains(err.Error(), "rocketmq block is missing") {
		t.Fatalf("missing endpoint block err = %v", err)
	}
}

func TestResolveRocketMQConnection(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: rmq
    kind: rocketmq
    rocketmq:
      name_server: ["{{env.RMQ_NS}}"]
      group: "{{env.RMQ_GROUP}}"
      access_key: "{{env.RMQ_AK}}"
      secret_key: "{{env.RMQ_SK}}"
      namespace: "{{env.RMQ_NS_SPACE}}"
endpoints:
  - name: e
    protocol: rocketmq
    rocketmq: {connection: rmq, topic: t}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	env := func(key string) string {
		return map[string]string{
			"RMQ_NS": "ns:9876", "RMQ_GROUP": "g", "RMQ_AK": "ak", "RMQ_SK": "sk", "RMQ_NS_SPACE": "space",
		}[key]
	}
	conns, err := scn.ResolveConnections(env)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	conn := conns["rmq"]
	if conn.RocketMQ == nil || conn.RocketMQ.NameServer[0] != "ns:9876" || conn.RocketMQ.SecretKey != "sk" || conn.RocketMQ.Namespace != "space" {
		t.Fatalf("rocketmq connection = %+v", conn.RocketMQ)
	}
	if _, err := scn.ResolveConnections(nil); err == nil {
		t.Fatal("missing env accepted")
	}
	if _, err := resolveRocketMQConnection(exec.Connection{Name: "rmq"}, &ConnectionDef{Name: "rmq", Kind: exec.ProtocolRocketMQ}, nil); err == nil {
		t.Fatal("missing config accepted")
	}
	valid := &ConnectionDef{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &RocketMQConnectionDef{
		NameServer: []*Template{mustTemplate(t, "ns")}, Group: mustTemplate(t, "g"),
		AccessKey: mustTemplate(t, "{{env.MISSING}}"),
	}}
	if _, err := resolveRocketMQConnection(exec.Connection{Name: "rmq"}, valid, func(field string, tpl *Template) (string, error) {
		if strings.HasPrefix(field, "rocketmq.access_key") {
			return "", errors.New("render boom")
		}
		if tpl == nil {
			return "", nil
		}
		return "value", nil
	}); err == nil {
		t.Fatal("access key render error accepted")
	}
	emptyServer := &ConnectionDef{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &RocketMQConnectionDef{
		NameServer: []*Template{mustTemplate(t, "{{env.EMPTY}}")}, Group: mustTemplate(t, "g"),
	}}
	if _, err := resolveRocketMQConnection(exec.Connection{Name: "rmq"}, emptyServer, func(field string, tpl *Template) (string, error) {
		if strings.Contains(field, "name_server") {
			return "", nil
		}
		return "g", nil
	}); err == nil {
		t.Fatal("empty server accepted")
	}
	emptyGroup := &ConnectionDef{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &RocketMQConnectionDef{
		NameServer: []*Template{mustTemplate(t, "ns")}, Group: mustTemplate(t, "{{env.EMPTY}}"),
	}}
	if _, err := resolveRocketMQConnection(exec.Connection{Name: "rmq"}, emptyGroup, func(field string, tpl *Template) (string, error) {
		if strings.Contains(field, "group") {
			return "", nil
		}
		return "ns", nil
	}); err == nil {
		t.Fatal("empty group accepted")
	}
}

func TestResolveRocketMQRenderErrors(t *testing.T) {
	makeDef := func(field string) *ConnectionDef {
		def := &ConnectionDef{Name: "rmq", Kind: exec.ProtocolRocketMQ, RocketMQ: &RocketMQConnectionDef{
			NameServer: []*Template{mustTemplate(t, "ns")}, Group: mustTemplate(t, "g"),
		}}
		switch field {
		case "group":
			def.RocketMQ.Group = mustTemplate(t, "g")
		case "access_key":
			def.RocketMQ.AccessKey = mustTemplate(t, "ak")
		case "secret_key":
			def.RocketMQ.SecretKey = mustTemplate(t, "sk")
		case "namespace":
			def.RocketMQ.Namespace = mustTemplate(t, "ns")
		}
		return def
	}
	for _, field := range []string{"group", "access_key", "secret_key", "namespace"} {
		def := makeDef(field)
		render := func(target string, tpl *Template) (string, error) {
			if strings.Contains(target, field) {
				return "", errors.New("render boom")
			}
			if tpl == nil {
				return "", nil
			}
			return "value", nil
		}
		if _, err := resolveRocketMQConnection(exec.Connection{Name: "rmq"}, def, render); err == nil {
			t.Fatalf("%s render error accepted", field)
		}
	}
}
