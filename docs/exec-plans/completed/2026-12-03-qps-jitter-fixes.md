# QPS 抖动三处修复

## 目标

修复 2026-12-03 QPS 抖动诊断中确认的三处代码缺陷，并在服务器上把并发爬到 5000 VU 验证：

1. `--out jsonl/csv` 的 raw 采样从未接到引擎（`control.Deps.Raw` 是死字段），输出恒为空文件；对应测试断言恒为假。
2. TD-050：`Manager.runLoop` 先做健康采样、再把采样前取的时间戳交给 `Collector.Tick`，导致每秒桶的分子（计数交换时刻）与分母（时间戳）不在同一区间。
3. 报告/实时图仍绘制最后一次 `TickFinal` 的 partial 桶，运行结束处固定出现一个"掉到 0"的点。

## 范围

- `internal/control`：Raw 传递、Tick 时间戳取法。
- `cmd/crestload`：selftest 的 Tick 时间戳、raw 输出测试断言。
- `internal/metrics`：Tick 契约注释（不改算法）。
- `web/static/js/chart-data.js` 与 `web/test`：业务图表过滤 partial 桶。
- 文档：metrics、internal-contracts、tech-debt-tracker、本计划。

## 非目标

- 不改闭环/开放模型的调度算法与到达率实现。
- 不改 shed 门、5s 超时策略与错误分类（TD-043 另行评估）。
- 不重做 UI 图表或增加平滑曲线。

## 切片

1. **先写失败测试**
   - `internal/control`：`Deps.Raw` 的样本能到达 sink；可变健康采样延迟下，`Tick` 收到的时刻等于实际调用时刻。
   - `cmd/crestload`：jsonl 至少一行且可解析为 `engine.RawSample`。
   - `web/test`：partial 桶不进入业务图表行。
2. **实现**
   - `Manager.Start` 把 `m.deps.Raw` 传给 `engine.Config`。
   - `runLoop` 在健康采样之后取 `now` 再调用 `Tick`；`selftest` 同样处理首尾两次 Tick。
   - `runBusinessRows` 过滤 `partial === true`。
3. **文档**：更新 Tick 口径、关闭 TD-050、登记 raw/partial 修复。
4. **验证**：单测、race、vet、gofmt、`scripts/check.ps1`、`node scripts/harness/check-all.mjs`、E2E；服务器 5000 VU 爬坡。

## 验收

- 新测试在修复前失败、修复后通过，命令与退出码留档。
- `go test ./...`、`go test -race ./...`、`go vet`、gofmt、`scripts/check.ps1`、`node scripts/harness/check-all.mjs` 全部通过。
- 新增/修改代码 100% 单测覆盖，不降低阈值。
- 服务器 5000 VU 爬坡产出逐秒 QPS/p95/错误数据，并给出"抖动是否由代码造成"的结论。

## 风险

- 5000 VU 会打满服务器 16 线程（历史基准：生成端 10.4–13 核 + 靶机 2.2–4.7 核），可能触发靶机饱和；逐级爬坡并在探针异常时停止。
- Tick 时间戳改动会改变既有测试对 dt 的隐含假设；受控时钟下不受影响，需要跑全量回归。
- 服务器当前二进制无法从本机部署（Motty 无终端会话），5000 VU 验证使用远端现有构建，版本对应关系需在报告中注明。

## 文档影响

- `docs/metrics.md`：Tick 时间戳口径。
- `docs/internal-contracts.md`：Collector 契约注释。
- `docs/exec-plans/tech-debt-tracker.md`：TD-050 关闭，新增 raw 与 partial 条目。

## 完成记录

- 修复：`Manager.Start` 传 `Raw`；`runLoop`/`selftest` 在健康采样后取区间关闭时刻；`runBusinessRows` 过滤 partial 桶；`runState` 拆到 `internal/control/state.go` 以满足 500 行上限。
- 回归：三处新用例在修复前均失败、修复后通过（raw 无样本、时间戳滞后 151.0982 ms、partial 行数 3≠2）。
- 门禁：`scripts/check.ps1`（gofmt/vet/go test/go test -race/Windows+Linux 构建）通过；`node scripts/harness/check-all.mjs` 7/7 通过。
- Docker 部署（2026-12-04）：新二进制 sha256 `e4ff8291…311a9311`，重建 `crestload:dev`（旧镜像保留为 `crestload:prev`），容器 healthy，服务端 `/js/chart-data.js` 已含 partial 过滤。
- 10000 VU（Docker 服务 + 20 个回环分片）：33,153,765 请求、**0 错误**、平均 92,026 QPS，保持窗口 CV 3.8%，生成端 7.7–8.0 核，`generator_limited=false`、`validity.ok=true`；末桶 `partial=true`，`qps.current` 等于最近 10 个完整桶均值。
- 5000 VU：本地 5000 VU × 161 s，3,244,029 请求、0 错误、平均 20,125 QPS；服务器经 WiFi 5000 VU × 181 s，6,752,009 请求、102 次超时、平均 37,265 QPS，生成端仅 2.0–2.8 核。见[报告](../../reports/2026-12-03-qps-jitter-verification.md)。
- 遗留：TD-043（运行级退避暂停健康连接）、TD-048（TickFinal 把整秒尾桶标 partial）、TD-044（非复用 WS 未关闭）保持打开。
