package scenario

import (
	"fmt"
	"strings"
	"testing"

	"crestload/internal/exec"
)

func mustTemplate(t *testing.T, raw string) *Template {
	t.Helper()
	tpl, err := CompileTemplate(raw)
	if err != nil {
		t.Fatalf("CompileTemplate(%q): %v", raw, err)
	}
	return tpl
}

func TestCompileCoverageScenarioDefaults(t *testing.T) {
	if _, err := Parse([]byte("name: no-version\nflows:\n  - name: f\n    steps:\n      - request: {method: GET, path: /}\n")); err != nil {
		t.Fatalf("version 0 should default to 1: %v", err)
	}
	parseExpectError(t, "version: 1\nflows:\n  - name: f\n    steps:\n      - endpoint: e\n", "endpoint steps require version 2")
}

func TestCompileCoverageConnectionBlockMissing(t *testing.T) {
	cases := []struct{ src, want string }{
		{"version: 2\nconnections: [{name: c, kind: mysql, kafka: {brokers: [b]}}]\n", "mysql block is missing"},
		{"version: 2\nconnections: [{name: c, kind: clickhouse, kafka: {brokers: [b]}}]\n", "clickhouse block is missing"},
		{"version: 2\nconnections: [{name: c, kind: kafka, mysql: {host: h, user: u, database: d}}]\n", "kafka block is missing"},
	}
	for _, tc := range cases {
		parseExpectError(t, tc.src, tc.want)
	}
}

func TestCompileCoverageConnectionFieldErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: " + strings.Repeat("x", 8193) + ", user: u, database: d}}]\n", "too long"},
		{"version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: \"{{bad\"}}]\n", "base_url"},
		{"version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: http://x, database: \"{{bad\"}}]\n", "database"},
		{"version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: http://x, username: \"{{bad\"}}]\n", "username"},
		{"version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: http://x, password: \"{{bad\"}}]\n", "password"},
		{"version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: http://x, headers: {\" \": v}}}]\n", "invalid key"},
		{"version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b], sasl: {mechanism: \"\"}}}]\nendpoints: [{name: e, protocol: http, http: {path: /x}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n", ""},
	}
	for i, tc := range cases {
		if tc.want == "" {
			if _, err := Parse([]byte(tc.src)); err != nil {
				t.Fatalf("empty sasl mechanism should default: %v", err)
			}
			continue
		}
		t.Run(fmt.Sprint(i), func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}
}

func TestCompileCoverageConnectionEnvMapLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString("version: 2\nconnections:\n  - name: c\n    kind: mysql\n    mysql:\n      host: h\n      user: u\n      database: d\n      params:\n")
	for i := 0; i < 101; i++ {
		fmt.Fprintf(&b, "        p%d: v\n", i)
	}
	parseExpectError(t, b.String(), "too many entries")
}

func TestCompileCoverageWarnLiteralSecretNil(t *testing.T) {
	b := &builder{}
	b.warnLiteralSecret("c", "password", nil)
	if len(b.warnings) != 0 {
		t.Fatalf("warnings = %v", b.warnings)
	}
}

