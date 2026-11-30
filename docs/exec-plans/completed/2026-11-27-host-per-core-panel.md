# 压测机页面：每核 CPU 使用率面板

- 日期：2026-11-27
- 状态：completed（2026-11-27 验证通过）
- 关联：[v1.1 契约](../../v1.1-contract.md)、[前端架构](../../FRONTEND.md)、[UI 设计](../../ui-design.md)、[压测机监控](../../operations.md)

## 目标

1. `#/host` 压测机页面新增「CPU 核心」卡片，逐逻辑核展示当前使用率（0..1 契约值换算为 %）。
2. 数据复用现有链路，不新增 API：初始 `GET /api/v1/host` 的 `current.cpu.per_core`，实时更新走 `/api/v1/host/stream` 的 `event: host → current.cpu.per_core`。
3. 每核展示：核心编号、使用率、条形水位、本次打开页面后的峰值标记；按 85% / 95% 与现有 gauge 阈值一致着色。
4. 汇总一行：最忙核心、平均使用率、≥95% 的核心数（饱和核心）。
5. 每核数据缺失（首样本预热、平台不支持、旧 payload）时显示明确空态，不伪装 0%，页面其他区域不受影响。

## 范围

- `web/static/js/pages/host.js`：卡片结构、每核渲染、峰值状态、空态与汇总。
- `web/static/app.css`：`.core-grid`/`.core-tile` 等样式，沿用现有设计令牌与响应式断点。
- `web/test/pages/host.test.js`：初始渲染、实时更新、阈值着色、峰值、缺失/异常数据、节点被移除的容错。
- 文档：本计划、`docs/FRONTEND.md`、`docs/ui-design.md`、`docs/acceptance.md`（U3 验收描述）、`docs/operations.md`（补充每核展示说明）。

## 非目标

- 不改 Go 后端、`SystemPoint`、报告 schema 与 `/api/v1/host` 契约：每核数据已由 hostmon 采集并经 `current` 下发。
- 不新增每核历史曲线/持久化；900 点 `SystemPoint` 保持紧凑标量，避免报告与 SSE 每帧膨胀。
- 不在运行页/报告页新增每核视图；运行期间 `#/host` 展示的是同一 hostmon 快照。
- 不改主机健康阈值：CPU 仍只告警、不参与 critical（避免改变 `generator_limited` 语义）。

## 切片

| # | 切片 | 验证 |
|---|---|---|
| 1 | 先写 UI 用例：每核卡片存在、数值/宽度/阈值 class/汇总/峰值、空态与容错 | 定向跑 `host.test.js` 先红 |
| 2 | 实现 host.js 每核渲染与峰值 | 定向用例转绿 |
| 3 | 补 CSS，检查 1024/390 布局不横向溢出 | 浏览器/截图或 jsdom 结构断言 |
| 4 | 文档同步、全量 UI 覆盖率与 harness 门禁 | `node web/test/check-coverage.mjs` 100%、`node scripts/harness/check-all.mjs` |

## 验收

- `web/test/pages/host.test.js` 全绿，新增用例覆盖每个分支（空态、非有限值、节点移除、核心数变化）。
- `node web/test/check-coverage.mjs`：所有 JS 文件 lines/branches/functions/statements 100%，无新增例外。
- `pnpm test:web` / `node --test --test-force-exit "web/test/**/*.test.js"` 全绿。
- `node scripts/harness/check-all.mjs` 通过（Go 侧零改动，仍跑全套）。
- 真实 `#/host` 页面（8089）可见每核卡片、SSE 每秒刷新、无 console error；1024/390 无横向溢出。

## 风险

| 风险 | 缓解 |
|---|---|
| 核心数很多（≥64）时卡片过高/渲染慢 | 网格 auto-fill + 卡片内最大高度滚动；只用文本/条形，不引入画布 |
| 每核值缺失时误显示 0% | `per_core` 为空即空态；非有限值显示 N/A 且不参与汇总 |
| 峰值状态在窗口切换/断线时混淆 | 明确标注「本次打开页面后」；核心数变化时重置峰值 |
| UI 100% 覆盖率门禁 | 新增分支逐条写断言；不登记例外 |

## 文档影响

- 新增本计划并更新 active/README；更新 `docs/FRONTEND.md`（host 页内容）、`docs/ui-design.md`（页面清单）、`docs/acceptance.md`（U3）、`docs/operations.md`（每核说明）。
- 完成后把本计划移入 `docs/exec-plans/completed/` 并更新两个 README。

## 验证结果

| 命令/检查 | 结果 |
|---|---|
| `node --test --test-force-exit web/test/pages/host.test.js` | 25/25 pass，exit 0（新增 4 条每核用例） |
| `node web/test/check-coverage.mjs` | 403/403 pass；26 个 JS 文件 lines/branches/functions/statements 均 100%，零例外 |
| `node scripts/harness/check-all.mjs` | 7/7 组 PASS（前两次仅因既有 `TestHostRecordsTLSPhase` 负载敏感 flake 失败，隔离 `-count=5` 5/5、空载复跑通过；已记入 TD-020） |
| `powershell -NoProfile -File scripts/check.ps1` | gofmt/vet/test/race/build/linux 交叉构建全部通过 |
| 真实 API + CDP | 8089 实例重建重启后 `/api/v1/host` 的 `current.cpu.per_core` 为 8 项；#/host 渲染 8 个核心 tile、汇总与峰值；SSE 每秒刷新 |
| 响应式/控制台 | 1600/1024/390 视口 `scrollWidth` 1585/1009/375 ≤ `innerWidth`，无横向溢出；刷新后 console error 0 |
| 截图 | [1600](../../screenshots/2026-11-27-per-core/host-per-core-1600.png)、[1024](../../screenshots/2026-11-27-per-core/host-per-core-1024.png)、[390](../../screenshots/2026-11-27-per-core/host-per-core-390-detail.png) |

遗留：每核只有实时快照，无历史/报告回看，已登记 TD-027。
