package scenario

import (
	"strings"
	"testing"

	"crestload/internal/exec"
)

func TestCompilePostgresScenario(t *testing.T) {
	scn := parseGRPC(t, `version: 2
name: pg
connections:
  - name: pg
    kind: postgres
    postgres:
      host: db.internal
      port: 5433
      user: app
      password: secret
      database: load
      sslmode: require
      params: {search_path: public}
      max_open: 8
      max_idle: 2
      conn_max_lifetime_ms: 60000
      dial_timeout_ms: 2000
endpoints:
  - name: q
    protocol: postgres
    postgres:
      connection: pg
      mode: query
      sql: "SELECT id FROM t WHERE id = $1"
      args: ["{{vu.id}}"]
      max_rows: 5
      expect: {body_contains: rows}
transactions:
  - name: t
    steps: [{endpoint: q}]
`)
	conn := scn.Connections[0]
	if conn.Kind != exec.ProtocolPostgres || conn.Postgres == nil || conn.Postgres.SSLMode != "require" || conn.Postgres.MaxOpen != 8 {
		t.Fatalf("connection = %+v", conn)
	}
	step := scn.Flows[0].Steps[0].(*TransactionStep).Steps[0].(*ProtocolStep)
	if step.Kind != exec.ProtocolPostgres || step.SQL == nil || step.SQL.Mode != "query" || step.SQL.MaxRows != 5 {
		t.Fatalf("step = %+v", step)
	}
	if !step.ContinueOnError && len(step.Assertions) != 1 {
		t.Fatalf("assertions = %+v", step.Assertions)
	}
}

func TestCompilePostgresErrors(t *testing.T) {
	base := `version: 2
connections:
  - name: pg
    kind: postgres
    postgres: {host: h, user: u, database: d}
endpoints:
  - name: q
    protocol: postgres
    postgres: {connection: pg, sql: "SELECT 1", %s}
transactions:
  - name: t
    steps: [{endpoint: q}]
`
	cases := []struct{ field, want string }{
		{"mode: wat", "mode must be query or exec"},
		{"max_rows: 999999", "max_rows"},
		{"args: [" + strings.Repeat("\"x\",", 101) + "]", "exceeds 100 entries"},
	}
	for _, tc := range cases {
		src := strings.Replace(base, "%s", tc.field, 1)
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("field %q err = %v, want %q", tc.field, err, tc.want)
		}
	}
	badSQL := `version: 2
connections: [{name: pg, kind: postgres, postgres: {host: h, user: u, database: d}}]
endpoints: [{name: q, protocol: postgres, postgres: {connection: pg, sql: "{{bad"}}]
transactions: [{name: t, steps: [{endpoint: q}]}]
`
	if _, err := Parse([]byte(badSQL)); err == nil || !strings.Contains(err.Error(), "postgres.sql") {
		t.Fatalf("bad sql err = %v", err)
	}
	badArg := `version: 2
connections: [{name: pg, kind: postgres, postgres: {host: h, user: u, database: d}}]
endpoints: [{name: q, protocol: postgres, postgres: {connection: pg, sql: "SELECT 1", args: ["{{bad"]}}]
transactions: [{name: t, steps: [{endpoint: q}]}]
`
	if _, err := Parse([]byte(badArg)); err == nil || !strings.Contains(err.Error(), "postgres.args[0]") {
		t.Fatalf("bad arg err = %v", err)
	}
	defaultRows := `version: 2
connections: [{name: pg, kind: postgres, postgres: {host: h, user: u, database: d}}]
endpoints: [{name: q, protocol: postgres, postgres: {connection: pg, sql: "SELECT 1"}}]
transactions: [{name: t, steps: [{endpoint: q}]}]
`
	scn, err := Parse([]byte(defaultRows))
	if err != nil || scn.Flows[0].Steps[0].(*TransactionStep).Steps[0].(*ProtocolStep).SQL.MaxRows != 100 {
		t.Fatalf("default max rows = %v %v", scn, err)
	}
	missingSQL := strings.Replace(base, `postgres: {connection: pg, sql: "SELECT 1", %s}`, `postgres: {connection: pg}`, 1)
	if _, err := Parse([]byte(missingSQL)); err == nil || !strings.Contains(err.Error(), "sql is required") {
		t.Fatalf("missing sql err = %v", err)
	}
	wrongKind := strings.Replace(base, "connection: pg", "connection: other", 1)
	wrongKind = strings.Replace(wrongKind, "%s", "", 1)
	wrongKind = strings.Replace(wrongKind, "connections:\n  - name: pg\n    kind: postgres\n    postgres: {host: h, user: u, database: d}",
		"connections:\n  - name: pg\n    kind: postgres\n    postgres: {host: h, user: u, database: d}\n  - name: other\n    kind: mysql\n    mysql: {host: h, user: u, database: d}", 1)
	if _, err := Parse([]byte(wrongKind)); err == nil || !strings.Contains(err.Error(), "requires a postgres connection") {
		t.Fatalf("wrong kind err = %v", err)
	}
}

