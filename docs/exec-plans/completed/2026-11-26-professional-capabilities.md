# 专业化能力演进（L1.5 → L2）

- **状态**：✅ 已完成（2026-11-27 全量门禁与 E2E 通过，归档）
- **Owner**：crestload maintainers
- **创建**：2026-11-26
- **依据**：docs/PRODUCT_SENSE.md、ARCHITECTURE.md、tech-debt-tracker.md；竞品分析见对话记录/外部文档

## 目标

把 crestload 从“可信的生成器”升级为“能定论、能进门禁、能复核”的专业单机压测工具：

1. 阈值门禁 + 退出码 `0/99/108` + JUnit/JSON/自包含 HTML，可在 CI 当门禁。
2. 负载模型：`stages`、graceful stop、`constant-arrival-rate`/`ramping-arrival-rate`、`dropped_iterations`；旧配置行为等价。
3. 口径：p99.9、DNS/连接/TLS/TTFB 四段分解、状态码分布、warm-up 稳态窗口、`validity`、SLO 容量点。
4. 原始样本 `--out jsonl`、`GET /metrics` Prometheus、ZIP 导出扩充。
5. 数据参数化（CSV/inline，四种模式）、group 聚合、自定义指标、run 级 setup/teardown。
6. 全程通过仓库门禁：Go/前端 100% 覆盖、文件行数、分层、文档。

## 非目标

- 分布式/多地域、鉴权/RBAC/多租户、托管云、浏览器真实渲染、混沌注入、生产流量回放、JS/Python 兼容、历史趋势库。
- 不改变既有口径：QPS=success+target_error；generator_error 不计目标吞吐；单活动 run。

## 硬约束

- 生产 .go ≤500 非空行，测试 ≤300；grandfathered 只减不增（M0 已重构 `internal/control/manager.go` 570→464、`internal/metrics/collector.go` 780→388）。
- 新包必须同步登记 `.harness.json` layers/packageRules 与 ARCHITECTURE.md。
- JSON 只增量；`model.ReportSchemaVersion=2`，v1 报告必须仍可解析（已有单测）。

## 切片与状态

| 里程碑 | 内容 | 工作量 | 状态 |
|---|---|---|---|
| M0 | 地基重构（文件拆分）+ 报告 schema v2 + 计划落库 | 3–5d | ✅ |
| M1 | 阈值门禁：`internal/threshold`、scenario `thresholds`、control abort、CLI 退出码、JUnit、UI | 6–9d | ✅（UI 门禁编辑器已完成） |
| M2 | 负载模型 v3：profile、closed/open 调度、dropped、graceful | 10–14d | ✅（UI 编辑器已完成） |
| M3 | 口径与有效性：p999、四段分解、状态码、warm-up、validity | 8–12d | ✅（报告 UI 展示已完成） |
| M4 | 报告/对比/输出：HTML、capacity、compare、raw ring、/metrics | 10–14d | ✅（报告页洞察卡片与 history 对比入口已完成） |
| M5 | 数据与编排：datasets、group、自定义指标、setup/teardown、summary 钩子 | 12–16d | ✅（场景构建器 datasets 编辑未纳入，记录为 TD-017） |
| M6 | 网络保真：gzip、proxy、CA/mTLS、TLS 复用、DNS、多 base_url | 6–9d | ✅ |
| M7 | 导入与调试：HAR/OpenAPI/cURL、`--print-plan`、`--iterations` | 8–12d | ✅ |
| M8 | 协议扩展：gRPC 优先，随后 PostgreSQL/Redis/MQTT/RocketMQ | 10–14d + | ✅ |
| M9 | 目标端观测：Prometheus 目标指标 + 归因 | 6–9d | ✅ |

顺序：M0 → M1 → M2 → M3 → M4 → M5 → M7；M6 可并行；M8 按需求插入。

## M1 代号级设计（下一个切片）

- 模型：`Threshold{Scope,Name,Stat,Op,Value,AbortOnFail,DelayAbortEvalSeconds}`、`ThresholdResult`。
- 新包 `internal/threshold`：`Parse`（YAML/CLI 白名单）、`Evaluate(snap, list)`（找不到指标 → 失败并给出 reason）。
- 场景 v1/v2 顶层 `thresholds:`；`control.Runtime` 增加 `Thresholds()`。
- control：tick 上仅评估 `AbortOnFail`（超过 delay 才生效）；finish 全量评估写入报告；SSE `threshold` 事件。
- CLI：`--threshold`、`--env`、`--var`、`--json`、`--report-junit`；退出码 99/108。
  先把 `cmd/crestload/main.go` 的 `exitOnErr`/`printUsage` 抽到新文件（该文件 grandfather 上限 70 行），再扩展退出码。
- UI：`threshold-model.js` 纯函数 + 首页门禁编辑 + 报告阈值卡片。

## 验收（每个切片）

```powershell
go test ./...
go test -race ./...
go vet ./... ; gofmt -l cmd internal examples
powershell -File scripts/check.ps1
node scripts/harness/check-all.mjs
```

新增/修改代码 100% 覆盖；旧报告/旧脚本/旧 API 客户端继续可解析。

## 风险

| 风险 | 缓解 |
|---|---|
| 引擎调度重写回归 | legacy 等价映射 + 等价测试 + 基准回退 <5% |
| 无锁 raw ring 正确性 | 序列号 + `-race` + 溢出计数 |
| 文件行数预算 | 每切片先设计文件划分，超限即拆 |
| UI 100% 覆盖成本 | 纯函数模块化，页面薄渲染 |
| gRPC 依赖体积 | 先做体积/内存基准再决定是否默认编入 |

## 文档影响

新增：load-model、thresholds、datasets、reporting、observability、importing、product-specs；目标端指标并入 metrics.md。
更新：README、ARCHITECTURE、docs/api.md、scenarios.md、protocols.md、metrics.md、operations.md、SECURITY.md、RELIABILITY.md、PRODUCT_SENSE.md、QUALITY_SCORE.md、acceptance.md、benchmarks.md、product-specs/index.md、tech-debt-tracker.md。

## 交付审计（2026-11-27）

| 门禁 | 结果 |
|---|---|
| `go test ./...` | 23 个包 ok，0 FAIL |
| `go test -race ./...` | 23 个包 ok，0 数据竞争（MinGW/CGO） |
| `go vet ./...` + `gofmt -l cmd internal examples` | vet ok / gofmt clean |
| `scripts/check.ps1` | 全部通过（test/race/build/交叉构建） |
| `node scripts/harness/check-all.mjs` | 7 组检查全部 PASS（Go 100%、UI 26 文件四维 100%） |
| `scripts/e2e.ps1` | E2E PASS（阈值/开环/dataset/hooks/import/目标指标/report/compare/ZIP） |

UI：阈值编辑器、负载模型/阶段表编辑器、报告洞察卡片（有效性/稳态/容量/目标指标/状态码/分组）、历史对比页与入口。

遗留债务：[tech-debt-tracker](../tech-debt-tracker.md) TD-014..TD-019（真实外部服务集成、MQTT QoS2、RocketMQ 消费模型、
场景构建器 datasets 编辑、服务端 compare API、UI 测试串行化）。
