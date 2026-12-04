# Crestload 架构

最后核对：2026-12-04（命名迁移；分层不变） · Owner：Crestload maintainers

## 1. 系统概览

Crestload 是单机多协议压测工具：一个 Go 二进制同时提供 CLI（serve/run/validate/selftest）和
内嵌 Web UI。它用 YAML/Starlark 描述业务事务，支持 HTTP、WebSocket、MySQL、ClickHouse、Kafka、gRPC、PostgreSQL、Redis、MQTT、RocketMQ
十类接口，按 VU 模型对多个加权事务发压，分别统计 QPS 与 TPS，并在运行时监控 Crestload 进程与
整台压测机的资源，避免把压测机瓶颈误判为目标服务瓶颈。

## 2. 组件/分层图

~~~mermaid
flowchart TB
  UI["web/static 零构建 UI"] --> API["internal/api REST + SSE"]
  CLI["cmd/crestload CLI"] --> API
  CLI --> CONTROL["internal/control 运行编排"]
  API --> CONTROL
  API --> STORE["internal/store 脚本/报告持久化"]
  CONTROL --> ENGINE["internal/engine VU/HTTP 执行"]
  CONTROL --> STORE
  ENGINE --> EXEC["internal/exec 运行时边界"]
  ENGINE --> PROTO["internal/proto 协议驱动"]
  PROTO --> EXEC
  ENGINE --> SCENARIO["internal/scenario YAML IR"]
  RUNTIME["internal/runtime 编译适配"] --> ENGINE
  RUNTIME --> SCRIPT["internal/script Starlark"]
  RUNTIME --> SCENARIO
  METRICS["internal/metrics 采集/快照"] --> MODEL["internal/model 共享类型"]
  HEALTH["internal/health 进程健康"] --> PLATFORM["internal/platform OS 限制"]
  HOSTMON["internal/hostmon 整机监控"] --> PLATFORM
  CONTROL -.依赖注入.-> METRICS
  CONTROL -.依赖注入.-> HEALTH
  CONTROL -.依赖注入.-> HOSTMON
  IMPORTER["internal/importer 外部描述导入"] --> MODEL
  TARGET["internal/targetmetrics 目标端 Prometheus"] --> MODEL
  CONTROL -.采样.-> TARGET
  MODEL --> ALL["所有层可依赖 foundation"]
~~~

## 3. 域与职责

| 域 | 包 | 职责 |
|---|---|---|
| foundation | internal/model | 共享领域类型、JSON 契约、配置规范化与校验 |
| foundation | internal/importer | HAR/OpenAPI/cURL 转换为场景 YAML；纯转换，被 CLI 调用 |
| foundation | internal/targetmetrics | 目标端 Prometheus HTTP 查询与采样汇总；纯网络/数据逻辑 |
| foundation | internal/dataset | CSV 数据集加载、路径校验、游标模式；仅迭代路径调用 |
| foundation | internal/threshold | 阈值（门禁断言）解析与求值；只在 tick/finish 调用 |
| foundation | internal/report | 报告渲染：JUnit XML、自包含 HTML、SVG 趋势、容量/对比；纯格式化、无运行状态 |
| foundation | internal/exec | 场景运行时与执行引擎之间的 Host/HTTP 边界契约 |
| foundation | internal/platform | Windows/Unix 端口、句柄、RSS、进程 CPU 计数器、容器与内核参数探测 |
| foundation | internal/version | 版本与构建元数据 |
| execution | internal/scenario | YAML 场景解析、校验、模板、提取/断言、编译 |
| execution | internal/script | Starlark 运行时、任务/钩子、HTTP 内置函数 |
| execution | internal/runtime | 把存储脚本编译成 engine 可执行的 Runtime |
| execution | internal/engine | VU 调度（闭模型 stage 调节 / 开模型到达率）、事务记账、协议 Host 指标记录 |
| execution | internal/proto | WebSocket/MySQL/ClickHouse/Kafka/gRPC/PostgreSQL/Redis/MQTT/RocketMQ 驱动、run/VU 级连接资源 |
| telemetry | internal/metrics | 请求/事务计数、HDR 延迟、1s 序列、快照 |
| telemetry | internal/health | runtime/metrics 进程健康、阈值、预检 |
| telemetry | internal/hostmon | 整机 CPU/内存/磁盘/网络/IO 采样、主机健康、预检 |
| persistence | internal/store | data 目录下脚本与运行报告的文件持久化 |
| orchestration | internal/control | 单活动运行生命周期、注入 metrics/health/host、报告定稿 |
| interface | internal/api | REST + SSE + 内嵌静态资源 |
| interface | web | go:embed 静态前端资产 |
| interface | cmd/crestload | CLI 参数、组合根、信号处理 |
| fixture | examples/mockapi | 本地演示/压测目标 fixture |