func TestCompilePostgresConnectionErrors(t *testing.T) {
	cases := []struct{ conn, want string }{
		{"postgres: {user: u, database: d}", "requires host, user and database"},
		{"postgres: {host: h, user: u, database: d, port: 99999}", "port must be"},
		{"postgres: {host: h, user: u, database: d, max_open: -1}", "max_open"},
		{"postgres: {host: h, user: u, database: d, max_idle: 100}", "max_idle"},
		{"postgres: {host: h, user: u, database: d, conn_max_lifetime_ms: -1}", "conn_max_lifetime_ms"},
		{"postgres: {host: h, user: u, database: d, dial_timeout_ms: 5}", "dial_timeout_ms"},
		{"postgres: {host: h, user: u, database: d, sslmode: weird}", "sslmode"},
	}
	for i, tc := range cases {
		src := "version: 2\nconnections: [{name: c, kind: postgres, " + tc.conn + "}]\n"
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
}

func TestCompileRedisScenario(t *testing.T) {
	scn := parseGRPC(t, `version: 2
name: redis
connections:
  - name: cache
    kind: redis
    redis: {addr: "127.0.0.1:6379", password: secret, db: 1, dial_timeout_ms: 1000}
endpoints:
  - name: get
    protocol: redis
    redis:
      connection: cache
      command: get
      args: ["user:{{vu.id}}"]
      expect: {body_contains: hello}
transactions:
  - name: t
    steps: [{endpoint: get}]
`)
	conn := scn.Connections[0]
	if conn.Kind != exec.ProtocolRedis || conn.Redis == nil || conn.Redis.DB != 1 || conn.Redis.Password == nil {
		t.Fatalf("connection = %+v", conn)
	}
	step := scn.Flows[0].Steps[0].(*TransactionStep).Steps[0].(*ProtocolStep)
	if step.Kind != exec.ProtocolRedis || step.Redis == nil || step.Redis.Command != "GET" || len(step.Redis.Args) != 1 {
		t.Fatalf("step = %+v", step)
	}
}

func TestCompileRedisErrors(t *testing.T) {
	base := `version: 2
connections:
  - name: cache
    kind: redis
    redis: {addr: "127.0.0.1:6379"}
endpoints:
  - name: get
    protocol: redis
    redis: {connection: cache, %s}
transactions:
  - name: t
    steps: [{endpoint: get}]
`
	cases := []struct{ field, want string }{
		{"command: \"" + strings.Repeat("X", 100) + "\"", "command is too long"},
		{"command: GET, args: [" + strings.Repeat("\"x\",", 101) + "]", "too many entries"},
	}
	for _, tc := range cases {
		src := strings.Replace(base, "%s", tc.field, 1)
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("field %q err = %v, want %q", tc.field, err, tc.want)
		}
	}
	missingCommand := strings.Replace(base, "%s", "", 1)
	if _, err := Parse([]byte(missingCommand)); err == nil || !strings.Contains(err.Error(), "command is required") {
		t.Fatalf("missing command err = %v", err)
	}
}

