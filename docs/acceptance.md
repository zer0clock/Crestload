# v1 验收记录

> 对应实施计划 §1.5。日期：2026-11-26。

| ID | 状态 | 证据 |
|---|---|---|
| A1 构建与启动 | 通过 | Windows 单二进制构建成功；serve 后 GET / 返回 200，index/app.css/js 模块均 200；UI 资源由 go:embed 内嵌，无外部 CDN；UI 子代理用 headless Chrome 完成 8/8 浏览器断言。 |
| A2 脚本管理 | 通过 | UI/API 支持创建、读取、更新、删除、上传、服务端校验；YAML/Starlark 示例均 validate 通过；校验错误带行号（Starlark file:line:col）。API 集成测试覆盖。 |
| A3 压测控制 | 通过 | users/spawn_rate/duration 生效；API E2E 验证 start→completed、409 单 active run、stop、abort；control 单测覆盖状态机、单 active、非法配置。 |
| A4 指标正确性 | 通过 | QPS/TPS/失败率/生成端错误公式有 metrics 单测（覆盖率 91.1%）；API E2E 校验快照/report 的 qps.total、tps.total、series；YAML shop 运行中 QPS=127、TPS=39，事务名与计数符合权重。 |
| A5 复杂事务 | 通过 | examples/shop.yaml 对 mockapi 运行成功：QPS 26.8、TPS 8.2；下单事务/查看商品详情分别统计；Starlark login.star 运行成功：browse_flow/checkout/relogin 事务；Token/Cookie 流程可用。 |
| A6 结果可信 | 通过 | 请求结果分 success/target_error/generator_error；5,000 VU 压测的 641 个错误全部为目标端 connection refused，生成端错误 0，报告 quality.generator_limited=true；健康事件与阈值单测。 |
| A7 实时与持久化 | 通过 | API E2E：SSE 首帧 snapshot、运行完成、report、export.zip；重启服务后历史仍可查询；启动时 RecoverInterrupted 标记未完成 run。 |
| A8 自监控 | 通过 | health 覆盖率 90.8%；100 VU selftest 触发 critical/limited；运行时快照包含 CPU/GC/调度 P99/goroutine/heap/RSS 与事件；UI 健康横幅由子代理浏览器验证。 |
| A9 性能 | 部分通过（见注） | 独立目标进程：100 VU 23,399 QPS（生成端 CPU 76%）；5,000 VU 11,445 QPS，生成端 socket 错误 0，RSS 393MB，健康 limited=true；500/1000 VU 因目标与生成器共享 8 线程 CPU，吞吐下降到 1.5–2 万。详见 docs/benchmarks.md。 |
| A10 安全默认 | 通过 | 默认 127.0.0.1:8089；非 loopback 必须 --allow-remote；CSP/安全头；请求头脱敏；脚本/请求体大小限制；Starlark 沙箱（无文件/OS/任意网络）。 |
| A11 质量 | 通过 | gofmt、go vet、go test ./...、go test -race ./...（本机便携 gcc）、Windows/Linux/Darwin 交叉编译均通过；总覆盖率 79.3%（≥70），核心包平均 83.7%（scenario 80.2、metrics 91.1、engine 76.6、control 86.7，≥80）。 |
| A12 文档 | 通过 | README + docs/{scenarios,scripts,metrics,api,architecture,operations,benchmarks,acceptance,internal-contracts}.md。 |

## M1 阈值门禁验收（2026-11-26）

| ID | 状态 | 证据 |
|---|---|---|
| B1 场景阈值 | 通过 | v1/v2 顶层 `thresholds` 解析/校验/错误路径单测；`Parse` 汇总 `summary.thresholds`；非法比较器/延迟/scope 均报 `thresholds[i]`。 |
| B2 CLI 门禁 | 通过 | `--threshold` 全局简写、`--json`、`--report-junit`、`--env`、`--var` 单测与 CLI 集成测试；失败退出 99、abort 退出 108、通过退出 0。 |
| B3 运行中 abort | 通过 | control 单测：`abort_on_fail` 超过 `delay_abort_eval` 后调用 engine.Stop，快照 `threshold_aborted=true`、SSE `threshold` 事件、quality note。 |
| B4 报告产物 | 通过 | 报告 `thresholds[]`；`--report-junit` 生成 `run.completed` + 每阈值 testcase；ZIP 增加 `thresholds.csv`/`report.junit.xml`。 |
| B5 覆盖与门禁 | 通过 | `node scripts/harness/check-all.mjs` 全绿（Go 100% statements/functions，前端 100%）；`scripts/check.ps1` 通过。 |
| B6 兼容 | 通过 | v1 旧报告 JSON 仍可解码（model 单测）；无阈值运行行为与退出码不变。 |