## 4. 分层定义

| 层 | 说明 | 当前包 |
|---|---|---|
| foundation | 无业务编排；只能被其他层依赖 | model, exec, platform, version, dataset, threshold, report, importer, targetmetrics |
| execution | 发压与脚本执行；只依赖 foundation | scenario, script, runtime, engine, proto |
| telemetry | 指标与健康采集；只依赖 foundation | metrics, health, hostmon |
| persistence | 文件存储；只依赖 foundation | store |
| orchestration | 单运行生命周期；通过接口注入 execution/telemetry/persistence | control |
| interface | HTTP/CLI/embed；调用 orchestration 与 persistence | api, web, cmd/crestload |
| fixture | 本地演示目标，不进入生产依赖链 | examples/mockapi |

## 5. 依赖矩阵

行可以导入列。✅ 允许，❌ 禁止，⚠ 已知例外。

| from \ to | foundation | execution | telemetry | persistence | orchestration | interface | fixture |
|---|---|---|---|---|---|---|---|
| foundation | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ |
| execution | ✅ | ✅（同层） | ❌ | ⚠ runtime→store | ❌ | ❌ | ❌ |
| telemetry | ✅ | ❌ | ✅（同层） | ❌ | ❌ | ❌ | ❌ |
| persistence | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ |
| orchestration | ✅ | ✅ | ✅（仅注入接口） | ✅ | ❌ | ❌ | ❌ |
| interface | ✅ | ❌（cmd 组合根除外） | ❌ | ✅ | ✅ | ✅（web） | ❌ |
| fixture | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ |

例外：

- internal/control -> internal/targetmetrics：采样客户端，属可注入依赖（.harness.json 已登记）。
- internal/runtime -> internal/store：仅复用 HashContent；应迁移到 foundation 工具包。已登记在
  .harness.json 与 tech-debt-tracker.md。
- cmd/crestload 是唯一 composition root，允许导入全部层。
- 生产 import 由 check-dependencies 校验；测试可以用各自包的 test 辅助包。

## 6. 横切关注点

- 日志：生产 internal 代码只用注入的 *slog.Logger；cmd/examples 可用 stdout/stderr。
- 错误：API 统一 {error:{code,message}}；CLI 返回明确错误；热路径不记录日志/JSON/错误文本。
- 请求热路径：engine 每请求只做计数/直方图，不加锁、不开 channel、不做 JSON。
  错误聚合只碰原子量，消息与样本仅在首次出现时加锁（`internal/metrics/errors.go`）。
- 生成端自伤保护：`internal/engine/shed.go` 只在**本地资源**类失败（`local_socket` 或协议操作前缀加 `_local_socket`，含 EMFILE）连续 3 次后
  关闭闸门并退避 200ms×2^n（上限 2s，±20% 抖动），成功即复位；被延迟的迭代记入 `shed_iterations`，
  不允许静默改变负载语义。目标侧错误（超时、拒绝）**不**触发退避。

- CPU 口径：生成端 CPU 来自 OS 进程计数（`platform.CPUSeconds`），因为 runtime 的 `/cpu/classes/*`
  只在 GC 结束时累计；后者仅用于 GC 占比。
- 指标：QPS 计目标侧请求/协议操作；TPS 计完成事务；generator_error 不计入目标吞吐。
- 协议资源：MySQL/CK/Kafka producer 为 run 级共享；WebSocket/Kafka consumer、Redis/MQTT 连接、gRPC client 为 VU/run 级，停止时关闭；RocketMQ producer 共享、consumer 每 VU。
- 健康：internal/health 是进程级；internal/hostmon 是整机级；两者在报告里分开。
- 配置：RunConfig.Normalize/Validate 只在边界调用；报告存 redacted 配置。
- 前端：零构建 ES module；SSE 增量；ECharts 本地 vendor；无 CDN/无外部字体。

