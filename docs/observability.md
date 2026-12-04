# 可观测性输出（Prometheus / 原始样本）

crestload 自带 Web UI 与 SSE，但对已有 Prometheus/Grafana 体系的团队，需要标准抓取端点。
实现：`internal/api/metrics.go`。

## GET /metrics

- 文本格式 `text/plain; version=0.0.4`，根路径（非 /api），仅 GET/HEAD。
- 低基数：不按请求名展开；错误只输出前 10 个 class。
- 无活动运行（切换瞬间）时输出 `crestload_run_active 0`，另一轮开始时恢复。

指标：

| 指标 | 标签 | 说明 |
|---|---|---|
| `crestload_build_info` | version, go_version | 版本 |
| `crestload_run_active` | — | 0/1 |
| `crestload_run_info` | run_id, name, script | 当前运行 |
| `crestload_qps_current/avg/success_avg` | — | QPS 口径同文档 |
| `crestload_tps_current/avg` | — | 事务吞吐 |
| `crestload_failure_rate` | — | (target+generator)/total |
| `crestload_request_duration_seconds` | quantile=0.5/0.95/0.99 | HDR 分位 |
| `crestload_requests_total` / `crestload_transactions_total` | outcome | 三类 outcome 计数 |
| `crestload_users` | state=target/active/spawned/stopped | VU 人口 |
| `crestload_scheduled_iterations_total` / `crestload_dropped_iterations_total` | — | 开模型调度 |
| `crestload_generator_cpu_ratio` / `_gc_cpu_ratio` / `_sched_p99_seconds` / `_limited` | — | 生成端健康 |
| `crestload_errors_total` | side, class | 前 10 类错误 |
| `crestload_host_cpu_ratio` / `_memory_used_ratio` / `_disk_used_ratio` / `_disk_read_mbps` / `_disk_write_mbps` / `_net_recv_mbps` / `_net_send_mbps` | — | 压测机 |

用法：在 Prometheus 增加抓取 job 指向 `http://127.0.0.1:8089/metrics`（默认只监听本机；
远程需 `--allow-remote` 与反向代理/网络隔离，见 SECURITY.md）。

## 原始样本

`--out jsonl:PATH` / `--out csv:PATH` 输出逐请求样本，用于离线重算、导入 Excel 或与
服务端日志对齐。详见 [报告与对比](reporting.md#原始样本)。

## 与本地文件的关系

- 运行历史仍以 `data/runs/<id>/` 文件为准；Prometheus 只用于实时监控，不替代报告。
- 需要长期趋势时把 `/metrics` 抓进时序库，或用 `compare` 对报告做回归门禁。