## M2 负载模型验收（2026-11-26）

| ID | 状态 | 证据 |
|---|---|---|
| C1 执行器语义 | 通过 | 四执行器校验/插值单测（model/profile_test）；闭模型 stage 增/减 VU、退坡、graceful 单测（engine/profile_test）。 |
| C2 开环调度 | 通过 | constant-arrival-rate 单测：scheduled≈rate×duration；VU 池耗尽时 dropped 上升且 QPS 不回压；iteration lag 被记录。 |
| C3 legacy 等价 | 通过 | 未设置 profile 时映射 ramping-vus（ramp=ceil(users/spawn_rate)）；旧 engine/control/CLI 测试全部通过，duration=0 语义保持。 |
| C4 CLI/API | 通过 | `--executor/--stage/--graceful-stop/--pre-allocated-vus` 与错误路径单测；`--stage` 与 `--duration` 冲突报错；报告回显 `config.profile`。 |
| C5 报告字段 | 通过 | 报告/快照含 scheduled/dropped/iteration_lag；dropped 比例 >1% 时 quality note（control/validity_test）。 |
| C6 门禁 | 通过 | 全量 coverage 100%、harness 全绿；E2E 增加开环 CLI 断言。 |

## M3 口径与有效性验收（2026-11-26）

| ID | 状态 | 证据 |
|---|---|---|
| D1 p99.9 | 通过 | Quantiles 增加 P999；HDR 直接查询；model/metrics 测试。 |
| D2 状态码分布 | 通过 | 100–599 原子计数、越界忽略、排序输出；报告 `status_codes` 单测。 |
| D3 延迟四段分解 | 通过 | httptrace 采集 DNS/连接/TLS/TTFB/transfer；httptest 明文与 TLS 用例；关闭开关不产生开销。 |
| D4 validity | 通过 | 六类原因（生成端/丢迭代/中止/样本不足/preflight）表驱动测试。 |
| D5 warm-up | 通过 | `warmup_seconds` 校验与 steady 聚合单测；报告 `steady` 段；CLI 集成测试。 |
| D6 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## M4 报告与输出验收（2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| E1 HTML 报告 | 通过 | `internal/report` 单测：结论/卡片/SVG/阈值/容量/表格全分支；CLI `--report-html`、API `report.html`、ZIP 均产出单文件 HTML（无 script）。 |
| E2 SLO 容量点 | 通过 | 从阈值推导 SLO，扫描连续 10 桶窗口取最大可持续 QPS；无 SLO/无达标窗口/预热跳过均有测试。 |
| E3 基线对比 | 通过 | `crestload compare`：regression 判定、脚本 hash/用户数告警、JSON 输出、`--fail-on-regression` 退出 99；单测与 CLI 集成测试。 |
| E4 原始样本 | 通过 | 无锁 MPSC 环形缓冲单测（推送/排空/溢出）；引擎 1s 运行端到端落盘；jsonl/csv 写入、采样率、写失败禁用输出均有测试。 |
| E5 Prometheus | 通过 | `GET /metrics` 文本指标（运行中/空闲/写失败/方法不允许）；低基数、标签转义有单测。 |
| E6 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过；E2E 增加 /metrics、report.html、compare 断言。 |

## M5 数据参数化验收（2026-11-27，进行中）

