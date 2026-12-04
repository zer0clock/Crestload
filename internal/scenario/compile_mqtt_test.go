package scenario

import (
	"errors"
	"strings"
	"testing"

	"crestload/internal/exec"
)

func TestCompileMQTTScenario(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: broker
    kind: mqtt
    mqtt:
      addr: "{{env.MQTT_ADDR}}"
      username: user
      password: "{{env.MQTT_PASSWORD}}"
      tls: true
      tls_skip_verify: true
      keepalive_ms: 15000
      dial_timeout_ms: 2000
endpoints:
  - name: pub
    protocol: mqtt
    mqtt:
      connection: broker
      action: publish
      topic: "load/{{vu.id}}"
      payload: '{"id": {{vu.id}}}'
      qos: 1
      retain: true
      expect: {body_contains: ok}
  - name: sub
    protocol: mqtt
    mqtt: {connection: broker, action: subscribe, topic: load/#, qos: 0}
transactions:
  - name: t
    steps: [{endpoint: pub}, {endpoint: sub}]
`)
	conn := scn.Connections[0]
	if conn.Kind != exec.ProtocolMQTT || conn.MQTT == nil || !conn.MQTT.TLS || conn.MQTT.KeepAlive <= 0 {
		t.Fatalf("connection = %+v", conn)
	}
	steps := scn.Flows[0].Steps[0].(*TransactionStep).Steps
	pub := steps[0].(*ProtocolStep)
	if pub.Kind != exec.ProtocolMQTT || pub.MQTT == nil || pub.MQTT.Action != "publish" || pub.MQTT.QoS != 1 || !pub.MQTT.Retain || pub.MQTT.Payload == nil {
		t.Fatalf("publish step = %+v", pub)
	}
	sub := steps[1].(*ProtocolStep)
	if sub.MQTT.Action != "subscribe" || sub.MQTT.Payload != nil {
		t.Fatalf("subscribe step = %+v", sub)
	}
}

func TestCompileMQTTDefaultAction(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: b
    kind: mqtt
    mqtt: {addr: h}
endpoints:
  - name: e
    protocol: mqtt
    mqtt: {connection: b, topic: t}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	step := scn.Flows[0].Steps[0].(*TransactionStep).Steps[0].(*ProtocolStep)
	if step.MQTT == nil || step.MQTT.Action != "publish" {
		t.Fatalf("default action = %+v", step.MQTT)
	}
}

func TestCompileMQTTErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"version: 2\nconnections: [{name: c, kind: mqtt, mqtt: {}}]\n", "requires addr"},
		{"version: 2\nconnections: [{name: c, kind: mqtt, mqtt: {addr: h, dial_timeout_ms: 5}}]\n", "dial_timeout_ms"},
		{"version: 2\nconnections: [{name: c, kind: mqtt, mqtt: {addr: h, keepalive_ms: 100}}]\n", "keepalive_ms"},
		{"version: 2\nconnections: [{name: c, kind: mqtt, mqtt: {addr: \"{{vu.id}}\"}}]\n", "only {{env.X}}"},
		{"version: 2\nconnections: [{name: c, kind: mqtt, mysql: {host: h, user: u, database: d}}]\n", "mqtt block is missing"},
		{"version: 2\nconnections: [{name: b, kind: mqtt, mqtt: {addr: h}}]\nendpoints: [{name: e, protocol: mqtt, http: {path: /}}]\n", "mqtt block is missing"},
	}
	for i, tc := range cases {
		_, err := Parse([]byte(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
	base := `version: 2
connections:
  - name: b
    kind: mqtt
    mqtt: {addr: h}
  - name: db
    kind: mysql
    mysql: {host: h, user: u, database: d}
endpoints:
  - name: e
    protocol: mqtt
    mqtt: {connection: b, %s}
transactions:
  - name: t
    steps: [{endpoint: e}]
`
	endpointCases := []struct{ field, want string }{
		{"action: wat, topic: t", "action must be publish or subscribe"},
		{"action: publish", "topic is required"},
		{"action: publish, topic: \"{{bad\"", "mqtt.topic"},
		{"action: publish, topic: t, qos: 2", "qos must be 0 or 1"},
		{"action: subscribe, topic: t, payload: x", "payload is only valid for publish"},
		{"action: publish, topic: t, payload: \"{{bad\"", "mqtt.payload"},
	}
	for i, tc := range endpointCases {
		src := strings.Replace(base, "%s", tc.field, 1)
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("endpoint case %d err = %v, want %q", i, err, tc.want)
		}
	}
	wrongKind := strings.Replace(base, "connection: b", "connection: db", 1)
	wrongKind = strings.Replace(wrongKind, "%s", "action: publish, topic: t", 1)
	if _, err := Parse([]byte(wrongKind)); err == nil || !strings.Contains(err.Error(), "requires a mqtt connection") {
		t.Fatalf("wrong kind err = %v", err)
	}
}

func TestResolveMQTTConnection(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: b
    kind: mqtt
    mqtt: {addr: "{{env.MQTT_ADDR}}", username: "{{env.MQTT_USER}}", password: "{{env.MQTT_PASS}}"}
endpoints:
  - name: e
    protocol: mqtt
    mqtt: {connection: b, action: publish, topic: t}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	conns, err := scn.ResolveConnections(func(key string) string {
		return map[string]string{"MQTT_ADDR": "broker:1883", "MQTT_USER": "u", "MQTT_PASS": "p"}[key]
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	conn := conns["b"]
	if conn.MQTT == nil || conn.MQTT.Addr != "broker:1883" || conn.MQTT.Username != "u" || conn.MQTT.Password != "p" {
		t.Fatalf("mqtt connection = %+v", conn.MQTT)
	}
	if _, err := scn.ResolveConnections(nil); err == nil {
		t.Fatal("missing env accepted")
	}
	if _, err := resolveMQTTConnection(exec.Connection{Name: "b"}, &ConnectionDef{Name: "b", Kind: exec.ProtocolMQTT}, nil); err == nil {
		t.Fatal("missing config accepted")
	}
	usernameFail := &ConnectionDef{Name: "b", Kind: exec.ProtocolMQTT, MQTT: &MQTTConnectionDef{
		Addr: mustTemplate(t, "h"), Username: mustTemplate(t, "{{env.MISSING}}"),
	}}
	if _, err := resolveMQTTConnection(exec.Connection{Name: "b"}, usernameFail, func(field string, tpl *Template) (string, error) {
		if field == "mqtt.addr" {
			return "h", nil
		}
		return "", errMQTTRender
	}); err == nil {
		t.Fatal("username render error accepted")
	}
	passwordFail := &ConnectionDef{Name: "b", Kind: exec.ProtocolMQTT, MQTT: &MQTTConnectionDef{
		Addr: mustTemplate(t, "h"), Password: mustTemplate(t, "{{env.MISSING}}"),
	}}
	if _, err := resolveMQTTConnection(exec.Connection{Name: "b"}, passwordFail, func(field string, tpl *Template) (string, error) {
		if field == "mqtt.addr" {
			return "h", nil
		}
		return "", errMQTTRender
	}); err == nil {
		t.Fatal("password render error accepted")
	}
}

var errMQTTRender = errors.New("render failed")
