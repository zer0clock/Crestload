# 阈值与 CI 门禁

阈值（threshold）是压测结果的可执行断言：运行结束后逐条求值，任意一条失败即让
`crestload run` 以非零退出码结束，可用于 CI 门禁。实现包：`internal/threshold`
（求值）、`internal/model`（类型与校验）、`internal/report`（JUnit 输出）。

## 定义位置

阈值可以写在场景顶层（随脚本版本化），也可以写在运行配置 `RunConfig.thresholds`
（Web UI / API），或在 CLI 用 `--threshold` 追加全局阈值。三者按
“场景阈值 → 运行配置阈值 → CLI 阈值”顺序合并，不做去重。

```yaml
version: 1
thresholds:
  - {stat: qps, gte: 1000}
  - {stat: failure_rate, lte: 0.01}
  - {scope: request, name: "GET /login", stat: p95, lt: 200}
  - {scope: transaction, name: "checkout", stat: p99, lt: 500, abort_on_fail: true, delay_abort_eval: 10s}
```

## 字段

| 字段 | 必填 | 说明 |
|---|---|---|
| `scope` | 否 | 省略为全局指标；`request`/`transaction` 按指标名匹配；`group`/`custom` 预留给后续版本（当前求值返回 `no data`） |
| `name` | scope 非空时必填 | 指标名，即请求/事务的名字（≤200 字符） |
| `stat` | 是 | 全局：`qps` `qps_success` `tps` `tps_success` `failure_rate` `dropped_iterations` `latency_request_p50/p95/p99` `latency_transaction_p50/p95/p99`；scoped：`p50` `p90` `p95` `p99` `p999` `avg` `max` `count` `rate` |
| `op` + `value` | 与比较器二选一 | `lt`/`lte`/`gt`/`gte` |
| `lt` / `lte` / `gt` / `gte` | 与 op+value 二选一 | 只允许一个比较器；`lt: 200` 等价 `op: lt, value: 200` |
| `abort_on_fail` | 否 | 运行中失败即优雅停止，报告标记 `threshold_aborted` |
| `delay_abort_eval` | 否 | abort 生效前的观察期，必须是整数秒（0–3600） |

限制：每次运行最多 50 条阈值；`value` 必须是有限数。

CLI 只支持全局简写（scoped 阈值请写进场景或 API 配置）：

```powershell
crestload run -f examples/shop.yaml --threshold "qps>=1000" --threshold "failure_rate<=0.01"
```

## 求值时机与统计口径

- **热路径零开销**：每请求不判断阈值；只在 control 的 1s tick 上评估
  `abort_on_fail` 条目，运行结束时对全部条目求值一次。
- 全局 `qps`/`tps` 用整次运行的 Avg（`(success+target_error)/elapsed`），与
  [指标口径](metrics.md) 一致；scoped `rate` 用该指标的运行期平均速率。
- 分母/样本不足时按实际数据求值；指标不存在（名字写错、无流量）视为失败，
  `reason` 为 `no data for metric ...`。
- 失败不会影响 QPS/TPS 统计，只影响门禁结论。

## 退出码

| 码 | 含义 |
|---|---|
| 0 | 运行完成且所有阈值通过 |
| 1 | 运行/IO 错误，或运行状态为 failed |
| 2 | 用法错误 |
| 99 | 有阈值失败（k6 兼容） |
| 108 | 阈值触发 `abort_on_fail` 提前停止（k6 兼容） |

`abort_on_fail` 提前停止的运行状态仍为 `completed`，但报告带
`threshold_aborted: true`、`quality.notes` 记录中止原因，退出码为 108。

## 报告与 CI 集成

报告 JSON 的 `thresholds[]` 每项包含定义、实际值、是否通过、失败原因与求值时间：

```json
{
  "scope": "request", "name": "GET /login", "stat": "p95", "op": "lt", "value": 200,
  "actual": 183.2, "passed": true, "evaluated_at": "2026-11-26T22:50:00Z"
}
```

`--report-junit PATH` 写出 JUnit XML（一个 `run.completed` 用例 + 每条阈值一个
用例），`--json` 把最终报告输出到 stdout（此时 stdout 只有 JSON，适合管道）。
ZIP 导出包含 `thresholds.csv` 与 `report.junit.xml`。

GitHub Actions 示例：

```yaml
- run: crestload run -f perf/shop.yaml --base-url "$TARGET" --duration 60s --threshold "qps>=800" --report-junit junit.xml
- uses: mikepenz/action-junit-report@v4
  with: { report_paths: junit.xml }
```

## 与脚本的关系

YAML v1/v2 共用同一套 `thresholds` 顶层字段；Starlark 脚本不声明阈值，阈值通过
运行配置或 `--threshold` 提供。场景阈值随 `script_content` 存进报告，因此报告可以
完整复现门禁判定。
