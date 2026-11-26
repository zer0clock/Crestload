# gostress HTTP API (v1)

Base URL: `/api/v1⟧. All JSON unless noted. Error shape:

```json
{"error":{"code":"run_active","message":"a run is already active"}}
```

## System

| method | path | response |
|---|---|---|
| GET | /about | `{"version","commit","build_date","go_version","ui_version"}⟧ |
| GET | /system | `{"hostname","os","arch","cpus","memory_mb","go_version","limits":{},"defaults":RunConfig,"active":Snapshot|null,"max_script_bytes"}⟧ |
| GET | /healthz | `{"ok":true}⟧ |

## Scripts

| method | path | body / response |
|---|---|---|
| GET | /scripts | `{"items":[ScriptMeta...],"total":N}⟧ |
| POST | /scripts | body `{name,type,content}⟧ -> Script (201) |
| GET | /scripts/{id} | Script |
| PUT | /scripts/{id} | body `{name,type,content}⟧ -> Script |
| DELETE | /scripts/{id} | `{"ok":true}⟧ |
| POST | /scripts/validate | body `{type,content}⟧ -> ValidationResult |

Types come from `internal/model/types.go⟧:
- Script: id,name,type,content,hash,size,created_at,updated_at
- ScriptMeta: same without content
- ValidationResult: valid,type,errors[{line,column,message}],warnings,summary{flows,tasks,requests,transactions}

## Runs

| method | path | body / response |
|---|---|---|
| GET | /runs?limit=50&offset=0 | `{"items":[RunSummary...],"total":N}⟧ |
| POST | /runs | RunConfig -> Snapshot (202); 409 if active |
| GET | /runs/active | Snapshot or `null⟧ |
| GET | /runs/{id}?series=600 | Snapshot; series limited to last N points |
| GET | /runs/{id}/stream | SSE |
| POST | /runs/{id}/stop | `{"ok":true}⟧ |
| POST | /runs/{id}/abort | `{"ok":true}⟧ |
| GET | /runs/{id}/report | Report |
| GET | /runs/{id}/export.zip | application/zip |
| DELETE | /runs/{id} | `{"ok":true}⟧ |

RunConfig fields (JSON): script_id, name, base_url, users, spawn_rate,
duration_seconds, think_time_ms{min_ms,max_ms}, http{timeout_ms,
connect_timeout_ms,max_conns_per_host,follow_redirects,http2,
tls_insecure_skip_verify,headers}, variables, seed, health.

Snapshot/Report fields: see internal/model/types.go. Reports add
`environment⟧ and `script_content⟧.

## SSE

`GET /api/v1/runs/{id}/stream⟧ emits:

```
event: snapshot
id: 42
data: {Snapshot JSON}

event: state
data: {"status":"completed"}

event: warning
data: {"level":"warn","code":"generator_limited","message":"..."}

event: done
data: {"run_id":"...","status":"completed"}

: ping
```

The snapshot event is emitted once per second and also immediately after
subscription. Slow consumers may miss intermediate snapshots; the client
reconnects and fetches `GET /runs/{id}?series=600⟧.

## Static UI

- `GET /⟧ and any non-/api path serve `web/static/index.html⟧.
- Hash routing in the frontend: `#/⟧, `#/scripts⟧, `#/scripts/{id}⟧,
  `#/runs/{id}⟧, `#/history⟧, `#/report/{id}⟧.
- No external CDN/resources; everything is embedded.
