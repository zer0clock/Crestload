# gostress

**Go 单机高性能多协议压测工具**：Locust 式的使用体验，支持 HTTP/WebSocket/MySQL/ClickHouse/Kafka、
图形化场景构建、复杂事务、QPS/TPS 分离、脚本导入导出，并内置“压测机自身健康监控”，
避免把压测机瓶颈误判为服务端瓶颈。

![概览](docs/screenshots/home-dark.png)

![压测机监控](docs/screenshots/host-dark.png)

---

## 功能

- **单二进制**：Go 1.27.4，纯 Go 依赖，前端零构建内嵌，CGO_ENABLED=0 可构建。
- **高吞吐**：VU goroutine 池、连接复用、低分配热路径、1 秒聚合、SSE 推送。
- **多协议与图形化构建**：
  - 场景构建器（#/scenario）：图形化配置接口、连接、事务，支持导出/导入 v2 JSON。
  - WebSocket、MySQL 查询/执行、ClickHouse HTTP 查询、Kafka produce/consume；加权多事务压测。
- **复杂事务**：
  - YAML 声明式场景：加权 flow、顺序步骤、transaction、思考时间、JSON/Header/正则提取、状态/JSON/body 断言；v2 用 connections/endpoints/transactions。
  - Starlark 脚本：条件、循环、加权任务、VU 生命周期钩子、Token/Cookie 会话。
- **QPS / TPS 分离**：HTTP 请求吞吐与业务事务吞吐分别统计；成功/失败/生成端错误分别计数。
- **压测机可信度**：
  - 系统级监控：整机 CPU/每核、内存/swap、磁盘使用量与读写 IO、网络收/发、load average、进程 RSS/heap/goroutine/IO。
  - 运行时监控进程 CPU、GC 占比、调度延迟 P99、goroutine、堆/RSS。
  - 饱和时标记 generator_limited，看板红色横幅，报告明确提示结果不能用于判定服务端极限。
  - 预检：端口/句柄预算、DNS、数据目录、平台限制。
  - selftest 本机能力基线。
- **Web UI**：脚本管理（上传/编辑/服务端校验）、压测配置、实时看板、历史报告、ZIP 导出。
- **无鉴权、默认仅本机监听**；远程监听必须显式 --allow-remote。

## 快速开始

### 1. 安装仓库本地 Go 工具链（Windows，无需管理员）

```powershell
.\scripts\install-go.ps1
. .\scripts\env.ps1
go version
```

脚本把 Go 解压到 %LOCALAPPDATA%\gostress-toolchain，不修改系统 PATH。

### 2. 构建

```powershell
.\scripts\build.ps1
# 或
go build -o .\dist\gostress.exe .\cmd\gostress
```

### 3. 启动 Web UI

```powershell
.\dist\gostress.exe serve
# gostress dev
# web UI: http://127.0.0.1:8089
```

浏览器打开 http://127.0.0.1:8089 。数据默认写入 .\data\ 。

### 4. Headless 压测

先启动一个本地目标（用于演示/基准，另开终端）：

```powershell
.\dist\mockapi.exe --listen 127.0.0.1:8080
```

再运行：

```powershell
# 校验脚本
.\dist\gostress.exe validate -f .\examples\shop.yaml

# 100 VU / 每 VU 10 个并发
.\dist\gostress.exe run -f .\examples\shop.yaml --base-url http://127.0.0.1:8080 --users 100 --spawn-rate 100 --duration 30s

# 本机压测能力自检（目标在进程内，共享 CPU，仅作基线）
.\dist\gostress.exe selftest --users 100 --duration 10s
```

Starlark 示例：

```powershell
.\dist\gostress.exe validate -f .\examples\login.star
.\dist\gostress.exe run -f .\examples\login.star --base-url http://127.0.0.1:8080 --users 20 --spawn-rate 20 --duration 30s
```

