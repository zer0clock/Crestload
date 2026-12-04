# Crestload 全量测试报告

- **日期**：2026-11-27
- **测试对象**：工作区 `master` @ `61fc1b0` + 全部未提交改动（M0–M9 专业化能力、v1.1/v1.2 交付物；`git status` 共 245 项：88 个已跟踪文件修改 + 157 个未跟踪文件）
- **测试者**：lead（独立验证）+ gates / harness / audit 三个子代理并行取证
- **环境**：Windows 10.0.26300 / i7-4790（8 逻辑核）/ 15.92 GB；Go 1.27.4（仓库本地工具链）；PowerShell 7.7.0；Chrome（DSH agent 浏览器）；被测目标 `examples/mockapi`（127.0.0.1:18080）
- **结论状态**：**功能性通过；门禁存在负载敏感的 flaky 假阴性（空载复跑通过）；UI 发现 1 个 P1 级内容转义/编辑缺陷与若干 P2/P3 问题；文档存在虚高/过期；全部改动未提交。**

## 1. 总体判定

| 维度 | 判定 | 依据 |
|---|---|---|
| 需求实现（M0–M9 / v1.1 / v1.2） | **基本全部实现** | 审计逐项核对：每个里程碑均有“实现 + 单测 + 文档”三要素，无“仅文档声明”的里程碑；已知未做项（datasets UI、MQTT QoS2、真实外部服务 CI 等）均已登记 TD 或在文档声明 |
| Go 单元测试 | **通过（空载）** | `go test ./...` 23/23 包 ok（62.87s）；`go test -race ./...` 最终 23/23 ok（80.78s） |
| 覆盖率门禁 | **通过** | Go 150 文件、10307/10307 statements = **100%**、910 个函数 100%；前端 26 个 JS 文件四维 **100%**（lines 9549/9549、branches 4057/4057、functions 542/542、statements 9549/9549），零例外 |
| `scripts/check.ps1` | **通过（空载最终复跑）** | gofmt / go vet / go test / go test -race / build / linux cross-build 全阶段通过，退出码 0 |
| `node scripts/harness/check-all.mjs` | **通过（复跑）** | 第二次 7/7 组 PASS（155.56s）；**第一次 FAIL**，失败原因与结构无关，见 §3 |
| `scripts/e2e.ps1` | **通过（PowerShell 7）** | 退出码 0：服务/脚本/运行/阈值 0-99-108/JUnit/开环/dataset/Starlark hooks/import/print-plan/目标指标/metrics/HTML 报告/compare/ZIP/重启历史全部 PASS；**Windows PowerShell 5.1 下会假失败**，见 §5.6 |
| 浏览器 UI | **主流程通过，发现 6 类缺陷** | 30+ 次真实交互覆盖：首页、运行页、报告页、报告 HTML、历史、对比、场景列表/构建器、脚本列表/编辑器、压测机页、深浅主题、中止确认；详见 `4、`5 |
| 文档可信度 | **不通过** | QUALITY_SCORE 的 docs=A 不成立：README/PRODUCT_SENSE 仍称“无 CSV/gRPC”，v1.1-contract 仍要求 schema=1，api.md 列出不存在事件；详见 §5.10 |
| 交付可追溯性 | **风险** | 245 项改动全部未提交，无提交粒度与回滚点 |

> **门禁稳定性提示（重要）**：本机 8 线程，期间并发运行了 3 个验证代理。完整测试套件共执行 4 次，其中 2 次因同一批实时节拍类测试失败（3 次独立空载复跑均 PASS）。这是**测试稳定性缺陷**，不是功能回归；但足以让 CI 出现假红（详见 §3）。

## 2. 自动化门禁实测

### 2.1 Go

