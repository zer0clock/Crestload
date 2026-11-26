# gostress HTTP API (v1)

Base URL: `/api/v1`. All JSON unless noted. Error shape:

```json
{"error":{"code":"run_active","message":"a run is already active"}}
```

## System

| method | path | response |
|---|---|---|
| GET | /about | `{"version","commit","build_date","go_version","ui_version"}` |
| GET | /system | `{"hostname","os","arch","cpus","memory_mb","go_version","limits":{},"defaults":RunConfig,"active":Snapshot|null,"max_script_bytes"}` |
| GET | /healthz | `{"ok":true}` |

## Scripts

| method | path | body / response |
|---|---|---|
| GET | /scripts | `{"items":[ScriptMeta...],"total":N}` |
| POST | /scripts | body `{name,type,content}` -> Script (201) |
| GET | /scripts/{id} | Script |
| PUT | /scripts/{id} | body `{name,type,content}` -> Script |
| DELETE | /scripts/{id} | `{"ok":true}` |
| POST | /scripts/validate | body `{type,content}` -> ValidationResult |

Types come from `internal/model/types.go`:
- Script: id,name,type,content,hash,size,created_at,updated_at
- ScriptMeta: same without content
- ValidationResult: valid,type,errors[{line,column,message}],warnings,
  summary{flows,tasks,requests,transactions,connections,endpoints}（后两个为增量字段，旧客户端可忽略）

## Runs

| method | path | body / response |
|---|---|---|
| GET | /runs?limit=50&offset=0 | `{"items":[RunSummary...],"total":N}` |
| POST | /runs | RunConfig -> Snapshot (202); 409 if active |
| GET | /runs/active | Snapshot or `null` |
| GET | /runs/{id}?series=600 | Snapshot; series limited to last N points |
| GET | /runs/{id}/stream | SSE |
| POST | /runs/{id}/stop | `{"ok":true}` |
| POST | /runs/{id}/abort | `{"ok":true}` |
| GET | /runs/{id}/report | Report |
| GET | /runs/{id}/export.zip | application/zip |
| DELETE | /runs/{id} | `{"ok":true}` |

RunConfig fields (JSON): script_id, name, base_url, users, spawn_rate,
duration_seconds, think_time_ms{min_ms,max_ms}, http{timeout_ms,
connect_timeout_ms,max_conns_per_host,follow_redirects,http2,
tls_insecure_skip_verify,headers}, variables, seed, health.

Snapshot/Report fields: see internal/model/types.go. Reports add
`environment` and `script_content`.

## SSE

`GET /api/v1/runs/{id}/stream` emits:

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
reconnects and fetches `GET /runs/{id}?series=600`.

## Static UI

- `GET /` and any non-/api path serve `web/static/index.html`.
- Hash routing in the frontend: `#/`, `#/scenario`, `#/scenario/new`, `#/scenario/{id}`,
  `#/scripts`, `#/scripts/{id}`, `#/runs/{id}`, `#/history`, `#/report/{id}`.
- No external CDN/resources; everything is embedded.


## Host monitoring (v1.1)

| method | path | response |
|---|---|---|
| GET | /host?window=300 | HostSnapshot: current SystemSnapshot + series SystemPoint[] + environment |
| GET | /host/stream | SSE event: host, data {current, point}; 1Hz, 15s heartbeat |

SystemSnapshot/SystemPoint fields are defined in internal/model/system.go. Units:
percent 0..1, memory MB, IO MB/s, host series t is Unix seconds. A metric set
that is unavailable on the current OS has available=false and is rendered as N/A.

Example:

~~~json
{
  "current": {
    "sampled_at": "2026-11-26T...",
    "health": "ok",
    "cpu": {"total": 0.32, "per_core": [0.31, 0.33], "iowait": 0.01, "available": true},
    "memory": {"total_mb": 17098, "used_mb": 8200, "available_mb": 8898, "used_percent": 0.48, "available": true},
    "data_disk": {"mount": "C:", "fs": "NTFS", "total_mb": 476837, "used_mb": 290000, "free_mb": 186837, "used_percent": 0.61},
    "disk_io": {"available": true, "read_mbps": 1.2, "write_mbps": 0.4, "read_iops": 50, "write_iops": 12},
    "net_io": {"available": true, "recv_mbps": 0.1, "send_mbps": 0.2, "recv_pps": 100, "send_pps": 80},
    "process": {"rss_mb": 210, "heap_mb": 80, "goroutines": 500}
  },
  "series": [{"t":1764130000,"system_cpu":0.32,"memory_used_percent":0.48}],
  "interval_seconds": 1,
  "window_seconds": 300,
  "environment": {"hostname": "...", "cpu_model": "...", "memory_total_mb": 17098}
}
~~~

window is clamped to 30..900 seconds. First sample has CPU/IO available=false
(warming up); clients should render "预热中" rather than zero as a real value.

## Realtime point event (v1.1)

GET /runs/{id}/stream also emits, once per second:

~~~text
event: point
id: 43
data: {"t":12,"qps":1200.5,"tps":400.2,...,"system":{"system_cpu":0.4,...}}
~~~

The snapshot event still carries aggregate cards/tables; point events let the
live charts append 1Hz samples without waiting for the 5s series fallback.
On reconnect, clients should GET /runs/{id}?series=600 to backfill, then resume
point events. Old reports have no series[].system; clients must render a
"旧版本无压测机数据" placeholder instead of failing.