| ID | 状态 | 证据 |
|---|---|---|
| F1 声明与校验 | 通过 | v1/v2 顶层 `datasets` 解析；名称/重复/路径（绝对、`..` 越界）/mode/cycle 校验错误均带 `datasets[i]`；summary.datasets 计数。 |
| F2 加载与限制 | 通过 | CSV 表头/列数/单元格/行数/文件大小边界单测；相对路径按 baseDir 解析；运行前一次性加载，失败即拒绝启动。 |
| F3 模式语义 | 通过 | shared/per-vu/unique/random × loop/once/fail 游标单测；unique 耗尽报 `dataset exhausted`。 |
| F4 迭代注入 | 通过 | engine 集成测试：`{{data.users.id}}` 渲染进请求路径，事务内同一行复用；耗尽错误进错误表 class=dataset。 |
| F5 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |
| F6 group 聚合 | 通过 | v1/v2 请求/事务/接口 group 编译；context 继承与覆盖；分组上限 100→other；engine 集成单测。 |
| F7 自定义指标 | 通过 | Starlark `metric.counter/gauge/trend` 全链路（脚本→host→collector→报告）；注册阶段/坏参数/无 host/上限有测试。 |
| F8 setup/teardown | 通过 | 运行前/后各一次、VU host 上下文、失败语义（setup 终止/teardown 告警）、预算与 script 注册校验均有测试。 |
| F9 summary 钩子 | 通过 | 返回 dict → 报告 artifacts[] + store artifacts/ + ZIP；文件名/数量/大小限制与错误路径单测。 |

## M6 网络保真验收（2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| G1 压缩 | 通过 | 默认发送 Accept-Encoding: gzip 并透明解压（body 断言可用）；`--no-compression` 不发送。 |
| G2 代理 | 通过 | 请求经 httptest 代理转发，代理看到绝对 URI；非法 proxy_url 拒绝启动。 |
| G3 CA/mTLS | 通过 | 自定义 CA 连接 TLS 目标；客户端证书完成 mTLS；缺失/无效证书文件在启动时报错。 |
| G4 DNS 缓存 | 通过 | TTL 内命中、过期重查、错误传播；多地址顺序回退；IP 字面量绕过缓存。 |
| G5 Host/多目标 | 通过 | Host 覆盖生效；多 base_url 按权重分配 VU，两个目标都收到流量。 |
| G6 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## M7 导入与调试验收（2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| H1 HAR 导入 | 通过 | 静态资源过滤、去重、头/body 保留、origin 作 base_url；空/非法/全静态 HAR 报错；生成物通过 scenario.Parse。 |
| H2 OpenAPI 导入 | 通过 | paths×method 生成 v2 endpoints/transactions；operationId 命名；servers 兜底；非操作路径/空文档报错。 |
| H3 cURL 导入 | 通过 | 方法/头/body/URL 解析、引号与转义、未知选项与坏 header 报错。 |
| H4 CLI 导入 | 通过 | stdout/文件/stdin、目录创建、写失败、生成物自校验失败路径。 |
| H5 编译计划 | 通过 | `validate --print-plan` 输出 YAML/Starlark 计划 JSON（步骤/组/数据集/阈值）；不支持类型与编码错误路径。 |
| H6 单迭代 | 通过 | `--iterations` 闭模型/开模型均按上限优雅停止。 |
| H7 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## UI 验收（M1–M4 编辑器与报告卡片，进行中）

| ID | 状态 | 证据 |
|---|---|---|
| U1 阈值编辑器 | 通过 | 运行表单新增 thresholds 文本编辑（全局/作用域、lt/lte/gt/gte、abort），客户端校验与 payload 构建，单测覆盖成功/错误矩阵。 |
| U2 负载模型编辑器 | 通过 | executor 选择 + stages 阶段表 + pre_allocated/graceful 输入；closed/open 校验、总时长与整数 VU 规则；payload profile 构建。 |
| U3 报告洞察卡片 | 通过 | 有效性/稳态 QPS/容量估算/目标侧指标卡片与状态码/分组/目标指标表格；页面测试与纯视图模型 100% 覆盖。 |
| U4 历史对比入口 | 通过 | 历史页勾选两个运行 → 对比按钮跳转 #/compare/:a/:b；对比页展示 QPS/TPS/失败率/P95/P99 基准/候选/变化与改善/回归/持平汇总，支持交换方向；纯模型与页面测试 100% 覆盖。 |
| U5 UI 门禁 | 通过 | 26 个 JS 文件 lines/branches/functions/statements 100%。 |
| U6 历史分页与批量操作 | 通过 | 服务端 status/q 筛选覆盖全部历史；默认 15 条，可选 30/50/100 或自定义 1–200；全选当前页（部分选中 indeterminate）、跨页选择、批量删除（逐条 DELETE 汇总成功/失败）、批量导出一个 zip（≤100 条）。服务器 API 与真实浏览器 CDP 验证通过（87 条历史，6 页）。 |