| 阶段 | 命令 | 结果 |
|---|---|---|
| 格式 | `gofmt -l cmd internal examples` | 无输出（PASS） |
| 静态检查 | `go vet ./...` | PASS（2.83s） |
| 单测 | `go test -count=1 ./...` | **23/23 包 ok**，0 FAIL，62.87s |
| 竞态 | `go test -race -count=1 ./...` | 最终 **23/23 包 ok**，0 data race，80.78s；首轮曾 2 个测试失败（§3） |
| 构建 | `go build -trimpath -o dist/crestload.exe ./cmd/crestload` | PASS（3.01s） |
| 交叉构建 | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ...` | PASS（2.64s） |

测试规模：Go 测试文件 182 个；本次 `go test` 覆盖 23 个包。

### 2.2 覆盖率（由 `node scripts/harness/check-all.mjs` 的 coverage/ui 组执行）

- **Go**：150 个文件，10307/10307 statements = **100.0%**；`go tool cover -func` 910 个函数全部 100%，阈值 100% 且 exceptions 为空。
- **前端**：`web/static/js` 26 个文件，lines/branches/functions/statements **四维 100%**（9549/9549、4057/4057、542/542、9549/9549），无例外。
- 结论：覆盖率门禁本身达标；但 *覆盖率 100% 未阻止* §5.1 的渲染转义缺陷（覆盖到语句 ≠ 断言到正确文本），这是覆盖率的典型盲区。

### 2.3 `scripts/check.ps1`（最终空载复跑，权威结果）

    == gofmt ==            PASS
    == go vet ==            PASS
    == go test ==           23/23 ok
    == go test -race ==     23/23 ok
    == build ==             PASS
    == cross build (linux/amd64) == PASS
    all checks passed       exit=0

首轮 `check.ps1` 在 `go test -race` 阶段失败（同一 flaky 测试），脚本 fail-fast 导致 build/cross 未执行；随后单独验证 build/cross 均 PASS，最终复跑全绿。

### 2.4 E2E（`scripts/e2e.ps1`，PowerShell 7）

真实二进制级 E2E 退出码 **0**，关键断言：

| 环节 | 结果 |
|---|---|
| 启动 `serve` + host API | health=ok、series 正常 |
| 脚本 CRUD + 服务端校验 | PASS（返回 hash） |
| v1 YAML 运行 + 报告 | qps=422.3、reqs=851、TPS/QPS/状态码/四段分解/validity 存在 |
| v2 场景（endpoints + 加权事务） | qps=13244.6、tps=10607、事务名 browse,checkout |
| CLI 阈值门禁 | 通过 0 / 失败 99 / abort 108，JUnit 生成 |
| 开环执行器 | scheduled=188，profile 回显 |
| dataset CSV | qps=2666.1 |
| Starlark hooks + summary 产物 | PASS（summary.md 生成） |
| HAR 导入 + `--print-plan` | PASS |
| Prometheus 目标指标（不可达地址） | errors≥1 且不影响退出码 |
| /metrics、report.html、compare、export.zip | PASS（zip 7222 B） |
| 重启后历史 | 2 个 run 仍在 |

> 说明：以 `powershell.exe`（Windows PowerShell 5.1）调用该脚本时，阈值失败用例的预期 stderr（`error: threshold failed...`）会被 EAP=Stop 当成终止错误，导致脚本在预期退出码 99 之前假失败。改用文档中的 `.\scripts\e2e.ps1`（PowerShell 7）后通过。见 §5.6。

## 3. Flaky（门禁假阴性）证据

同一命令、零源码改动，4 次全量套件运行中 2 次失败；两次失败均指向同一批“实时节拍”测试：

| 失败测试 | 证据 | 断言 |
|---|---|---|
| `TestArrivalRateSchedulesIterations`（`internal/engine/arrival_test.go:23`） | gates 轮：`scheduled = 35, want about 100`（断言区间 50–160）；harness 轮：`scheduled = 48` | 100/s 目标、1s 窗口实际只调度 35–48 次 |
| `TestKafkaAdaptersWithKfake`（`internal/proto/kafka_adapters_test.go:83`） | `records = []` | 3s 内 Poll 返回空 |

- 隔离复跑：`go test -race -count=3 -run '^TestArrivalRateSchedulesIterations$'` → PASS 3/3；`TestKafkaAdaptersWithKfake` → PASS 3/3。
- 全量复跑：`go test -race -count=1 ./...` → PASS 23/23；harness 第二次 7/7 PASS。
- 触发条件：验证代理并发执行（`go test -race` + 覆盖率 `go test` + 本机 UI/压测服务同时运行），CPU 争用下实时 sleep/轮询计数偏低。
- 风险：CI 若并行跑多个门禁或共享 runner，会产生假红；建议修复测试确定性（§7-1）。

## 4. 浏览器 UI 测试

方法：DSH agent 浏览器（CDP）真实交互 + 无障碍树断言 + 截图取证。截图存于 [docs/screenshots/2026-11-27-ui](../screenshots/2026-11-27-ui/)。

| # | 页面/流程 | 验证内容 | 结果 | 证据 |
|---|---|---|---|---|
| 1 | 首页 `#/` | 布局、导航、API 连接、脚本选择、表单填写、2 张压测机曲线、阈值/负载模型折叠面板 | PASS | [01-home-dark.png](../screenshots/2026-11-27-ui/01-home-dark.png) |
| 2 | 首页 → 启动压测 | 选中 v2 场景、base_url、users/duration → 自动跳转运行页 | PASS | 运行页 URL/实时数据 |
| 3 | 运行页 `#/runs/{id}` | SSE 实时 9 张图（业务 4 + 压测机 5）、KPI、预检信息、报告/导出入口 | PASS | [02-run-live.png](../screenshots/2026-11-27-ui/02-run-live.png) |
| 4 | 报告页 `#/report/{id}` | 9 张静态图、有效性/容量卡片、请求/事务/错误 tabs、状态码分布（200 x98838 / 201 x14190）、运行配置 | PASS（**缺阈值展示**，见 §5.3） | [03-report-spa.png](../screenshots/2026-11-27-ui/03-report-spa.png) |
| 5 | 自包含 HTML 报告 | 结论/关键指标/SVG 趋势/阈值表/容量点/请求表（含 P99.9）/事务表/延迟分解/状态码；阈值 PASS 与 FAIL 两种 | PASS | [04-report-html-pass.png](../screenshots/2026-11-27-ui/04-report-html-pass.png)、[05-report-html-threshold-fail.png](../screenshots/2026-11-27-ui/05-report-html-threshold-fail.png) |
| 6 | 阈值失败端到端 | 首页阈值输入 `qps > 999999` → 运行 → API passed=false、HTML 报告“门禁失败（1/1 条阈值未通过）”、阈值表 FAIL | PASS | 同上 |
| 7 | 历史 `#/history` | 汇总卡、筛选/搜索、行操作（报告/导出/删除）、多选对比 | PASS | [09-history.png](../screenshots/2026-11-27-ui/09-history.png) |
| 8 | 历史 → 对比 | 勾选 2 个运行 → “对比选中 2” → 跳转 `#/compare/a/b` | PASS | [10-compare-light.png](../screenshots/2026-11-27-ui/10-compare-light.png) |
| 9 | 对比页 | 5 项指标差异、改善/回归/持平徽章、交换方向、运行标识 | PASS（面包屑缺陷，见 §5.4） | 同上 |
| 10 | 场景列表 `#/scenario` | 列表、新建/导入入口 | PASS | — |
| 11 | 场景构建器 | 事务/接口/连接/场景设置四区；拖拽组件与步骤排序；场景概览权重；场景 JSON；客户端预检通过；服务端校验通过 | PASS | [06-scenario-builder-transactions.png](../screenshots/2026-11-27-ui/06-scenario-builder-transactions.png)、[07-scenario-builder-endpoints.png](../screenshots/2026-11-27-ui/07-scenario-builder-endpoints.png) |
| 12 | 场景构建器错误路径 | 默认超时改为 100000000 → 服务端校验失败（defaults.timeout_ms must be between 100 and 300000）、红色错误、未保存标记、失败 toast | PASS（客户端预检未拦截，见 §5.7） | 同会话截图 |
| 13 | 脚本列表/编辑器 `#/scripts` | 列表、搜索、编辑器打开、服务端校验通过（流程 2/任务 2/请求 4/事务 2） | **FAIL（显示缺陷，见 §5.1）** | [13-script-editor-escaped-quotes.png](../screenshots/2026-11-27-ui/13-script-editor-escaped-quotes.png) |
| 14 | 压测机 `#/host` | 10 张图（3 仪表盘 + 7 趋势）、健康告警横幅（CPU>90%）、Windows load N/A、1m/5m/15m 范围 | PASS | [08-host-page.png](../screenshots/2026-11-27-ui/08-host-page.png) |
| 15 | 中止运行 | 运行中点“中止” → 二次确认弹窗 → 确认 → 状态“已中止”、toast、API status=aborted、报告 validity=false 并给出原因 | PASS | [12-run-aborted.png](../screenshots/2026-11-27-ui/12-run-aborted.png) |
| 16 | 深浅主题 | 一键切换，首页/对比页均正常渲染 | PASS | [11-home-light.png](../screenshots/2026-11-27-ui/11-home-light.png) |

