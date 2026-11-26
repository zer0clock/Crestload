package scenario

import (
	"strings"
	"testing"
)

func TestV2TopLevelErrors(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"v2 flows", "version: 2\nflows: [{name: f, steps: []}]\n", "version 2 uses transactions"},
		{"v1 v2 sections", "version: 1\nendpoints: [{name: e, protocol: http, http: {path: /}}]\nflows: []\n", "require version 2"},
		{"v2 no endpoints", "version: 2\ntransactions: []\n", "at least one endpoint"},
		{"v2 no transactions", "version: 2\nendpoints: [{name: e, protocol: http, http: {path: /}}]\n", "at least one transaction"},
		{"v2 nil connection", "version: 2\nconnections: [null]\nendpoints: []\ntransactions: []\n", "connections[0] is empty"},
		{"v2 nil endpoint", "version: 2\nendpoints: [null]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n", "endpoints[0] is empty"},
		{"v2 nil transaction", "version: 2\nendpoints: [{name: e, protocol: http, http: {path: /}}]\ntransactions: [null]\n", "transactions[0] is empty"},
		{"v2 unknown top field", "version: 2\nbogus: 1\n", "field bogus not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}
}

func TestV2ConnectionErrors(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"name empty", "version: 2\nconnections: [{kind: mysql, mysql: {host: h, user: u, database: d}}]\n", "name is required"},
		{"name long", "version: 2\nconnections: [{name: " + strings.Repeat("c", 121) + ", kind: mysql, mysql: {host: h, user: u, database: d}}]\n", "name is too long"},
		{"duplicate", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}}, {name: c, kind: mysql, mysql: {host: h, user: u, database: d}}]\n", "duplicate connection"},
		{"no block", "version: 2\nconnections: [{name: c, kind: mysql}]\n", "exactly one connection block"},
		{"two blocks", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}, kafka: {brokers: [x]}}]\n", "exactly one connection block"},
		{"kind unknown", "version: 2\nconnections: [{name: c, kind: redis, mysql: {host: h, user: u, database: d}}]\n", "unsupported kind"},
		{"kind mismatch", "version: 2\nconnections: [{name: c, kind: kafka, mysql: {host: h, user: u, database: d}}]\n", "kafka block is missing"},
		{"mysql required", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h}}]\n", "requires host, user and database"},
		{"mysql port", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, port: 70000}}]\n", "port must be between"},
		{"mysql max open", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, max_open: -1}}]\n", "max_open must be between"},
		{"mysql max idle", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, max_open: 4, max_idle: 5}}]\n", "max_idle must satisfy"},
		{"mysql lifetime", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, conn_max_lifetime_ms: -1}}]\n", "conn_max_lifetime_ms"},
		{"mysql dial", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, dial_timeout_ms: 1}}]\n", "dial_timeout_ms"},
		{"mysql tls", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, tls: bogus}}]\n", "tls must be"},
		{"mysql env only", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: \"{{vu.id}}\", user: u, database: d}}]\n", "only {{env.X}} placeholders"},
		{"mysql param key", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d, params: {\" \": x}}}]\n", "invalid key"},
		{"ck base missing", "version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {database: d}}]\n", "base_url must be a valid"},
		{"ck base bad", "version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: \"ftp://x\"}}]\n", "base_url must be a valid"},
		{"ck base tpl", "version: 2\nconnections: [{name: c, kind: clickhouse, clickhouse: {base_url: \"{{unclosed\"}}]\n", "base_url"},
		{"kafka brokers empty", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: []}}]\n", "between 1 and"},
		{"kafka broker empty", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [\" \"]}}]\n", "is empty"},
		{"kafka broker env", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [\"{{vars.x}}\"]}}]\n", "only {{env.X}}"},
		{"kafka acks", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b], acks: bogus}}]\n", "acks must be"},
		{"kafka dial", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b], dial_timeout_ms: 1}}]\n", "dial_timeout_ms"},
		{"kafka sasl mech", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b], sasl: {mechanism: kerberos}}}]\n", "sasl.mechanism"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}
}

