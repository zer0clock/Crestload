# 修复取消事务计成功与 current 部分秒两个指标缺陷

## 背景

[四工具 10,000 VU 正式对比](../../reports/2026-12-01-four-tool-10k-campaign.md) 在当前镜像 `0e4f1f1` 上复现了两处逻辑问题：

1. **取消的 WS 事务计为成功**：单用户负对照得到 `requests=[]`、`transactions=[('ws-only',1,1)]`；
   正式轮 `ws-echo`/`ws-fixed` 成功事务合计比端点请求多 1,835 笔。
2. **current 速率把收尾部分秒当整秒**：收尾时控制层额外 `Tick` 一次，产生与上一秒同 `t` 的部分秒点；
   `buildRate` 等权平均最近 10 个点，正式轮 current QPS 8,072 vs 完整秒复算 10,348（−22%）。

对应债务：TD-046、TD-045。

## 设计

### A. 取消的事务不落账

- 保留协议层现状：父上下文取消时跳过请求计数（未完成的请求本来就不该计数）。
- [host.go](../../../internal/engine/host.go) `EndTransaction`：父上下文 `ctx.Err() != nil` 时不记录事务、
  不写 raw 事务、不计分组事务，但**始终清空 `h.tx`**，保证下一次 `BeginTransaction` 不会报嵌套。
- 正常完成、正常超时（`ctx.Err() == nil`）路径不变。
- 回归用例（`internal/engine`）：
  - 取消的 `EndTransaction` 不产生事务记录，且随后可以开始新事务；
  - 未取消的 `EndTransaction` 仍记录一笔；
  - 无打开事务时 `EndTransaction` 为 no-op。

### B. current 只统计完整秒

- `model.SeriesPoint` 增加 `Partial bool`（`json:"partial,omitempty"`，增量字段）。
- `metrics.Collector`：`Tick` 与新增 `TickFinal` 共用内部 `tick(now, gen, final)`；
  `TickFinal` 把点标记为 `Partial`。
- `buildRate`：只取最近 N 个非 `Partial` 点做 current 平均；尾段请求仍计入 totals 与 series。
- [deps.go](../../../internal/control/deps.go) `Collector` 接口增加 `TickFinal`；
  [manager.go](../../../internal/control/manager.go) `finish` 改调 `TickFinal`。
- 回归用例：
  - `buildRate` 在 10 个完整秒 + 1 个部分秒时等于完整秒均值；
  - `TickFinal` 返回 `Partial=true` 且不影响 current；
  - `Manager.finish` 走 `TickFinal`（fake collector 计数）。

## 验收（2026-12-01 完成）

- `go test ./...`、`go test -race ./...`（CGO_ENABLED=1 + 仓库 w64devkit gcc）、`go vet ./...`、
  `gofmt -l` 通过；
- `scripts/check.ps1`（gofmt/vet/test/race/build/cross build）通过；
- `node scripts/harness/check-all.mjs` 7/7 通过（dependencies/sizes/logging/naming/docs/coverage/ui）；
- 改动文件覆盖率 100%；
- 文档：`docs/metrics.md` 写明 `partial` 语义与 current 只取完整秒；TD-045/TD-046 标记 resolved；
- 负对照复跑（同一 YAML：单个 ws-echo 步骤等待不存在的正文，3 秒后取消）：
  - 本机 `dist\crestload.exe`：`qps.total=0`、`tps.total=0`、`requests=0`、`transactions=0`，
    series 尾点 `t=5 partial=true`（修复前为 `tps.total=1`、`transactions=1`）；
  - 压测机容器：用修复后的二进制重建 `crestload:dev`（旧镜像保留为
    `crestload:rollback-0e4f1f1-pre-fix`），容器 healthy、`/api/v1/healthz` 200；
    容器内负对照同样得到 `tps.total=0`、`transactions=0`、series 尾点 `partial=true`。