**未覆盖**：视口 1024/390 响应式断点、浏览器 console error 捕获、真实移动端触控、屏幕阅读器语义回归（工具限制，见 §8）。

## 5. 缺陷与问题清单

### 5.1 【P1】脚本编辑器 HTML 双重转义：代码显示为转义实体，编辑后保存会写入损坏内容

- 现象：打开 YAML 编辑器，所有双引号显示为字面量转义实体（`&quot;`，截图 13）；无障碍树中 textarea 的 value 也含转义实体。
- 根因：`html` 模板已经自动转义插值（[format.js](../../web/static/js/format.js#L33-L51) `renderInterpolation`），页面又显式包了一层 `escapeHTML`：[scripts.js:284](../../web/static/js/pages/scripts.js#L284) `<textarea ...>escapeHTML(draft.content)</textarea>`。
- 复现（node + jsdom，实测）：`html` 渲染出 `{&amp;quot;endpoints&amp;quot;...}`，浏览器解析后 textarea.value 含 `&quot;`（≠ 原文）。
- 影响：**编辑器不可正常阅读**；用户只要输入任意字符，`draft.content = input.value` 即变脏，保存会把转义实体写回，服务端校验失败或保存坏 YAML（数据损坏风险）。
- 同类反模式共 **11 处**：模板内 `escapeHTML(...)`（scripts.js:266/284/395/427/435，home.js:387，host.js:101/409/466，report.js:287，run.js:586）；textarea 与属性/标题类插值会直接暴露。
- 修复建议：模板内删除多余的 `escapeHTML`（保留 html 自动转义）；textarea 改为先创建元素再赋 `.value`；补 jsdom 回归断言：渲染后 `textarea.value === 原始内容`、页面文本不含转义实体。

### 5.2 【P1】两个实时节拍测试 flaky，导致门禁假红

见 §3。建议：为到达率调度引入可注入时钟/手动 tick（`arrival.go` 已按 10ms tick，可将 tick 源接口化）；放宽/稳定测试断言；CI 门禁串行执行，另设 `-count=5` 稳定性 job。

### 5.3 【P2】控制台报告页不显示阈值门禁结果（与 HTML 报告不一致）

- 事实：`#/report/{id}` 只有 业务汇总/压测机系统/请求事务 tabs/运行配置/脚本快照；`report-insights.js` 只渲染 validity/steady/capacity/target/groups，**无 thresholds**（前端源码 grep 无“阈值/门禁”渲染）。
- 对比：自包含 `report.html` 有“门禁失败（1/1 条阈值未通过）”与阈值明细表（PASS/FAIL），API/JSON 也有。
- 影响：CI 门禁用它在控制台看不到门禁结论，必须导出 HTML 或读 JSON；体验割裂。
- 建议：报告页增加“门禁”卡片/表格（复用 `report-insights.js` 纯视图模型），失败时置顶红色提示。

### 5.4 【P2】对比页面包屑显示“未找到页面”

- 根因：[app.js:41-56](../../web/static/js/app.js#L41-L56) `crumbFor` 未处理 `/compare/:a/:b`，落到默认分支“未找到页面”，页面标题随之错误。
- 建议：增加 `if (path.startsWith('/compare/')) return '运行对比';` 并在 `app.test.js` 断言。

### 5.5 【P2】容量卡片的 SLO 文案在“仅失败率阈值”时显示 SLO P95 0 ms

- 事实：v2 场景阈值 = qps + failure_rate + transaction p95，容量卡片显示 “SLO P95 0 ms”，HTML 报告写“在 p95 ≤ 0.0ms、失败率 ≤ 1.00% 的 SLO 下…”。
- 根因：`capacitySLO`（[capacity.go](../../internal/report/capacity.go#L24-L45)）只在存在 latency_request_p95 阈值时设置 P95MS，但卡片/HTML 无条件渲染 p95 子句（[report-insights.js:41](../../web/static/js/report-insights.js#L41)、html 报告同）。
- 影响：SLO 表述失真（0ms 不可能达成），易误读容量结论。
- 建议：SLO 子句按实际阈值动态生成；无延迟 SLO 时省略。

### 5.6 【P2】`scripts/e2e.ps1` 在 Windows PowerShell 5.1 下必然假失败

- 根因：脚本 `$ErrorActionPreference='Stop'`，对 `& $exe ... *> $null` 的原生命令 stderr 重定向在 PS5.1 转为 NativeCommandError；阈值失败/abort 用例**故意**向 stderr 打印并返回 99/108，因此在断言退出码前就抛错。
- 证据：PS5.1 调用在 “== CLI threshold gate ==” 处失败；PowerShell 7 调用同脚本全绿（exit 0）。
- 建议：脚本顶部检测 `$PSVersionTable.PSVersion.Major -ge 7`，或改用 Start-Process 捕获退出码，或设置 `$PSNativeCommandUseErrorActionPreference = $false`；README/AGENTS 明确要求 pwsh。

### 5.7 【P3】场景构建器客户端预检与服务端校验不一致

- 现象：默认超时设 100000000 时卡片仍显示“客户端预检 通过”，点击“校验”后服务端才报 defaults.timeout_ms must be between 100 and 300000。
- 根因：`scenario-validate.js` 只校验 endpoint 级 `timeout_ms`（`checkCommonEndpoint`），未覆盖 `defaults.timeout_ms`。
- 建议：补齐 defaults 级校验，与服务器使用同一份 limits。

### 5.8 【P3】报告页宽表在 1600px 视口横向截断、单词折断

- 现象：请求表 13 列在 1600px 下出现横向滚动，右侧“流量（入/”列被裁切，`health` 被折成 hea/lth。
- 建议：横向滚动容器收口 + 列优先级/紧凑模式；在 1024/390 视口做回归（仓库声称已测，本次工具无法改视口，未复验）。

### 5.9 【P3】场景构建器/列表的协议范围与后端能力不一致

- 现状：构建器与列表文案只列 HTTP/WebSocket/MySQL/ClickHouse/Kafka（v1.2 规格范围）；M8 新增的 gRPC/PostgreSQL/Redis/MQTT/RocketMQ 只能手写 YAML。
- 判定：规格如此且 TD-017 已登记，不算缺陷；但“M8 已完成”与 UI 可配置范围并存会误导用户。
- 建议：构建器增加新协议（至少只读展示/导入），或在 UI 明示“新协议请用 YAML/导入”。

### 5.10 【P3】文档虚高/过期（审计汇总，逐条可复核）

| # | 文档声明 | 实际 |
|---|---|---|
| 1 | README/PRODUCT_SENSE：“无 CSV 参数化、无 gRPC” | M5/M8 已实现 dataset 与 gRPC |
| 2 | v1.1-contract：“ReportSchemaVersion 保持 1” | 实际 =2（api.md 已更新） |
| 3 | docs/api.md：SSE `event: warning` | control 未发布该事件 |
| 4 | acceptance：“validity 六类原因” | 代码 5 类（metrics.md 也是 5 类） |
| 5 | acceptance：“p999 有 model/metrics 测试” | metrics 包无 P999 数值断言 |
| 6 | acceptance：“gRPC 二进制体积记录见下” | 全文无记录 |
| 7 | api.md 静态路由列表 | 缺 `#/host`、`#/compare/:a/:b`、`#/scripts/new` |
| 8 | README 项目结构/文档索引 | 缺 dataset/report/threshold/importer/targetmetrics 与 load-model/datasets/reporting/observability/importing |
| 9 | thresholds.md 退出码“2=用法错误” | run 子命令 flag/parse 错误实际经 exitOnErr 返回 1 |
| 10 | exec plan M0“manager.go 570→464、collector.go 780→388” | 实测非空行 488/403（仍合上限，数字过期） |
| 11 | tech-debt TD-004 “c8 20/20 文件” | 当前 26 文件 |
| 12 | product-specs 引用“exec plan 第 13 节” | 对应计划无第 13 节 |
| 13 | load-model.md“报告 config.profile 回显实际 profile” | legacy 配置下 profile 为 nil，不回显 |

- 影响：QUALITY_SCORE 的 docs=A 与“全部门禁全绿”描述不可直接采信；接手者会被误导。
- 建议：按本清单做一次文档真相校对，并在 CI 增加文档新鲜度检查（已有 check-docs.mjs，可加“文档提到的 CLI/路由/字段必须存在”的交叉规则）。

### 5.11 环境/流程问题

- 工作区 245 项改动未提交（master 最后提交 61fc1b0），无回滚点与提交粒度。
- 运行环境存在 09:03 启动的遗留 crestload 进程（8089）；验证前应清理，避免端口/指标干扰。
- 本轮 3 个验证代理并发执行，直接触发 §3 flaky；正式门禁应串行。

## 6. 目标实现核对（M0–M9 + v1.1/v1.2）

审计结论：**未发现只有文档、没有代码的里程碑**；下列为“实现 + 测试 + 文档”核对摘要（完整逐项证据见审计输出）。

| 里程碑 | 状态 | 关键证据 |
|---|---|---|
| M0 地基/报告 schema v2/文件预算 | 已实现 | 新增 5 包登记；ReportSchemaVersion=2 + v1 兼容单测；无源文件 >500 行（manager.go 488、collector.go 403） |
| M1 阈值门禁 | 已实现 | internal/threshold、control abort、CLI 退出码 0/99/108、JUnit、ZIP thresholds.csv；UI 编辑器（报告页展示缺，见 §5.3） |
| M2 负载模型 | 已实现 | 四执行器、stage 增减/退坡/graceful、开环 dropped/lag、legacy 等价；UI 阶段表编辑器 |
| M3 口径与有效性 | 已实现 | p99.9、四段分解、状态码分布、warmup/steady、validity、容量点；报告洞察卡片 |
| M4 报告/对比/输出 | 已实现 | HTML 报告（无 script）、capacity、compare + --fail-on-regression、raw JSONL/CSV、GET /metrics |
| M5 数据与编排 | 已实现（UI 部分缺口） | datasets 四模式三 cycle、group、custom metrics、setup/teardown、summary 产物；构建器 datasets 编辑未做（TD-017） |
| M6 网络保真 | 已实现（1 处测试缺口） | gzip/代理/CA/mTLS/DNS/多 base_url；TLS 会话复用仅配置无断言 |
| M7 导入与调试 | 已实现 | HAR/OpenAPI/cURL、--print-plan、--iterations |
| M8 协议扩展 | 已实现（真实服务靠 env 门控） | gRPC/PostgreSQL/Redis/MQTT/RocketMQ + SQL/NoSQL 编译与引擎测试；MQTT QoS2 未做（TD-015） |
| M9 目标端观测 | 已实现 | Prometheus 采样、报告/HTML 目标指标表、失败计数不影响退出码 |
| v1.1 host 契约/SSE | 已实现 | host API/stream、point 事件、深拷贝/裁剪单测 |
| v1.2 多协议构建器 | 已实现 | 5 协议/3 连接/加权事务/四区/导入导出/拖拽；验收故事成立 |

## 7. 优化建议（按优先级）

1. **修复 flaky 测试（最高优先）**：到达率调度改可注入时钟/手动 tick，Kafka kfake 消费断言改 eventually 轮询并给出诊断；CI 门禁串行；新增 `go test -race -count=5 ./internal/engine ./internal/proto` 稳定性任务。收益：消除 CI 假红，恢复“门禁 = 可信信号”。
2. **修复 html 双重转义（P1）**：删除 11 处模板内 escapeHTML；textarea 用 .value 赋值；jsdom 测试断言 textarea.value === content 且渲染文本不含实体。收益：修复编辑器不可读 + 防数据损坏。
3. **报告页门禁卡片（P2）**：SPA 报告增加阈值表/失败置顶，与 HTML 报告对齐；历史页增加“门禁”列/筛选。收益：门禁结论在控制台可见。
4. **文档真相校对 + 门禁（P2）**：按 §5.10 更新 README/PRODUCT_SENSE/v1.1-contract/api.md/acceptance/QUALITY_SCORE/tech-debt；check-docs.mjs 增加“文档提到的 CLI/路由/字段必须存在”的交叉检查。收益：QUALITY_SCORE 可被信任。
5. **E2E 可移植性（P2）**：脚本强制/检测 PowerShell 7 或改用 Start-Process 捕获退出码；README/AGENTS 写明。收益：避免 CI/本地假失败。
6. **对比面包屑 + SLO 文案 + 客户端校验（P2/P3）**：crumbFor 加 compare；容量 SLO 动态文案；defaults.timeout_ms 客户端校验。收益：消除低级 UI 误导。
7. **提交与发布流程**：245 项改动按 M0–M9 拆逻辑提交并打 tag；CI 加 Windows+Linux 双跑；每次交付留存 check.ps1/check-all 日志作为证据。收益：可追溯、可回滚。
8. **性能/容量复验**：本轮为功能测试，且机器同时跑 3 个验证代理，acceptance A9 的 QPS/RSS 数字不可作为本次结论；建议空载机器执行固定压测矩阵（10/100/1000 VU + 开环），记录硬件基线。收益：容量结论可复现。
9. **UI 细节与 a11y**：报告宽表响应式/列策略；构建器未命名的“添加接口”combobox 补 label；表格首列 sticky；深浅主题对比度抽查。收益：长会话可用性与可访问性。
10. **场景构建器协议/数据集扩展（TD-017/TD-010）**：至少支持新协议只读展示与 datasets/thresholds/profile 编辑，或显式引导 YAML。

## 8. 测试局限

- 响应式断点（1024/390）与 console error 未能在本工具下验证（浏览器 lane 未暴露视口控制/console 读取）；依赖仓库既有 UI 单测与历史验收。
- 真实外部服务（MySQL/ClickHouse/Kafka/PostgreSQL/Redis/MQTT/RocketMQ/gRPC server/真实 Prometheus）未接入，仅验证驱动/seam/假服务层。
- 长稳/浸泡/高并发性能未测（本轮为功能测试；且并发验证代理造成 CPU 争用）。
- 审计对 M0–M9 的“实现证据”为代码/测试/文档三方静态核对 + 本报告动态门禁，不覆盖业务语义正确性（如真实 broker 语义）。

## 9. 附录：命令与证据

    # 工具链
    . .\scripts\env.ps1

    # 门禁（最终空载）
    & .\scripts\check.ps1                         # exit=0，全阶段 PASS
    # 覆盖率 / 静态检查（Node）
    & "<node>" scripts/harness/check-all.mjs         # 7/7 PASS（第二次）
    # E2E（PowerShell 7）
    & .\scripts\e2e.ps1                            # exit=0，E2E PASS

    # flaky 取证
    go test -race -count=3 -run '^TestArrivalRateSchedulesIterations$' ./internal/engine
    go test -race -count=3 -run '^TestKafkaAdaptersWithKfake$' ./internal/proto

- 证据日志（临时，非仓库）：
  - %TEMP%\crestload-gateA-20261127-105207\check.log、%TEMP%\crestload-gateA-race2-20261127-105721\race2.log
  - %TEMP%\harness-check.log、%TEMP%\harness-check-run2.log
  - %TEMP%\crestload-check-final-342a23c450bf44588d636b78b1f9feaa.log
  - %TEMP%\crestload-e2e-pwsh7-762ad6a4316b49d4a86c96145c44bd85.log
- UI 截图：[docs/screenshots/2026-11-27-ui/](../screenshots/2026-11-27-ui/)（13 张，覆盖上表）。
- 被测二进制：`dist/ui-test/crestload.exe`（本次源码构建，serve 127.0.0.1:18089，data-dir `dist/ui-test/data`）；目标 `examples/mockapi`（18080）。

---

**最终一句话**：M0–M9 与 v1.1/v1.2 的目标能力已实质交付，自动化门禁在空载下全绿、覆盖率达 100%；但交付前必须修复“双重转义导致编辑器内容损坏”的 P1 缺陷、消除两个 flaky 测试造成的门禁假红、并完成文档真相校对与改动提交，否则“全绿/全 A”的对外声明不成立。