func TestCompileCoverageResolveConnectionErrors(t *testing.T) {
	missing := mustTemplate(t, "{{env.MISSING_VALUE}}")
	valid := mustTemplate(t, "value")
	cases := []struct {
		def  *ConnectionDef
		want string
	}{
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMySQL}, "missing mysql config"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse}, "missing clickhouse config"},
		{&ConnectionDef{Name: "k", Kind: exec.ProtocolKafka}, "missing kafka config"},
		{&ConnectionDef{Name: "x", Kind: "amqp"}, "unsupported kind"},
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMQTT}, "missing mqtt config"},
		{&ConnectionDef{Name: "g", Kind: exec.ProtocolGRPC}, "missing grpc config"},
		{&ConnectionDef{Name: "p", Kind: exec.ProtocolPostgres}, "missing postgres config"},
		{&ConnectionDef{Name: "r", Kind: exec.ProtocolRedis}, "missing redis config"},
		{&ConnectionDef{Name: "p", Kind: exec.ProtocolPostgres, Postgres: &PostgresConnectionDef{Host: missing, User: valid, Password: valid, Database: valid}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "p", Kind: exec.ProtocolPostgres, Postgres: &PostgresConnectionDef{Host: valid, User: missing, Password: valid, Database: valid}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "p", Kind: exec.ProtocolPostgres, Postgres: &PostgresConnectionDef{Host: valid, User: valid, Password: missing, Database: valid}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "p", Kind: exec.ProtocolPostgres, Postgres: &PostgresConnectionDef{Host: valid, User: valid, Password: valid, Database: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "p", Kind: exec.ProtocolPostgres, Postgres: &PostgresConnectionDef{Host: valid, User: valid, Password: valid, Database: valid, Params: map[string]*Template{"p": missing}}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "r", Kind: exec.ProtocolRedis, Redis: &RedisConnectionDef{Addr: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "r", Kind: exec.ProtocolRedis, Redis: &RedisConnectionDef{Addr: valid, Username: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "r", Kind: exec.ProtocolRedis, Redis: &RedisConnectionDef{Addr: valid, Password: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMySQL, MySQL: &MySQLConnectionDef{Host: missing, User: valid, Password: valid, Database: valid}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMySQL, MySQL: &MySQLConnectionDef{Host: valid, User: missing, Password: valid, Database: valid}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMySQL, MySQL: &MySQLConnectionDef{Host: valid, User: valid, Password: missing, Database: valid}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMySQL, MySQL: &MySQLConnectionDef{Host: valid, User: valid, Password: valid, Database: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "m", Kind: exec.ProtocolMySQL, MySQL: &MySQLConnectionDef{Host: valid, User: valid, Password: valid, Database: valid, Params: map[string]*Template{"p": missing}}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: valid}}, "base_url"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: mustTemplate(t, "http://x"), Database: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: mustTemplate(t, "http://x"), Username: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: mustTemplate(t, "http://x"), Password: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: mustTemplate(t, "http://x"), Headers: map[string]*Template{"h": missing}}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "c", Kind: exec.ProtocolClickHouse, ClickHouse: &ClickHouseConnectionDef{BaseURL: mustTemplate(t, "http://x"), Params: map[string]*Template{"p": missing}}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "k", Kind: exec.ProtocolKafka, Kafka: &KafkaConnectionDef{Brokers: []*Template{missing}}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "k", Kind: exec.ProtocolKafka, Kafka: &KafkaConnectionDef{Brokers: []*Template{valid}, ClientID: missing}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "k", Kind: exec.ProtocolKafka, Kafka: &KafkaConnectionDef{Brokers: []*Template{valid}, SASL: &KafkaSASLDef{Mechanism: "plain", Username: missing, Password: valid}}}, "MISSING_VALUE"},
		{&ConnectionDef{Name: "k", Kind: exec.ProtocolKafka, Kafka: &KafkaConnectionDef{Brokers: []*Template{valid}, SASL: &KafkaSASLDef{Mechanism: "plain", Username: valid, Password: missing}}}, "MISSING_VALUE"},
	}
	for i, tc := range cases {
		scn := &Scenario{Connections: []*ConnectionDef{tc.def}}
		_, err := scn.ResolveConnections(func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d: err = %v, want %q", i, err, tc.want)
		}
	}
	scn := &Scenario{Connections: []*ConnectionDef{{Name: "k", Kind: exec.ProtocolKafka, Kafka: &KafkaConnectionDef{Brokers: []*Template{mustTemplate(t, "{{env.EMPTY_BROKER}}")}}}}}
	t.Setenv("EMPTY_BROKER", "")
	if _, err := scn.ResolveConnections(nil); err == nil || !strings.Contains(err.Error(), "empty after rendering") {
		t.Fatalf("empty broker: %v", err)
	}
}

func TestCompileCoverageExtractHeaderForbidden(t *testing.T) {
	parseExpectError(t, `version: 2
endpoints:
  - name: e
    protocol: mysql
    mysql:
      connection: c
      sql: q
      extract: {h: {header: X}}
connections:
  - {name: c, kind: mysql, mysql: {host: h, user: u, database: d}}
`, "header extraction is only supported")
}

