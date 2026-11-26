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

## 测试命令与结果

```powershell
.\scripts\check.ps1
# gofmt / vet / go test / go test -race / build / linux cross build：全部通过

.\scripts\e2e.ps1
# E2E PASS：脚本→启动 run→实时快照→report→export.zip→重启后历史仍在

.\dist\gostress.exe selftest --users 100 --duration 10s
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
3. **pprof 未内置**：v1 未提供 --pprof flag；性能分析可通过 go test/benchmark 或 v1.1 增加。
4. **Linux 仅交叉编译**：本机无 Docker/WSL，未在 Linux 运行时验收；v1.1 补 Linux CI/运行验证。
5. **未做分布式/开放环/CSV/gRPC/鉴权**：均在 v1 计划中明确为非目标。
6. **race 依赖本机 gcc**：check.ps1 检测不到 gcc 时会跳过并提示；本机使用仓库外便携 w64devkit 验证通过。


---

## v1.1 验收：前端重做 + 压测机资源监控（2026-11-26）

| ID | 状态 | 证据 |
|---|---|---|
| U1 新视觉 | 通过 | Mission Control shell：左侧 sidebar + 顶栏 + 深/浅主题 + 内联图标 + 新设计令牌；无外部字体/CDN；截图 docs/screenshots/home-dark.png、home-light.png。 |
| U2 实时图表 | 通过 | 首页 2 个压测机迷你图；运行页 9 个 ECharts（4 业务 + 4 系统 + 1 gauge）；1Hz；CDP 检查 canvas 全部非空（painted 9/9）。 |
| U3 压测机页面 | 通过 | #/host 无需运行；实时 CPU/内存/磁盘/网络/IO/进程；1m/5m/15m；7 图 + 3 gauge；真实 host API 联调通过。 |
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