func TestV2EndpointErrors(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"name empty", "version: 2\nendpoints: [{protocol: http, http: {path: /}}]\n", "name is required"},
		{"name long", "version: 2\nendpoints: [{name: " + strings.Repeat("e", 201) + ", protocol: http, http: {path: /}}]\n", "name is too long"},
		{"duplicate", "version: 2\nendpoints: [{name: e, protocol: http, http: {path: /}}, {name: e, protocol: http, http: {path: /}}]\n", "duplicate endpoint"},
		{"no block", "version: 2\nendpoints: [{name: e, protocol: http}]\n", "exactly one protocol block"},
		{"two blocks", "version: 2\nendpoints: [{name: e, protocol: http, http: {path: /}, kafka: {connection: c, topic: t}}]\n", "exactly one protocol block"},
		{"protocol mismatch", "version: 2\nendpoints: [{name: e, protocol: kafka, http: {path: /}}]\n", "kafka block is missing"},
		{"protocol unknown", "version: 2\nendpoints: [{name: e, protocol: grpc, http: {path: /}}]\n", "unsupported protocol"},
		{"http path", "version: 2\nendpoints: [{name: e, protocol: http, http: {path: \"{{bad\"}}]\n", "path"},
		{"ws url", "version: 2\nendpoints: [{name: e, protocol: websocket, websocket: {}}]\n", "url is required"},
		{"ws bad url", "version: 2\nendpoints: [{name: e, protocol: websocket, websocket: {url: \"http://x\"}}]\n", "valid ws(s) URL"},
		{"ws send type", "version: 2\nendpoints: [{name: e, protocol: websocket, websocket: {url: \"ws://x\", send: hi, send_type: json}}]\n", "send_type"},
		{"ws no send", "version: 2\nendpoints: [{name: e, protocol: websocket, websocket: {url: \"ws://x\"}}]\n", "must send a message"},
		{"ws status", "version: 2\nendpoints: [{name: e, protocol: websocket, websocket: {url: \"ws://x\", send: hi, expect: {status: [200]}}}]\n", "expect.status is only"},
		{"mysql conn missing", "version: 2\nendpoints: [{name: e, protocol: mysql, mysql: {sql: q}}]\n", "connection is required"},
		{"mysql conn unknown", "version: 2\nendpoints: [{name: e, protocol: mysql, mysql: {connection: c, sql: q}}]\n", "unknown connection"},
		{"mysql mode", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: mysql, mysql: {connection: c, sql: q, mode: bad}}]\n", "mode must be"},
		{"mysql sql", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: mysql, mysql: {connection: c}}]\n", "sql is required"},
		{"mysql max rows", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: mysql, mysql: {connection: c, sql: q, max_rows: 99999}}]\n", "max_rows"},
		{"mysql status", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: mysql, mysql: {connection: c, sql: q, expect: {status: [200]}}}]\n", "expect.status is only"},
		{"ck conn missing", "version: 2\nendpoints: [{name: e, protocol: clickhouse, clickhouse: {query: q}}]\n", "connection is required"},
		{"ck kind", "version: 2\nconnections: [{name: c, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: clickhouse, clickhouse: {connection: c, query: q}}]\n", "requires a clickhouse connection"},
		{"kafka action", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: t, action: x}}]\n", "action must be"},
		{"kafka topic", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c}}]\n", "topic is required"},
		{"kafka consume dynamic", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: \"{{x}}\", action: consume}}]\n", "static string"},
		{"kafka consume produce fields", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: t, action: consume, value: v}}]\n", "produce fields are not valid"},
		{"kafka produce consume fields", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: t, group: g}}]\n", "consume fields are not valid"},
		{"kafka start", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: t, action: consume, start: bad}}]\n", "start must be"},
		{"kafka max", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: t, action: consume, max_records: 5000}}]\n", "max_records"},
		{"kafka min", "version: 2\nconnections: [{name: c, kind: kafka, kafka: {brokers: [b]}}]\nendpoints: [{name: e, protocol: kafka, kafka: {connection: c, topic: t, action: consume, max_records: 1, min_records: 2}}]\n", "min_records"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}
}

func TestV2TransactionErrors(t *testing.T) {
	base := "version: 2\nendpoints: [{name: e, protocol: http, http: {path: /}}]\n"
	cases := []struct{ name, src, want string }{
		{"name empty", base + "transactions: [{steps: [{endpoint: e}]}]\n", "name is required"},
		{"name long", base + "transactions: [{name: " + strings.Repeat("t", 121) + ", steps: [{endpoint: e}]}]\n", "name is too long"},
		{"duplicate", base + "transactions: [{name: t, steps: [{endpoint: e}]}, {name: t, steps: [{endpoint: e}]}]\n", "duplicate transaction"},
		{"weight", base + "transactions: [{name: t, weight: 2000000, steps: [{endpoint: e}]}]\n", "weight is too large"},
		{"wait", base + "transactions: [{name: t, wait_ms: {min_ms: 5, max_ms: 4}, steps: [{endpoint: e}]}]\n", "wait_ms"},
		{"no steps", base + "transactions: [{name: t, steps: []}]\n", "at least one step"},
		{"unknown endpoint", base + "transactions: [{name: t, steps: [{endpoint: nope}]}]\n", "unknown endpoint"},
		{"request step", base + "transactions: [{name: t, steps: [{request: {path: /}}]}]\n", "request/transaction are v1"},
		{"transaction step", base + "transactions: [{name: t, steps: [{transaction: {name: x, steps: []}}]}]\n", "request/transaction are v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { parseExpectError(t, tc.src, tc.want) })
	}
}