func TestCompileCoverageProtocolFieldErrors(t *testing.T) {
	base := "version: 2\nconnections: [{name: m, kind: mysql, mysql: {host: h, user: u, database: d}}, {name: k, kind: kafka, kafka: {brokers: [b]}}, {name: c, kind: clickhouse, clickhouse: {base_url: http://x}}]\n"
	cases := []struct{ endpoint, want string }{
		{"  - {name: w, protocol: websocket, websocket: {url: \"{{bad\", send: hi}}", "websocket.url"},
		{"  - {name: w, protocol: websocket, websocket: {url: \"ws://x\", send: " + strings.Repeat("x", maxRequestBody+1) + "}}", "websocket.send exceeds"},
		{"  - {name: w, protocol: websocket, websocket: {url: \"ws://x\", send: \"{{bad\"}}", "websocket.send"},
		{"  - {name: q, protocol: mysql, mysql: {connection: m, sql: q, args: [\"{{bad\"]}}", "mysql.args"},
		{"  - {name: q, protocol: mysql, mysql: {connection: m, sql: q, args: [\"" + strings.Repeat("x", maxRequestBody+1) + "\"]}}", "args[0] is too large"},
		{"  - {name: e, protocol: mysql, mysql: {connection: m, sql: q, args: []}}", ""},
		{"  - {name: q, protocol: mysql, mysql: {connection: m, sql: q, timeout_ms: 1}}", "timeout_ms must be"},
		{"  - {name: q, protocol: clickhouse, clickhouse: {connection: c, query: \"{{bad\"}}", "clickhouse.query"},
		{"  - {name: q, protocol: clickhouse, clickhouse: {connection: c, query: " + strings.Repeat("x", maxRequestBody+1) + "}}", "clickhouse.query exceeds"},
		{"  - {name: q, protocol: kafka, kafka: {connection: k, action: produce, topic: t, value: " + strings.Repeat("x", maxRequestBody+1) + "}}", "kafka.value exceeds"},
		{"  - {name: q, protocol: kafka, kafka: {connection: k, action: produce, topic: t, value: \"{{bad\"}}", "kafka.value"},
		{"  - {name: q, protocol: kafka, kafka: {connection: k, action: produce, topic: t, key: " + strings.Repeat("x", maxRequestBody+1) + "}}", "kafka.key exceeds"},
		{"  - {name: q, protocol: kafka, kafka: {connection: k, action: produce, topic: t, key: \"{{bad\"}}", "kafka.key"},
		{"  - {name: q, protocol: kafka, kafka: {connection: k, action: consume, topic: t, group: " + strings.Repeat("g", 201) + "}}", "group is too long"},
	}
	for _, tc := range cases {
		src := base + "endpoints:\n" + tc.endpoint + "\ntransactions:\n  - {name: t, steps: [{endpoint: e}]}\n"
		if tc.want == "" {
			if _, err := Parse([]byte(src)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			continue
		}
		parseExpectError(t, src, tc.want)
	}
}

func TestCompileCoverageArgsTooMany(t *testing.T) {
	args := strings.TrimSuffix(strings.Repeat("\"x\",", maxArgs+1), ",")
	src := "version: 2\nconnections: [{name: m, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints:\n  - {name: q, protocol: mysql, mysql: {connection: m, sql: q, args: [" + args + "]}}\ntransactions:\n  - {name: t, steps: [{endpoint: e}]}\n"
	parseExpectError(t, src, "mysql.args exceeds")
}

func TestCompileCoverageV2Limits(t *testing.T) {
	var b strings.Builder
	b.WriteString("version: 2\nconnections:\n")
	for i := 0; i < maxConnections+1; i++ {
		fmt.Fprintf(&b, "  - {name: c%d, kind: kafka, kafka: {brokers: [b]}}\n", i)
	}
	parseExpectError(t, b.String(), "too many connections")

	var e strings.Builder
	e.WriteString("version: 2\nendpoints:\n")
	for i := 0; i < maxEndpoints+1; i++ {
		e.WriteString("  - {name: e, protocol: http, http: {path: \"/x\"}}\n")
	}
	parseExpectError(t, e.String(), "too many endpoints")

	var tr strings.Builder
	tr.WriteString("version: 2\nendpoints: [{name: e, protocol: http, http: {path: /x}}]\ntransactions:\n")
	for i := 0; i < maxTransactions+1; i++ {
		tr.WriteString("  - {name: t, steps: [{endpoint: e}]}\n")
	}
	parseExpectError(t, tr.String(), "too many transactions")

	var st strings.Builder
	st.WriteString("version: 2\nendpoints: [{name: e, protocol: http, http: {path: /x}}]\ntransactions:\n  - name: t\n    steps:\n")
	for i := 0; i < maxStepsPerFlow+1; i++ {
		st.WriteString("      - {endpoint: e}\n")
	}
	parseExpectError(t, st.String(), "too many steps")
}

func TestCompileCoverageV2ProtocolBlockMissing(t *testing.T) {
	base := "version: 2\n"
	cases := []struct{ endpoint, want string }{
		{"  - {name: e, protocol: http, kafka: {connection: k, topic: t}}", "protocol is http but http block is missing"},
		{"  - {name: e, protocol: websocket, kafka: {connection: k, topic: t}}", "protocol is websocket but websocket block is missing"},
		{"  - {name: e, protocol: mysql, kafka: {connection: k, topic: t}}", "protocol is mysql but mysql block is missing"},
		{"  - {name: e, protocol: clickhouse, kafka: {connection: k, topic: t}}", "protocol is clickhouse but clickhouse block is missing"},
	}
	for _, tc := range cases {
		parseExpectError(t, base+"endpoints:\n"+tc.endpoint+"\ntransactions:\n  - {name: t, steps: [{endpoint: e}]}\n", tc.want)
	}
}

func TestCompileCoverageV2StepsDirect(t *testing.T) {
	b := &builder{}
	endpoints := map[string]Step{"e": &SleepStep{}}
	b.compileV2Steps([]*yamlStep{nil, &yamlStep{hasEndpoint: true, Endpoint: "e"}, &yamlStep{Sleep: &yamlSleep{}}}, endpoints, map[string]bool{})
	st := &ProtocolStep{}
	st.step()
}

func TestCompileCoverageYAMLEndpointDecode(t *testing.T) {
	parseExpectError(t, "version: 2\ntransactions:\n  - name: t\n    steps:\n      - endpoint: [a]\n", "endpoint must be a string")
}

func TestCompileCoverageConnectionMapTemplateErrors(t *testing.T) {
	src := `version: 2
connections:
  - name: c
    kind: clickhouse
    clickhouse:
      base_url: http://x
      headers:
        h: "{{bad"
endpoints: [{name: e, protocol: http, http: {path: /x}}]
transactions: [{name: t, steps: [{endpoint: e}]}]
`
	parseExpectError(t, src, "clickhouse.headers")
	src = strings.Replace(src, "headers:", "params:", 1)
	src = strings.Replace(src, "h: \"{{bad\"", "p: \"{{bad\"", 1)
	parseExpectError(t, src, "clickhouse.params")
}

func TestCompileCoverageKafkaConnectionTemplateErrors(t *testing.T) {
	base := `version: 2
connections:
  - name: c
    kind: kafka
    kafka:
      brokers: [b]
CONN
endpoints: [{name: e, protocol: http, http: {path: /x}}]
transactions: [{name: t, steps: [{endpoint: e}]}]
`
	cases := []struct{ conn, want string }{
		{"      client_id: \"{{bad\"", "client_id"},
		{"      sasl: {mechanism: plain, username: \"{{bad\"}", "sasl.username"},
		{"      sasl: {mechanism: plain, password: \"{{bad\"}", "sasl.password"},
	}
	for _, tc := range cases {
		parseExpectError(t, strings.Replace(base, "CONN", tc.conn, 1), tc.want)
	}
}

func TestCompileCoverageRemaining(t *testing.T) {
	// check_protocol status success
	step := &ProtocolStep{Name: "e", ExpectedStatus: []int{200}}
	if err := step.Check(&exec.HTTPResponse{Status: 200}, nil); err != nil {
		t.Fatalf("status ok: %v", err)
	}
	// literal password warning through scenario compile
	scn, err := Parse([]byte("version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, password: secret, database: d}}]\nendpoints: [{name: e, protocol: http, http: {path: /x}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"))
	if err != nil {
		t.Fatalf("literal password: %v", err)
	}
	if len(scn.Warnings) == 0 {
		t.Fatal("expected literal password warning")
	}
	// nil env path exercises the empty-env closure
	envScn := &Scenario{Connections: []*ConnectionDef{{Name: "m", Kind: exec.ProtocolMySQL, MySQL: &MySQLConnectionDef{
		Host: mustTemplate(t, "{{env.NOPE}}"), User: mustTemplate(t, "u"), Password: mustTemplate(t, "p"), Database: mustTemplate(t, "d"),
	}}}}
	if _, err := envScn.ResolveConnections(nil); err == nil {
		t.Fatal("expected missing env error")
	}
	if conns, err := (&Scenario{}).ResolveConnections(nil); err != nil || len(conns) != 0 {
		t.Fatalf("nil env: %v %d", err, len(conns))
	}
	// template HTTP path sets relative
	tplScn, err := Parse([]byte("version: 2\nendpoints: [{name: e, protocol: http, http: {path: \"{{env.PATH}}\"}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"))
	if err != nil || !tplScn.RequiresBaseURL {
		t.Fatalf("template path: %v requires=%v", err, tplScn != nil && tplScn.RequiresBaseURL)
	}
	// kafka missing connection
	parseExpectError(t, "version: 2\nendpoints: [{name: e, protocol: kafka, kafka: {topic: t}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n", "connection is required")
	// consume defaults
	defScn, err := Parse([]byte("version: 2\nconnections: [{name: k, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: k, action: consume, topic: t}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"))
	if err != nil {
		t.Fatalf("consume defaults: %v", err)
	}
	tx := defScn.Flows[0].Steps[0].(*TransactionStep)
	ps := tx.Steps[0].(*ProtocolStep)
	if ps.Kafka.MaxRecords != 1 {
		t.Fatalf("max records = %d", ps.Kafka.MaxRecords)
	}
	// unknown v2 step
	b := &builder{}
	b.compileV2Steps([]*yamlStep{{}}, map[string]Step{}, map[string]bool{})
	if len(b.errs) == 0 {
		t.Fatal("expected unknown step error")
	}
}
