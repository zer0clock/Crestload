# 报告、对比与容量

报告是运行结束后的固定资产。crestload 输出三种形态：JSON（机器/持久化）、自查 HTML
（人看/分享）、JUnit XML（CI 门禁）。另外提供 `compare` 子命令做基线回归。

实现：`internal/report`（纯格式化，不依赖运行状态）。

## 产物

| 产物 | 产生方式 | 内容 |
|---|---|---|
| `report.json` | 每次运行自动落盘；`--report` 另存 | 完整 `model.Report`（schema_version=2） |
| 自包含 HTML | `--report-html PATH`、`GET /api/v1/runs/{id}/report.html`、ZIP | 单文件，内联 CSS + 静态 SVG，无脚本、无外部资源 |
| JUnit XML | `--report-junit PATH`、ZIP | 每个阈值一个 testcase + `run.completed` |
| ZIP | `GET /api/v1/runs/{id}/export.zip` | report.json/html/junit + requests/transactions/series/errors/thresholds/status_codes/timing CSV |

HTML 内容顺序：结论（validity + 门禁）→ 关键指标卡 → 趋势 SVG（QPS/P95/错误）
→ 阈值表 → SLO 容量点 → 请求/事务/错误/状态码/延迟分解表 → 生成端 → 环境。
HTML 使用报告内的时间戳，同一份 report.json 渲染结果可复现。

## SLO 容量点

运行结束时，如果阈值里同时存在：

- `latency_request_p95`（`lt`/`lte`）作为延迟 SLO；
- `failure_rate`（`lt`/`lte`）作为错误 SLO；

则从 1s 序列里寻找连续 10 个桶都满足 SLO 的最大平均 QPS，写入 `capacity`：

```json
{"slo":{"p95_ms":100,"max_failure_rate":0.01,"window_seconds":10},
 "qps":842.5,"users":200,"sustained_seconds":10,"at_offset_seconds":30}
```

没有 SLO 时不臆造容量数字（字段省略）；有 SLO 但任何窗口都不达标时写 `reason`。
有 `warmup_seconds` 时从预热结束开始扫描。`p95_request_ms` 用的是每桶 P95 的平均，
是趋势口径；精确分位数仍看全量 HDR 的 `latency.request`。

## 基线对比

```powershell
crestload compare --base baseline.json --new new.json --max-regress-pct 10 --fail-on-regression
```

| 指标 | 退化判定 |
|---|---|
| qps / tps | 下降超过 `max-regress-pct` |
| p95 / p99 | 上升超过 `max-regress-pct` |
| failure_rate | 上升超过容忍度（含绝对下限 0.1%） |
| dropped_iterations | 上升超过容忍度 |

- 脚本 hash 不同时标 `SameScript=false` 并告警（数字不可直接比较）；
- 未使用 profile 时用户数不同也会告警；
- `--json` 输出机器可读结果；`--fail-on-regression` 时退化让进程退出 99，
  可直接串进 CI。

## 自定义产物（summary 钩子）

Starlark `add_summary(fn)` 返回 `{文件名: 内容}`，在报告生成后写入
`data/runs/<id>/artifacts/`，并出现在：

- 报告 `artifacts[]`（文件名列表）；
- `GET /runs/{id}/export.zip` 的 `artifacts/<name>` 条目。

限制：纯文件名（≤128）、最多 10 个、单文件 ≤1MiB；文件名不允许路径分隔符。
示例见 [Starlark 脚本 · 运行级钩子](scripts.md#15-运行级钩子-setup--teardown--summary)。

## 原始样本

调试与离线重算需要逐请求数据时用 `--out`：

```powershell
crestload run -f shop.yaml --out jsonl:dist/raw.jsonl --sample-rate 0.1
crestload run -f shop.yaml --out csv:dist/raw.csv
```

- 通过无锁环形缓冲从请求热路径写入，后台 goroutine 每 250ms 落盘；请求路径不编码 JSON、不加锁。
- 环形缓冲满或写文件失败时丢弃并禁用原始输出，不影响压测本身。
- 字段：`t`（UnixNano）、`kind`（request/transaction）、`name`、`outcome`、
  `elapsed_us`、`bytes_in/out`、`status`。
- `--sample-rate` 以 VU/迭代确定性哈希采样（同 seed 可复现）。