## M9 目标端观测验收（2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| T1 采集配置 | 通过 | target_metrics 模型/校验（URL/间隔/超时/query 数量与唯一性/header 上限）与 CLI 解析（url+metrics 成对、非法条目）。 |
| T2 Prometheus 客户端 | 通过 | httptest 覆盖 vector 多序列求和、非 vector、Prometheus error、坏 JSON/坏样本、500、网络错误、超时与 header。 |
| T3 运行期采样 | 通过 | control 采样循环（立即+周期、错误计数、600 点上限、live/final 报告）+ Manager 集成：报告持久化 target_metrics。 |
| T4 报告呈现 | 通过 | HTML「目标侧指标」表与错误提示；报告 JSON 增量字段，旧报告可解析。 |
| T5 E2E | 通过 | CLI 带 --prometheus-url 运行：抓取失败仅记录 errors，不影响压测与退出码。 |
| T6 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## M8 协议扩展验收（RocketMQ，2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| R1 连接与编译 | 通过 | rocketmq 连接（name_server/group/ACL/namespace/超时/位点）编译与解析；错误矩阵。 |
| R2 produce/consume | 通过 | 共享 producer 与每 VU consumer（seam 注入）；message id 响应、payload 消费、缓存与关闭。 |
| R3 错误与超时 | 通过 | 发送/拉取错误、取消中性、deadline 提取、构造/启动失败分类。 |
| R4 客户端封装 | 通过 | 官方客户端窄接口适配（构造/发送/订阅/回调投递/溢出丢弃/关闭），注入单测无真实集群。 |
| R5 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## M8 协议扩展验收（MQTT，2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| Q1 MQTT 发布 | 通过 | QoS 0/1 publish、retain、payload 模板；真实 TCP 假 broker 断言 topic/payload/qos；QoS1 等待 PUBACK。 |
| Q2 MQTT 订阅 | 通过 | SUBSCRIBE/SUBACK + 消息 payload 作为 body；QoS1 回 PUBACK；拒绝/畸形 SUBACK 与畸形 PUBLISH 错误。 |
| Q3 连接与错误 | 通过 | 用户名/密码在 CONNECT 标志中发送、TLS、CONNACK 拒绝 → mqtt_connack、拨号失败 → mqtt_dial、断线重连一次。 |
| Q4 场景/引擎 | 通过 | v2 连接/端点编译、默认 action、错误矩阵；engine 渲染 topic/payload 与断言/提取。 |
| Q5 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## M8 协议扩展验收（PostgreSQL / Redis，2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| N1 PostgreSQL | 通过 | 连接编译（host/port/sslmode/池/超时）、DSN 生成、query/exec JSON、行截断、scan/columns/rows/pool 错误分类（sqlmock）。 |
| N2 Redis | 通过 | RESP 编解码与边界、AUTH/SELECT 握手、任意命令、服务端错误分类、网络错误重连、TLS、VU 关闭清理（真实 TCP 假服务）。 |
| N3 场景/引擎 | 通过 | v2 连接与端点编译、错误矩阵、engine 参数渲染与断言/提取；HTTP/WS/SQL/Kafka/gRPC 零回归。 |
| N4 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## M8 协议扩展验收（gRPC，2026-11-27）