func TestCompileRedisConnectionErrors(t *testing.T) {
	cases := []struct{ conn, want string }{
		{"redis: {db: 1}", "requires addr"},
		{"redis: {addr: h, db: 9999}", "db must be"},
		{"redis: {addr: h, dial_timeout_ms: 5}", "dial_timeout_ms"},
	}
	for i, tc := range cases {
		src := "version: 2\nconnections: [{name: c, kind: redis, " + tc.conn + "}]\n"
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
}

func TestCompilePostgresConnectionTemplateErrors(t *testing.T) {
	cases := []struct{ conn, want string }{
		{"postgres: {host: \"{{vu.id}}\", user: u, database: d}", "only {{env.X}}"},
		{"postgres: {host: h, user: u, database: d, params: {p: \"{{vu.id}}\"}}", "only {{env.X}}"},
		{"redis: {addr: \"{{vu.id}}\"}", "only {{env.X}}"},
		{"redis: {addr: h, username: \"{{vu.id}}\"}", "only {{env.X}}"},
	}
	for i, tc := range cases {
		kind := "postgres"
		if strings.HasPrefix(tc.conn, "redis") {
			kind = "redis"
		}
		src := "version: 2\nconnections: [{name: c, kind: " + kind + ", " + tc.conn + "}]\n"
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
}

func TestCompileRedisEndpointErrors(t *testing.T) {
	base := "version: 2\nconnections: [{name: c, kind: redis, redis: {addr: h}}]\nendpoints: [{name: e, protocol: redis, redis: {connection: c, command: GET, %s}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"
	cases := []struct{ field, want string }{
		{"args: [\"{{bad\"]", "redis.args[0]"},
	}
	for i, tc := range cases {
		src := strings.Replace(base, "%s", tc.field, 1)
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
	missingCommand := "version: 2\nconnections: [{name: c, kind: redis, redis: {addr: h}}]\nendpoints: [{name: e, protocol: redis, redis: {connection: c}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"
	if _, err := Parse([]byte(missingCommand)); err == nil || !strings.Contains(err.Error(), "command is required") {
		t.Fatalf("missing command err = %v", err)
	}
	unknown := "version: 2\nconnections: [{name: c, kind: redis, redis: {addr: h}}]\nendpoints: [{name: e, protocol: redis, redis: {connection: missing, command: GET}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"
	if _, err := Parse([]byte(unknown)); err == nil || !strings.Contains(err.Error(), "unknown connection") {
		t.Fatalf("unknown connection err = %v", err)
	}
	wrongKind := "version: 2\nconnections: [{name: c, kind: redis, redis: {addr: h}}, {name: m, kind: mysql, mysql: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: redis, redis: {connection: m, command: GET}}]\ntransactions: [{name: t, steps: [{endpoint: e}]}]\n"
	if _, err := Parse([]byte(wrongKind)); err == nil || !strings.Contains(err.Error(), "requires a redis connection") {
		t.Fatalf("wrong kind err = %v", err)
	}
}

func TestCompileSQLNoSQLBlockErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"version: 2\nconnections: [{name: c, kind: postgres, mysql: {host: h, user: u, database: d}}]\n", "postgres block is missing"},
		{"version: 2\nconnections: [{name: c, kind: redis, mysql: {host: h, user: u, database: d}}]\n", "redis block is missing"},
		{"version: 2\nconnections: [{name: c, kind: postgres, postgres: {host: h, user: u, database: d}}]\nendpoints: [{name: e, protocol: postgres, http: {path: /}}]\n", "postgres block is missing"},
		{"version: 2\nconnections: [{name: c, kind: redis, redis: {addr: h}}]\nendpoints: [{name: e, protocol: redis, http: {path: /}}]\n", "redis block is missing"},
	}
	for i, tc := range cases {
		_, err := Parse([]byte(tc.src))
		if err == nil || !containsAny(err.Error(), tc.want) {
			t.Fatalf("case %d err = %v, want %q", i, err, tc.want)
		}
	}
}

func containsAny(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle || indexOfText(haystack, needle) >= 0)
}

func indexOfText(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