## 7. 关键数据流

1. 启动：cmd/crestload serve -> store 打开 data -> hostmon.Start -> control.Manager -> api.New ->
   embedded UI。主机采样与是否有运行无关。
2. 运行：api POST /runs -> control.Start -> runtime.Compile（解析 v2 连接）-> engine.New ->
   VU goroutines -> exec.Host 发 HTTP 或 exec.ProtocolHost 走 proto 驱动 -> metrics.Collector；
   control 1s tick 采样 health/host 并发布 snapshot + point SSE。
3. 报告：engine 结束 -> control.finish -> collector.FinalSnapshot -> store.FinishRun ->
   API /report 返回带 environment/script/generator.system 的 Report。

## 8. 不变量（及执行手段）

1. 一个进程同时最多一个活动运行。 -> control.Manager 测试 + API 409 测试。
2. QPS 只计 success + target_error；generator_error 不计入目标吞吐。 -> metrics 单测 + docs/metrics.md。
3. 每请求热路径无日志、无 JSON、无全局锁。 -> 代码评审 + check-logging + engine 基准。
4. 每次运行可由 script + config + seed 复现。 -> Report 保存 script_content + redacted config + seed。
5. 系统指标不可用必须 available=false，不得伪造成 0。 -> hostmon 单测 + UI N/A 渲染。
6. 报告 JSON 只做增量字段，旧报告可解析。 -> model 单测 + 旧报告 UI 分支 + acceptance。
7. 前端不依赖 CDN/构建步骤。 -> CI 检查静态资源 + check-ui。
8. 协议连接资源必须按 run/VU 生命周期关闭，不得泄漏 goroutine/socket。 -> proto 单测 + engine VU 清理测试。
9. 阈值只在 tick/finish 求值，不得进入请求热路径；abort 通过 engine.Stop 优雅停止。 -> control 阈值单测 + 热路径评审。
10. 报告只增字段：ReportSchemaVersion 升级时旧报告必须仍可解析。 -> model schema 单测 + store 旧报告用例。
11. 调度与目标解耦：开模型按计划发放迭代，dropped/lag 单列，不得回压 QPS/TPS。 -> engine/arrival 单测 + metrics 口径测试。

## 9. 已知偏差

| 偏差 | 原因 | 临时 | 执行 |
|---|---|---|---|
| runtime -> store | HashContent 是历史工具位置 | 是 | 迁移到 foundation；在 .harness.json 登记例外 |
| OS 特定文件覆盖率 | Windows/Unix 构建标签导致单平台无法覆盖另一侧 | 否 | CI Windows+Linux 双平台跑覆盖；本地报告说明平台 |
| Go 无原生 branch 指标 | go coverprofile 只统计 statements | 否 | 以 100% statements + functions 作为可执行代理，并在 .harness.json 说明 |

## 10. 变更落点速查