| ID | 状态 | 证据 |
|---|---|---|
| P1 连接与描述符 | 通过 | v2 `kind: grpc` 连接编译/解析；反射与本地 `.proto`（含 import 链）两种来源；错误路径覆盖。 |
| P2 一元调用 | 通过 | bufconn 真实 gRPC 服务集成：反射/本地 proto 均成功；protojson body、metadata、响应 JSON、延迟/字节数入指标。 |
| P3 错误与分类 | 通过 | 非 OK 状态码 → `grpc_<code>`；超时 → `grpc_timeout`；描述符/请求体 → generator_error；未知连接/协议。 |
| P4 场景集成 | 通过 | 端点编译、engine 调度与断言/提取（`expect.body_contains`）单测；HTTP/WS/SQL/Kafka 零回归。 |
| P5 依赖与体积 | 通过 | 新增 grpc/protobuf/protocompile 纯 Go 依赖；harness dependencies/sizes 通过（二进制体积记录见下）。 |
| P6 门禁 | 通过 | 全量 coverage 100%、harness 全绿；check.ps1 通过。 |

## 测试命令与结果

```powershell
.\scripts\check.ps1
# gofmt / vet / go test / go test -race / build / linux cross build：全部通过

.\scripts\e2e.ps1
# E2E PASS：脚本→启动 run→实时快照→report→export.zip→重启后历史仍在

.\dist\crestload.exe selftest --users 100 --duration 10s
# 约 22,777 QPS（目标与生成器同进程，共享 CPU）
```

覆盖率（2026-11-26）：

```
total: 79.3%
api 54.1% · control 86.7% · engine 76.6% · metrics 91.1%
health 90.8% · model 85.1% · platform 64.3% · runtime 79.2%
scenario 80.2% · script 81.5% · store 71.0%
```

## 已知差距与说明

1. **A9 不是“服务端容量”结论**：本机目标进程与生成器共享 CPU；100 VU 是较平衡点，5,000 VU 时整机饱和，数字用于验证高并发下不出现生成端 socket 错误及健康标记有效，不用于声称目标上限。
2. **API 包覆盖率 54.1%**：核心链路有端到端测试，但错误分支/CRUD 边界未全部单测；已记录为后续补测项。
3. ~~**pprof 未内置**~~：v1.2 已提供 `crestload serve/run --pprof <addr>`（默认关闭、仅回环），见 [运维手册](operations.md)。
4. **Linux 仅交叉编译**：本机无 Docker/WSL，未在 Linux 运行时验收；v1.1 补 Linux CI/运行验证。
5. **未做分布式/开放环/CSV/gRPC/鉴权**：均在 v1 计划中明确为非目标。
6. **race 依赖本机 gcc**：check.ps1 检测不到 gcc 时会跳过并提示；本机使用仓库外便携 w64devkit 验证通过。


---

## v1.1 验收：前端重做 + 压测机资源监控（2026-11-26）