> 注意：不同示例使用不同 API 前缀，examples/mockapi 同时提供 /api/* 与 /v1/* 两套演示接口。

## Web 页面

| 路由 | 说明 |
|---|---|
| #/ | 压测配置：脚本、base_url、users/spawn_rate/duration、高级 HTTP、变量、seed |
| #/scenario | 图形化场景构建器：事务/接口/连接/设置、校验、导出/导入、一键压测 |
| #/scripts | 脚本管理：列表、编辑（行号）、上传、导出、校验、示例、删除 |
| #/runs/{id} | 实时看板：QPS/TPS 分卡、P95/P99、请求/事务/错误表、5 张 SVG 图、健康横幅、停止/中止 |
| #/host | 压测机系统监控：CPU/内存/磁盘/网络/IO/进程，1m/5m/15m 趋势，无需启动压测 |
| #/history | 历史记录、报告、导出 ZIP、删除 |
| #/report/{id} | 结束报告：图表、表格、配置、环境、健康事件 |

前端为原生 ES Modules + 手写 SVG，无 CDN、无构建步骤，由 go:embed 内嵌。

## 指标口径（必须区分）

- **QPS**：目标侧有效 HTTP 请求吞吐 = (success + target_error) / elapsed；生成端错误不计入。
- **TPS**：业务事务吞吐 = (success_transactions + target_error_transactions) / elapsed。
- **generator_error**：压测机本地端口/句柄等资源错误，单列并排除在目标 QPS/TPS 失败率之外。
- 若 flow 没有显式 transaction，整个 flow 迭代记一个自动事务 flow:<name>。
- 延迟为客户端观测的完整请求/事务墙钟时间，详见 [docs/metrics.md](docs/metrics.md)。

## 项目结构

```
cmd/gostress          CLI: serve/run/validate/selftest/version
internal/api          REST + SSE + 静态资源
internal/control      单 active run 状态机、报告落盘
internal/engine       VU、spawner、YAML 执行器、事务、协议 Host 指标
internal/proto        WebSocket/MySQL/ClickHouse/Kafka 驱动与连接资源
internal/scenario     YAML IR/解析/校验/模板/断言、v2 连接/接口/事务编译
internal/script       Starlark 运行时
internal/metrics      计数、HDR、1s 序列、快照
internal/health       runtime/metrics 进程健康监控、预检
internal/hostmon      系统级 CPU/内存/磁盘/网络/IO 采样、主机健康、预检
internal/platform     Windows/Unix 资源上限
internal/store        脚本与运行记录文件存储
internal/runtime      YAML/Starlark 编译适配
web/static            零构建前端
examples/             示例脚本与 mockapi
docs/                 场景/脚本/指标/API/运维/基准文档
```

## 文档索引

- [场景 YAML 语法（含 v2）](docs/scenarios.md)
- [多协议连接与接口语义](docs/protocols.md)
- [Starlark API](docs/scripts.md)
- [指标与健康口径](docs/metrics.md)
- [REST API / SSE](docs/api.md)
- [架构](docs/architecture.md)
- [运维手册](docs/operations.md)
- [性能基线](docs/benchmarks.md)
- [内部包契约](docs/internal-contracts.md)
- [v1 验收记录](docs/acceptance.md)
- [v1.1 UI 设计说明](docs/ui-design.md)
- [v1.1 内部与前端契约](docs/v1.1-contract.md)

## 测试与质量

```powershell
.\scripts\test.ps1     # go test ./...
.\scripts\check.ps1    # gofmt + vet + test + race(若本机有 gcc) + build
.\scripts\e2e.ps1      # 启动服务，脚本/运行/报告/导出/重启历史的二进制级 E2E
```

本机无 gcc 时 -race 不可用；仓库外可用便携 w64devkit（见 [docs/operations.md](docs/operations.md)）。
Agent 开发入口见 [AGENTS.md](AGENTS.md) 与 [ARCHITECTURE.md](ARCHITECTURE.md)；知识库索引见
[docs/README.md](docs/README.md)。

~~~powershell
node scripts/harness/check-all.mjs   # 分层/文件大小/日志/文档/Go 100%/前端测试门禁
~~~

## 已知限制

- 初版为单机单进程；单目标 HTTP/1.1 并发连接受 Windows 临时端口（本机约 16,384）限制；更大并发需 v2 分布式/多源 IP。
- 不兼容直接运行 Locust/Python locustfile.py；使用 YAML 或 Starlark。
- 无开放环恒定 QPS、CSV 参数化、gRPC、鉴权（v1.1+ 路线）；WebSocket/MySQL/CK/Kafka 已支持。
- 多协议不支持 mTLS/Kerberos/自定义 CA；Kafka 仅 produce/consume。
- Web UI 无鉴权，默认只监听 127.0.0.1；**不要直接暴露公网**。
- Starlark 解释器有 CPU 开销；极限吞吐优先 YAML（健康监控会暴露脚本开销）。

## License

未指定许可证；使用前请与仓库所有者确认。