| 要改什么 | 落点 | 同步更新 |
|---|---|---|
| 新增/修改 HTTP API | internal/api 的 handler + routes；契约在 internal/model | docs/api.md、docs/v1.1-contract.md、api 测试 |
| 运行生命周期/单活动 run | internal/control；状态类型在 model | control/api 测试、docs/operations.md |
| VU/HTTP/事务执行 | internal/engine；边界在 exec | engine/exec 测试、docs/metrics.md |
| YAML 场景/校验 | internal/scenario | docs/scenarios.md、docs/protocols.md、scenario 测试 |
| 协议连接/端点/执行 | internal/scenario（编译）、internal/proto（驱动） | docs/protocols.md、proto 测试 |
| 图形化场景构建器 | web/static/js/pages/scenario.js、scenario-model/validate | docs/FRONTEND.md、ui-design.md、Node 测试 |
| Starlark 内置/沙箱 | internal/script | docs/scripts.md、script 测试 |
| 指标/延迟/序列 | internal/metrics | docs/metrics.md、metrics 测试 |
| 阈值/门禁与退出码 | internal/threshold、internal/model、internal/control、internal/report、cmd/crestload | docs/thresholds.md、docs/api.md、docs/scenarios.md、CLI 测试 |
| 负载模型（stage/开环/退坡） | internal/model/profile.go、internal/engine/profile.go、internal/engine/arrival.go、internal/metrics、cmd/crestload | docs/load-model.md、docs/metrics.md、docs/api.md、engine 测试 |
| 口径诊断（状态码/分段/validity/warm-up） | internal/engine/timing.go、internal/metrics/{status,timing}.go、internal/control/{validity,steady}.go、model/reporting.go | docs/metrics.md、docs/api.md、metrics/control 测试 |
| 导入与调试（HAR/OpenAPI/cURL、计划、单迭代） | internal/importer、internal/runtime/plan.go、cmd/crestload/{import,validate,run}.go | docs/importing.md、docs/api.md、importer/runtime/cmd 测试 |
| 目标侧指标采集（Prometheus） | internal/targetmetrics（client）、internal/control/target_metrics.go（采样循环）、internal/report/html.go、internal/model（target_metrics） | docs/metrics.md、docs/api.md、targetmetrics/control/cmd 测试 |
| RocketMQ 协议驱动（官方客户端） | internal/proto/{rocketmq,rocketmq_client}.go、internal/scenario/compile_connection_rocketmq.go、internal/exec/protocol.go | docs/protocols.md、proto/scenario/engine 测试 |
| MQTT 协议驱动（内置 3.1.1） | internal/proto/{mqtt,mqtt_packet}.go、internal/scenario/compile_connection_mqtt.go、internal/exec/protocol.go | docs/protocols.md、proto/scenario/engine 测试 |
| PostgreSQL/Redis 协议驱动 | internal/proto/{postgres,redis,resp,sql}.go、internal/exec/protocol.go、internal/scenario/{compile_connection_postgres,compile_connection_redis,compile_protocol}.go | docs/protocols.md、proto/scenario/engine 测试 |
| gRPC 协议驱动（反射/本地 proto、protojson） | internal/proto/{grpc,grpc_call,grpc_reflection}.go、internal/exec/protocol.go、internal/scenario/{yaml_v2,compile_protocol,compile_connection_grpc}.go | docs/protocols.md、proto/scenario/engine 测试 |
| 网络保真（压缩/代理/TLS/DNS/多目标） | internal/engine/{transport,dnscache}.go、internal/model/config.go、internal/engine/host.go、cmd/crestload/network_flags.go | docs/protocols.md、docs/api.md、docs/SECURITY.md、engine 测试 |
| 运行级钩子与产物 | internal/script/{register,hooks}.go、internal/engine（LifecycleHooks）、internal/control/artifacts.go、internal/store/artifacts.go | docs/scripts.md、docs/reporting.md、docs/api.md、script/engine/control/store 测试 |
| 分组与自定义指标 | internal/exec（context group）、internal/engine/host.go、internal/metrics/{groups,custom}.go、internal/script/metric.go | docs/metrics.md、docs/scripts.md、metrics/engine/script 测试 |
| 数据参数化（datasets） | internal/dataset、internal/scenario/dataset.go、internal/runtime、internal/engine/yaml_executor.go | docs/datasets.md、docs/scenarios.md、dataset/scenario/runtime/engine 测试 |
| 报告/对比/容量/原始样本/Prometheus | internal/report/{html,svg,capacity,compare,junit}.go、internal/engine/raw.go、internal/api/{metrics,report_html}.go、cmd/crestload/{compare,raw_out}.go | docs/reporting.md、docs/observability.md、docs/api.md、report/api/cmd 测试 |
| 进程/主机健康 | internal/health、internal/hostmon | docs/metrics.md、operations.md、测试 |
| 持久化格式 | internal/store | store 测试、docs/operations.md |
| Web 页面/图表 | web/static/js/pages、chart.js、app.css | docs/FRONTEND.md、ui-design.md、UI Node 测试 |
| 新文档 | docs/ 对应栏目 | docs/README.md 索引 |

