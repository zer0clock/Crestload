package scenario

import (
	"testing"

	"crestload/internal/exec"
)

func TestResolvePostgresAndRedisConnections(t *testing.T) {
	scn := parseGRPC(t, `version: 2
connections:
  - name: pg
    kind: postgres
    postgres:
      host: "{{env.PG_HOST}}"
      user: app
      password: "{{env.PG_PASSWORD}}"
      database: load
      params: {search_path: "{{env.PG_SCHEMA}}"}
  - name: cache
    kind: redis
    redis:
      addr: "{{env.REDIS_ADDR}}"
      username: "{{env.REDIS_USER}}"
      password: "{{env.REDIS_PASSWORD}}"
endpoints:
  - name: e
    protocol: redis
    redis: {connection: cache, command: PING}
transactions:
  - name: t
    steps: [{endpoint: e}]
`)
	env := func(key string) string {
		return map[string]string{
			"PG_HOST": "db", "PG_PASSWORD": "secret", "PG_SCHEMA": "public",
			"REDIS_ADDR": "cache:6379", "REDIS_USER": "u", "REDIS_PASSWORD": "p",
		}[key]
	}
	conns, err := scn.ResolveConnections(env)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if pg := conns["pg"]; pg.Postgres == nil || pg.Postgres.Host != "db" || pg.Postgres.Params["search_path"] != "public" {
		t.Fatalf("postgres = %+v", pg)
	}
	if cache := conns["cache"]; cache.Redis == nil || cache.Redis.Addr != "cache:6379" || cache.Redis.Username != "u" || cache.Redis.Password != "p" {
		t.Fatalf("redis = %+v", cache)
	}
	paramsFail := &Scenario{Connections: []*ConnectionDef{{
		Name: "p", Kind: exec.ProtocolPostgres,
		Postgres: &PostgresConnectionDef{
			Host: mustTemplate(t, "h"), User: mustTemplate(t, "u"), Password: mustTemplate(t, "p"), Database: mustTemplate(t, "d"),
			Params: map[string]*Template{"bad": mustTemplate(t, "{{env.MISSING}}")},
		},
	}}}
	if _, err := paramsFail.ResolveConnections(nil); err == nil {
		t.Fatal("params render error accepted")
	}
	addrFail := &Scenario{Connections: []*ConnectionDef{{
		Name: "r", Kind: exec.ProtocolRedis,
		Redis: &RedisConnectionDef{Addr: mustTemplate(t, "{{env.MISSING}}")},
	}}}
	if _, err := addrFail.ResolveConnections(nil); err == nil {
		t.Fatal("addr render error accepted")
	}
}
