# Crestload HTTP API (v1)

Base URL: `/api/v1`. All JSON unless noted. Error shape:

Crestload naming: report environment metadata uses `crestload_version`, and `/metrics`
uses the `crestload_*` prefix. See [migration notes](operations.md#crestload-名称迁移)
when upgrading external consumers.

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
| GET | /runs?limit=50&offset=0&status=&q= | `{"items":[RunSummary...],"total":N}`；limit 1–200；status 精确匹配运行状态；q 对 run_id/name/script_name 做不区分大小写子串匹配；total 为筛选后总数 |
| POST | /runs | RunConfig -> Snapshot (202); 409 if active |
| GET | /runs/active | Snapshot or `null` |
| GET | /runs/{id}?series=600 | Snapshot; series limited to last N points |
| GET | /runs/{id}/stream | SSE |
| POST | /runs/{id}/stop | `{"ok":true}` |
| POST | /runs/{id}/abort | `{"ok":true}` |
| GET | /runs/{id}/report | Report |
| GET | /runs/{id}/report.html | 自包含 HTML 报告（text/html） |
| GET | /runs/{id}/export.zip | application/zip（report.json/html/junit + requests/transactions/series/errors/thresholds/status_codes/timing CSV） |
| GET | /runs/export.zip?ids=a,b | 批量导出（最多 100 个 run），每个 run 在 zip 内以 `<run_id>/` 目录存放与单 run 导出相同的条目；空 ids 400，未知 run 404 |
| DELETE | /runs/{id} | `{"ok":true}` |

RunConfig fields (JSON): script_id, name, base_url, ws_base_url, users, spawn_rate,
duration_seconds, think_time_ms{min_ms,max_ms}, http{timeout_ms,
connect_timeout_ms,max_conns_per_host,follow_redirects,http2,
tls_insecure_skip_verify,headers}, variables, seed, health, thresholds[],
profile{executor,stages[{target,duration_seconds}],graceful_stop_seconds,pre_allocated_vus},
warmup_seconds, http.disable_timing, http.disable_compression, http.proxy_url,
http.ca_file, http.cert_file, http.key_file, http.dns_ttl_ms, http.host_header,
base_urls[{url,weight}], target_metrics{url,interval_seconds,timeout_ms,headers,queries[]}.
报告新增 `target_metrics{samples[],summary[],errors,last_error}`（可选字段，旧客户端可忽略）。

The profile selects the load model; when omitted the legacy users/spawn_rate/
duration shorthand maps to an equivalent ramping-vus profile (see
[负载模型](load-model.md)).

Threshold fields: scope (""|request|transaction|group|custom), name, stat,
op (lt|lte|gt|gte), value, abort_on_fail, delay_abort_eval_seconds. See
[阈值与 CI 门禁](thresholds.md).

Snapshot/Report fields: see internal/model/types.go. Reports add
`environment` and `script_content`. Recent diagnostic sections (all optional,
absent on older reports): `scheduled_iterations`, `dropped_iterations`,
`iteration_lag{p99_ms,max_ms,count}`, `status_codes[{code,count}]`,
`latency.breakdown{dns,connect,tls,ttfb,transfer}`, `validity{ok,reasons[]}`,
`steady{from_seconds,points,qps,tps,p95_request_ms,target_errors,generator_errors}`,
`thresholds[]`, `threshold_aborted`.

### Report schema

Reports carry `schema_version` (`model.ReportSchemaVersion`, currently 2).
Every field added since v1 is optional: readers must accept older documents and
must not assume new fields exist. v1 reports have no `thresholds`/`validity`/
`capacity`/`status_codes`; clients render them as absent, not as zero values.
Writers may add fields but never rename or repurpose an existing one.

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

event: threshold
data: {"type":"threshold","run_id":"...","thresholds":[{"stat":"qps","actual":12,"passed":false,...}],"message":"threshold failed: qps"}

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
  `#/scripts`, `#/scripts/new`, `#/scripts/{id}`, `#/runs/{id}`, `#/history`, `#/host`,
  `#/report/{id}`, `#/compare/{a}/{b}`. `#/{section}/new` 由 `#/{section}/{id}` 路由解析（`id='new'`）。
- No external CDN/resources; everything is embedded.


## Metrics

`GET /metrics`（根路径，非 /api）输出 Prometheus 文本格式；指标与标签见
[可观测性输出](observability.md)。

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