| ID | 状态 | 证据 |
|---|---|---|
| U1 新视觉 | 通过 | Mission Control shell：左侧 sidebar + 顶栏 + 深/浅主题 + 内联图标 + 新设计令牌；无外部字体/CDN；截图 docs/screenshots/home-dark.png、home-light.png。 |
| U2 实时图表 | 通过 | 首页 2 个压测机迷你图；运行页 9 个 ECharts（4 业务 + 4 系统 + 1 gauge）；1Hz；CDP 检查 canvas 全部非空（painted 9/9）。 |
| U3 压测机页面 | 通过 | #/host 无需运行；实时 CPU/内存/磁盘/网络/IO/进程；每核 CPU 面板（使用率/峰值/饱和核心）；1m/5m/15m；7 图 + 3 gauge；真实 host API 联调通过。 |
| U4 图表完整性 | 通过 | ECharts 统一 tooltip/legend/单位/时间轴；CDP 对首页/运行/host/报告逐页检查 painted canvas；无静默空白图。 |
| U5 运行页 | 通过 | KPI 条、业务实时区、压测机资源区、请求/事务/错误/健康 tabs、停止/中止；报告/导出/返回历史入口；CDP 实测。 |
| U6 报告页 | 通过 | 业务 + 压测机系统曲线与汇总；旧报告（v1.0 无 system）显示“旧版本报告未采集压测机系统数据”；CDP mock 覆盖。 |
| U7 响应式/无障碍 | 通过 | 1440/1024/390 无横向溢出；sidebar drawer；键盘/aria；reduced-motion；mock E2E 与真实 CDP 检查。 |
| H1 系统指标 | 通过 | hostmon 1Hz 采样系统 CPU/每核、内存/Swap、磁盘使用、磁盘读写 MB/s & IOPS、网络收/发 MB/s & pps、进程 RSS/heap/goroutine/线程/句柄/IO；真实 API 冒烟通过。 |
| H2 可用性/OS | 通过 | Windows 本机真实采集；不可用字段 available=false（如 Windows load）；Linux/Darwin 交叉编译通过；容错单测。 |
| H3 采样窗口 | 通过 | 900 点环形（15 分钟）；/host?window=30..900 裁剪；hostmon 单测覆盖。 |
| H4 数据流 | 通过 | /host/stream event: host；/runs/{id}/stream 新增 event: point；API 集成测试与真实 CDP 验证；断线回填逻辑在 UI 中。 |
| H5 质量标记 | 通过 | host critical → Quality.GeneratorLimited + note；metrics 单测/control 测试覆盖；真实运行报告包含 generator.system。 |
| H6 预检 | 通过 | hostmon.Preflight 检查数据盘剩余空间/可用内存；与 health.Preflight 合并；预检出现在运行快照与 UI。 |
| P1 性能 | 通过 | 本机空闲 25s：hostmon + server 进程平均 CPU 0.12%、RSS 25.8MB；1Hz；UI 图表 9/10 个 canvas 全部 painted；SSE point <1KB/s 量级。 |
| P2 回填 | 通过 | 运行页 GET /runs/{id}?series=600；host 页 GET /host?window=900；UI live 代码实现断线重连+回填；真实 CDP 页面刷新可恢复。 |
| T1 测试 | 通过 | hostmon 单测 + fake reader/假时钟、API/control/metrics 单测、go test ./...、go test -race ./...、UI node --check、mock 浏览器 E2E 50/50 PASS、真实 headless Chrome CDP 页面/图表/painted 检查。 |
| B1 兼容/构建 | 通过 | 旧 API 字段不变；旧 report 兼容；Windows/Linux/Darwin amd64/arm64 交叉编译（CGO=0）；gofmt/vet 通过。 |

### v1.1 测试命令与结果

~~~powershell
# 后端
go test ./...
go test -race ./...          # 本机使用便携 w64devkit gcc
go build ./...
go vet ./...

# UI
# node --check 20 个 ES module 全通过
# 临时 mock API + headless Chrome CDP：50/50 PASS，见 docs/screenshots/verify-results.json

# 真实二进制 UI 冒烟
# serve + examples/mockapi + 50 VU shop 25s
# CDP: 首页 2 图、运行页 9 图、host 页 10 图、报告页 9 图，canvas painted 全部非空，0 console error
~~~

### v1.1 已知差距

- 浏览器 E2E 使用临时 mock 数据验证 UI 契约；真实后端联调由 root 用 headless Chrome CDP 完成，未纳入 CI（需要 Chrome 环境）。
- host 监控历史仅进程内 15 分钟环，不跨重启持久化。
- 磁盘 IO 在部分平台可能包含分区重复计数，标注 best effort；进程句柄/IO 在部分平台不可用。
- UI 图表库 ECharts 6.1.0 vendor 约 1.1MB，二进制增大；无 CDN/无构建。
- v1.0 的容量基线仍是主要性能参考；v1.1 未改 HTTP 发压热路径，未单独做 UI 开关 A/B。


---

## project-harness 初始化（2026-11-26，严格 B 方案）

### 结果

- 仓库从“无 harness”初始化为 agent 可导航、机械强制的工程环境。
- Go 全仓（cmd、examples、internal、web）statement/function 覆盖率 **100%**，无 coverage 例外。
- web/static/js 20 个文件 c8 V8 coverage 的 lines/branches/functions/statements **全部 100%**，无例外；299 个 Node tests 通过。
- node scripts/harness/check-all.mjs **PASS**：dependencies、sizes、logging、naming、docs、coverage、ui 七组。
- go test ./...、go test -race ./...、scripts/check.ps1、scripts/e2e.ps1 全部通过；Windows/Linux/Darwin 交叉编译通过。
- fresh-agent 仅凭 AGENTS.md + ARCHITECTURE.md + docs/README.md 完成导航测试：能回答新功能落点、文档落点、验证命令。

### 新增/迁移

- 根 AGENTS.md（≤120 行，地图式入口）与 ARCHITECTURE.md（分层/依赖矩阵/不变量/变更落点）。
- docs 知识库：README 索引、design-docs、exec-plans、product-specs、references、enforcement、
  DESIGN/FRONTEND/PLANS/PRODUCT_SENSE/QUALITY_SCORE/RELIABILITY/SECURITY；旧 docs/architecture.md 保留为指针。
- .harness.json：分层规则、文件大小、日志、文档、覆盖率、前端覆盖率与例外清单（当前空洞）。
- scripts/harness/*.mjs：可独立运行的检查 + check-all 编排。
- .agents/skills/：doc-garden、arch-check、harness-check、quality-check、plan-create、plan-complete、debt-log、review。
- .github/workflows/ci.yml：test、harness（Ubuntu+Windows 矩阵）、doc-freshness（每周）、cross-build。
- package.json + pnpm-lock.yaml + web/test：jsdom + c8 Node 单元测试与覆盖率门禁。

### 验证命令与结果

~~~powershell
node scripts/harness/check-all.mjs
# all harness checks passed
go test ./...
go test -race ./...
scripts/check.ps1
# all checks passed
scripts/e2e.ps1
# E2E PASS
~~~

### 明确例外

- Go coverprofile 没有原生 branch 指标；以 100% statements + functions 作为可执行代理，已在 .harness.json 与本文档记录。
- internal/runtime -> internal/store 的 HashContent 依赖是已知分层例外，保留至 foundation 工具包迁移。
- platform 的 Unix 构建文件由 CI Linux 覆盖；本地 Windows 只能验证 Windows 构建。
- 除上述外无覆盖率/UI 例外；.harness.json coverage.exceptions 与 ui.exceptions 均为空。

### 后续开发方式

所有非平凡改动按 project-harness operate 流程：在 docs/exec-plans/active/ 写计划 →
按切片实现 → go test/race + harness:check + e2e → 更新文档 → 计划移到 completed/。

---

## v1.2 验收：多协议场景构建器（2026-11-26）

| ID | 状态 | 证据 |
|---|---|---|
| M1 v2 场景 | 通过 | connections/endpoints/transactions 编译；5 种接口、3 种连接；v1 YAML/Starlark 不回归；示例 multi-protocol.yaml/json 通过 validate。 |
| M2 协议执行 | 通过 | MySQL sqlmock、ClickHouse httptest、WebSocket httptest、Kafka kfake 真实行为测试；engine 协议 Host 指标/取消/错误；100% Go 覆盖率。 |
| M3 多事务 | 通过 | v2 事务包装为显式 TransactionStep；e2e 运行 browse/checkout 权重 3:1，report.transactions 含两名且 QPS/TPS>0。 |
| M4 图形化构建器 | 通过 | #/scenario：事务/接口/连接/设置四区、增删改、校验、保存、删除、导入导出、保存并压测；jsdom 测试 + c8 四维 100%。 |
| M5 导入导出 | 通过 | 构建器导出 .scenario.json；脚本页支持原始 YAML/Starlark 导出与 .json 上传；构建器可重新导入自身 JSON。 |
| M6 纯协议 base_url | 通过 | Runtime.RequiresBaseURL：纯协议场景允许空 base_url；HTTP 相对路径仍拒绝。 |
| M7 资源生命周期 | 通过 | proto Runtime/VU Close 幂等；engine VU 退出关闭 WS/consumer，run 结束关闭 factory；单测覆盖。 |
| M8 兼容/门禁 | 通过 | go test ./...、-race、vet、gofmt、scripts/check.ps1、e2e、node scripts/harness/check-all.mjs、web coverage 全部通过；Go/前端 100%。 |

### v1.2 已知差距

- 真实 MySQL/ClickHouse/Kafka 集群集成测试需显式环境变量，默认 CI 用 sqlmock/httptest/kfake。
- 构建器只导入自身导出的 v2 JSON；手写 YAML 使用脚本源码编辑器。
- 未支持 mTLS/Kerberos/自定义 CA；Kafka 仅 produce/consume；ClickHouse 仅 HTTP 接口。

## 全量验收（2026-11-27，M0–M9 + M1–M4 UI）

| 门禁 | 命令 | 结果 |
|---|---|---|
| Go 单测 | `go test ./...` | 23 个包全部 ok，0 FAIL |
| Go race | `go test -race ./...`（MinGW/CGO） | 23 个包全部 ok，0 数据竞争 |
| 静态检查 | `go vet ./...` + `gofmt -l cmd internal examples` | vet ok，gofmt clean |
| 仓库门禁 | `scripts/check.ps1` | gofmt/vet/test/race/build/linux 交叉构建全部通过 |
| Harness | `node scripts/harness/check-all.mjs` | dependencies/sizes/logging/naming/docs/coverage/ui 全部 PASS |
| E2E | `scripts/e2e.ps1` | E2E PASS：HTTP/v2、阈值 0/99/108+JUnit、开环、dataset、Starlark hooks+summary、import/print-plan、目标侧指标、metrics/report.html/compare/ZIP、重启历史 |
| 覆盖率 | Go `-cover` / 前端 c8 | Go statements+functions 100%（无例外）；UI 26 文件四维 100%（无例外） |

交付范围：M0 地基/schema v2、M1 阈值门禁、M2 负载模型、M3 口径诊断、M4 报告/对比/容量/raw/metrics、
M5 datasets/group/自定义指标/运行级钩子、M6 网络保真、M7 导入与调试、M8 gRPC/PostgreSQL/Redis/MQTT/RocketMQ、
M9 目标端 Prometheus 观测、UI 阈值/负载模型编辑器/报告洞察卡片/历史对比。

遗留债务见 [tech-debt-tracker](exec-plans/tech-debt-tracker.md)（TD-014..TD-019：真实外部服务集成、MQTT/QoS2、
RocketMQ 消费模型、场景构建器 datasets 编辑、服务端 compare API、UI 测试串行化）。

## v1.3 验收：HTTP + WebSocket 双 base URL（2026-11-29）

| ID | 状态 | 证据 |
|---|---|---|
| W1 运行配置 | 通过 | `RunConfig.ws_base_url` / API / 首页表单 / CLI `--ws-base-url`；Go 与 UI 单测四维 100%。 |
| W2 WS origin 覆盖 | 通过 | 用户脚本 `scr_20261129_81dd0a873302` 内容不改，`base_url=http://192.0.2.107:8080`、`ws_base_url=ws://192.0.2.107:8080`：`run_20261129_234434_48fb7a731d` 五个 endpoint 全 success（http-ping 3051 / http-json 3051 / http-echo 1043 / ws-echo 3054 / ws-fixed 1004），errors=0，QPS 1079.7、TPS 789.2。 |
| W3 回归对照 | 通过 | 修复前 `run_20261129_224720_5a4e4bfe67` 的 136651 次 `ws_dial_conn_refused` 消失；本地 loadtest 混合压测 `http-ping 1983 / http-json 1983 / http-echo 657 / ws-echo 2029 / ws-fixed 620`，errors=0。 |
| W4 部署 | 通过 | 镜像 `crestload:dev` 经 `Dockerfile.prebuilt` 重建，容器 healthy，healthz `{"ok":true}`，UI 资源含 `f-ws-base-url`/`ws_base_url`；数据卷与历史报告保留。 |
| W5 门禁 | 通过 | go test/race/vet/gofmt、check.ps1、harness 全部 PASS；Go 100%、UI 四维 100%。 |

## 单机 HTTP + WS 效率（2026-12-01）

500 VU 三对健康 A/B 达到成功 QPS/核至少 +5%、RSS 和请求 p95 增幅至多 5%、零错误的验收条件。错误分类回归同时断言 HTTP 与 WS 合计 18,736 次、分项计数与目标超时归属。测量窗口与故障恢复数据见[性能基准](benchmarks.md)。
