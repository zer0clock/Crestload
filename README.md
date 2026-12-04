<p align="center"><img src="web/static/images/crestload-icon.png" alt="Crestload" width="104" height="104"></p>
<h1 align="center">Crestload</h1>
<p align="center">单机多协议压测 · 图形化场景编排 · 实时监控与离线报告</p>
<p align="center"><a href="#快速开始">快速开始</a> · <a href="docs/README.md">完整文档</a> · <a href="docs/protocols.md">协议支持</a> · <a href="docs/docker.md">Docker 部署</a> · <a href="docs/api.md">REST / SSE API</a></p>

Crestload 是用 Go 编写的单机压测工具，将命令行、Web 控制台和压测引擎打包进一个二进制。
你可以在浏览器中配置场景，也可以用 YAML 或 Starlark 编排业务流程，通过 CLI 接入自动化测试。
运行时同时观察目标请求与压测机资源，帮助判断吞吐下降来自目标服务还是负载生成端。

适用场景：上线前的容量验证、协议链路回归、CI 中的性能门禁，以及“到底是服务慢还是压测机慢”的现场排查。

<p align="center"><img src="docs/screenshots/2026-12-04-server/home.png" alt="Crestload 控制台概览" width="100%"></p>

## 目录

- [为什么用 Crestload](#为什么用-crestload)
- [核心能力](#核心能力)
- [支持的协议](#支持的协议)
- [前置要求](#前置要求)
- [快速开始](#快速开始)
- [部署](#部署)
- [Web 控制台](#web-控制台)
- [命令行与 CI](#命令行与-ci)
- [如何读懂结果](#如何读懂结果)
- [数据与安全](#数据与安全)
- [开发与验证](#开发与验证)
- [仓库结构](#仓库结构)
- [常见问题](#常见问题)
- [文档与边界](#文档与边界)
- [贡献](#贡献)
- [许可证](#许可证)

## 为什么用 Crestload

- **单二进制、零外部依赖**：Web 资源与 ECharts 本地内嵌，运行不需要 Node.js、数据库或 CDN。
- **两端一起看**：目标侧 QPS / TPS / 延迟与压测机 CPU、内存、磁盘、网络分开统计，生成端饱和时显式标记 `generator_limited`。
- **一个场景跨协议**：同一份 YAML 里串联 HTTP、WebSocket、gRPC、SQL、消息队列步骤，支持事务加权与嵌套。
- **可交付、可门禁**：独立 HTML 报告、JUnit XML、逐请求 JSONL / CSV；阈值校验与退出码可以直接卡住 CI。

## 核心能力

- **场景编排**：图形化配置连接、接口和事务；支持步骤排序、加权事务、变量提取、断言、思考时间和 CSV 参数化。
- **脚本与导入**：YAML 声明式场景、Starlark 条件与循环；HAR / OpenAPI / cURL 导入；执行计划预览与迭代次数调试。
- **负载模型**：固定或分阶段 VU、固定或分阶段到达率；开环模型记录调度数、丢弃数与迭代延迟。
- **实时观测**：分别统计 QPS、TPS、延迟分位数和错误；整机 CPU、内存、磁盘、网络与进程资源分别展示。
- **结果交付**：历史筛选、分页、运行对比、批量导出；JSON、独立 HTML、JUnit XML、ZIP 和逐请求 JSONL / CSV。
- **自动化门禁**：阈值校验、提前中止、报告对比与退出码，可用于 CI 回归检查。
- **自包含部署**：Web 资源本地内嵌，运行无需 Node.js、CDN 或前端构建；支持 Windows、Linux、macOS 构建。

## 支持的协议

| 协议 | 当前支持 |
| --- | --- |
| HTTP / HTTPS | 请求、连接复用、代理、压缩、CA / mTLS、提取与断言 |
| WebSocket | 发送与接收、连接复用、独立目标地址 |
| gRPC | 一元调用、服务反射或本地 `.proto`、metadata、JSON 消息 |
| MySQL / PostgreSQL | 查询与执行、参数化请求 |
| ClickHouse | HTTP 查询 |
| Redis | RESP 命令、认证、数据库选择 |
| Kafka / RocketMQ | 生产与消费 |
| MQTT | MQTT 3.1.1、发布与订阅、QoS 0 / 1 |

各协议的配置字段与限制见 [协议文档](docs/protocols.md)。

## 前置要求

| 用途 | 要求 |
| --- | --- |
| 构建 | Go 1.27.4（`go.mod` 声明）；仓库脚本会把工具链固定到该版本 |
| 运行 | Windows 10+、Linux（amd64 / arm64）、macOS 12+；运行编译好的二进制无需 Go |
| 浏览器 | 支持 ES Modules 与 EventSource 的现代版本（Chrome、Edge、Firefox、Safari） |
| 端口 | 默认 `127.0.0.1:8089`，Web UI 与 REST / SSE API 共用 |
| 可选 | 竞态检测需要 C 编译器；Windows 二进制 E2E 需要 PowerShell 7；前端测试需要 Node.js 24 与 pnpm 10 |

## 快速开始

以下命令均在仓库根目录执行。

### Windows（PowerShell）

仓库提供不需要管理员权限的 Go 安装与构建脚本：

```powershell
.\scripts\install-go.ps1
.\scripts\build.ps1
.\dist\crestload.exe serve
```

工具链安装到 `%LOCALAPPDATA%\crestload-toolchain`，不修改系统 PATH。
已有对应 Go 版本时，也可以直接构建：

```powershell
go build -trimpath -o .\dist\crestload.exe .\cmd\crestload
.\dist\crestload.exe serve
```

### Linux / macOS

```bash
go build -trimpath -o ./dist/crestload ./cmd/crestload
./dist/crestload serve
```

构建脚本（`make build`、`scripts/build.ps1`）会用 `-ldflags` 写入版本号与提交号，
`crestload version` 可直接看到；手工 `go build` 时版本显示为 `dev`。

### 打开控制台

浏览器访问 [http://127.0.0.1:8089](http://127.0.0.1:8089)。
`serve` 默认只监听回环地址；绑定非回环接口必须显式加 `--allow-remote`，且没有任何内置鉴权。
脚本、运行记录和报告默认保存在当前目录下的 `data/`，可通过 `--data-dir` 修改。

### 运行第一个 CLI 场景

先在一个终端启动仓库自带的演示服务：

```bash
go run ./examples/mockapi --listen 127.0.0.1:8080
```

在另一个终端校验并运行示例。下面使用 Linux / macOS 路径，Windows 对应 `.\dist\crestload.exe`：

```bash
./dist/crestload validate -f examples/shop.yaml
./dist/crestload run -f examples/shop.yaml --base-url http://127.0.0.1:8080 --users 20 --spawn-rate 10 --duration 30s
```

该示例包含登录、商品浏览和结算流程。更多示例见 [examples](examples/)，
场景语法见 [YAML 场景](docs/scenarios.md) 和 [Starlark API](docs/scripts.md)。

## 部署

三种方式产出的都是同一个单二进制，按“是否服务器常驻、是否需要局域网访问”挑一种即可。

### Windows：便携版与安装包

| 产物 | 用法 |
| --- | --- |
| `dist\crestload.exe` | 便携版：双击，或在 PowerShell 里执行 `.\crestload.exe serve`，不需要安装 |
| `dist\Crestload-Setup-<version>.exe` | 安装包：用户级安装，带开始菜单 / 桌面快捷方式与卸载项，无需管理员 |

构建：

```powershell
.\scripts\build.ps1                            # 便携版 dist\crestload.exe
.\scripts\build-installer.ps1 -Version 1.2.0   # 安装包（需要 Inno Setup 6）
```

安装包默认装到 `%LOCALAPPDATA%\Programs\Crestload`，可选把 `crestload` 加入当前用户 PATH；
卸载走“设置 → 应用”或开始菜单里的卸载项。从开始菜单启动时，数据目录是 `%USERPROFILE%\Documents\data`。

### Linux：直接部署（二进制 + systemd）

不依赖容器，把二进制装成系统服务，适合长期常驻并采集宿主指标的压测机：

```bash
# 1) 开发机交叉编译
go build -trimpath -ldflags "-s -w" -o dist/crestload-linux-amd64 ./cmd/crestload

# 2) 上传并在服务器上安装（创建用户、数据目录、systemd 单元与内核参数）
scp dist/crestload-linux-amd64 root@<服务器>:/tmp/crestload
scp -r deploy root@<服务器>:/tmp/crestload-deploy
ssh root@<服务器> "sudo bash /tmp/crestload-deploy/install-linux.sh /tmp/crestload"

# 3) 验证
curl -fsS http://127.0.0.1:8089/api/v1/healthz
systemctl status crestload --no-pager
```

| 项目 | 路径 / 命令 |
| --- | --- |
| 二进制 | `/usr/local/bin/crestload` |
| systemd 单元 | `/etc/systemd/system/crestload.service` |
| 数据目录 | `/var/lib/crestload/data` |
| 日志 | `journalctl -u crestload -f` |
| 升级 | 覆盖二进制后 `systemctl restart crestload` |

默认只监听 `127.0.0.1:8089`。需要局域网访问时，把单元里的 `--listen` 改成 `0.0.0.0:8089` 并追加 `--allow-remote`，
再 `systemctl daemon-reload && systemctl restart crestload`；服务没有鉴权，必须放在反向代理或 SSH 隧道之后。
不想用 systemd 时，直接 `./crestload serve --data-dir /data` 放进 tmux 或 nohup 也可以。细节见 [运维手册](docs/operations.md)。

### Docker

```bash
docker compose up -d --build
docker compose logs -f crestload
```

默认发布宿主机 `8089` 端口，并将 `./data` 挂载到容器内。
**Web UI / API 没有内置鉴权：CLI 默认只监听本机，但 Compose 默认绑定所有网卡，请仅在可信网络使用。**
跨网络访问应配置受保护的反向代理或 SSH 隧道。环境变量、预构建镜像与 host 网络配置见 [Docker 部署](docs/docker.md)。

## Web 控制台

| 页面 | 入口 | 作用 |
| --- | --- | --- |
| 概览 | `#/` | 选择脚本、设置目标与负载、启动单次运行，右侧实时显示压测机资源 |
| 场景 | `#/scenario` | 图形化编排连接、接口与事务，配置加权、提取、断言、思考时间与 CSV 参数化 |
| 脚本 | `#/scripts` | 编辑并校验 YAML / Starlark，预览执行计划，按迭代次数调试 |
| 运行 | `#/runs/<run_id>` | 运行中的实时指标、当前事务与中止操作 |
| 历史 | `#/history` | 运行筛选、分页、对比与批量导出 |
| 压测机 | `#/host` | 主机 CPU、内存、磁盘、网络与进程资源趋势 |
| 报告 | `#/report/<run_id>` | 单次运行的指标、错误样本、阈值结果与导出 |
| 对比 | `#/compare/<run_a>/<run_b>` | 两次运行的指标差异与回归判断 |

界面是原生 ES Modules 加本地 ECharts，没有运行时构建步骤，深浅主题跟随本地偏好。
下面是 2026-12-04 在 Linux 服务器（Ubuntu 24.04，16 核）上完成部署验证后的界面截图：50 VU 混合请求压本机靶机，报告 QPS 14 万。

| 场景编排 | 脚本开发 |
| --- | --- |
| <img src="docs/screenshots/2026-12-04-server/scenario.png" width="100%"> | <img src="docs/screenshots/2026-12-04-server/scripts.png" width="100%"> |
| **历史与批量操作** | **压测机资源** |
| <img src="docs/screenshots/2026-12-04-server/history.png" width="100%"> | <img src="docs/screenshots/2026-12-04-server/host.png" width="100%"> |

单次运行报告：

<img src="docs/screenshots/2026-12-04-server/report.png" alt="运行报告" width="100%">

更早阶段的验证截图保留在 `docs/screenshots/` 的其它目录，部分仍是改名前的视觉，只作证据留档。

## 命令行与 CI

| 命令 | 用途 |
| --- | --- |
| `crestload serve` | 启动 Web UI 和 REST / SSE API |
| `crestload run` | 运行场景或脚本 |
| `crestload validate` | 校验场景；`--print-plan` 输出执行计划 |
| `crestload import` | 将 HAR / OpenAPI / cURL 转为场景 |
| `crestload compare` | 比较两份报告并检测回归 |
| `crestload selftest` | 测量本机生成能力基线 |
| `crestload version` | 查看版本与构建信息 |

`serve` 常用参数：

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--listen` | `127.0.0.1:8089` | 监听地址，Web UI 与 API 共用 |
| `--data-dir` | `./data` | 脚本、运行记录与报告的存放目录 |
| `--allow-remote` | 关闭 | 允许绑定非回环地址；无鉴权，仅在可信网络或反向代理后使用 |
| `--log-level` | `info` | `debug` / `info` / `warn` / `error` |
| `--pprof` | 关闭 | 仅回环的 pprof 地址，例如 `127.0.0.1:6060` |
| `--pprof-contention` | 关闭 | 额外采样 mutex / block 竞争，会增加每请求开销 |

`run` 常用参数：

| 参数 | 说明 |
| --- | --- |
| `--users` / `--spawn-rate` / `--duration` | 并发 VU、每秒启动数、运行时长（`0` 表示手动停止） |
| `--iterations` | 完成 N 次迭代后停止，用于调试 |
| `--executor` / `--stage` | 固定或分阶段 VU / 到达率，`--stage 200,30s` 可重复 |
| `--base-url` / `--ws-base-url` / `--base-urls` | 覆盖目标地址；`--base-urls` 支持加权多目标 |
| `--threshold` | 门禁表达式，例如 `failure_rate<0.01`，可重复 |
| `--report` / `--report-html` / `--report-junit` | 导出报告 JSON、独立 HTML、JUnit XML |
| `--out jsonl:PATH` / `--sample-rate` | 逐请求原始样本与采样率 |
| `--env KEY=VALUE` / `--var KEY=VALUE` | 注入模板环境变量与运行变量 |
| `--pprof` | 单次运行的 pprof 监听，仅回环 |

完整参数与默认值见 `crestload run -h` 的输出，命令总览用 `crestload help`；负载模型见 [负载模型](docs/load-model.md)。

在 CI 中检查失败率并生成 JUnit 报告：

```bash
./dist/crestload run -f examples/shop.yaml --base-url http://127.0.0.1:8080 --users 20 --duration 30s --threshold "failure_rate<0.01" --report-junit dist/junit.xml
```

退出码：`0` 成功、`1` 执行错误、`2` 参数错误、`99` 阈值未通过、`108` 阈值触发提前中止。
详细规则见 [阈值与 CI](docs/thresholds.md)、[报告与对比](docs/reporting.md)。

## 如何读懂结果

- **QPS**：目标请求吞吐，计入成功和目标侧错误；生成端资源错误单列。
- **TPS**：完成的业务事务吞吐；一个事务可以包含多个请求，不能与 QPS 混用。
- **延迟**：客户端观测的请求 / 事务耗时，提供分位数与 HTTP 阶段诊断。
- **生成端健康**：压测机饱和时会标记 `generator_limited`；此时结果不能直接视为服务端容量上限。

进程内 `selftest` 的目标与压测引擎共享 CPU，只适合做本机基线。
容量结论需要结合目标侧指标、网络条件与生成端资源判断，详见 [指标口径](docs/metrics.md) 和 [可观测性](docs/observability.md)。

## 数据与安全

- **目录结构**：`--data-dir` 下 `scripts/` 保存脚本副本（`scr_` 前缀）、`runs/<run_id>/` 保存 `meta.json`、`report.json`、`script.txt` 与逐次快照，`tmp/` 是写入中间态。
- **报告含什么**：报告会保留脚本全文、目标地址、连接配置与错误样本；用 `--env` 注入的口令可能出现在请求与错误信息里。分享或提交前请先检查内容。
- **没有内置鉴权**：默认只监听回环地址；向局域网开放必须显式 `--allow-remote`。Compose 默认映射到所有网卡，只应部署在可信网络。
- **仓库卫生**：`.gitignore` 已排除 `data/`、`output/`、运行日志与归档、证书私钥、`.env` 等本地产物；提交前执行 `git status --short --ignored=matching`，确认没有运行数据或凭据进入版本库。

威胁模型与已知边界见 [安全说明](docs/SECURITY.md)。

## 开发与验证

前端使用原生 ES Modules 和本地 ECharts，生产构建不需要 npm 或 pnpm。
开发时运行前端测试需要 Node.js 24 与 pnpm 10：

```bash
pnpm install --frozen-lockfile
go test ./...
go test -race ./...
go vet ./...
gofmt -l cmd internal examples
node scripts/harness/check-all.mjs
```

`make build`、`make check`、`make race`、`make harness`、`make cross`、`make docker` 覆盖常用流程；
Windows 对应 `scripts/build.ps1`、`scripts/check.ps1`，二进制 E2E 用 PowerShell 7 执行 `scripts/e2e.ps1`。
竞态检测需要可用的 C 编译器。Windows 安装包由 `scripts/build-installer.ps1` 调用 Inno Setup 6 的 `ISCC` 生成（便携版只需要 Go）。

`scripts/harness/check-all.mjs` 是仓库门禁：依赖方向、文件体积、裸日志、包与文件命名、文档链接与新鲜度、Go 与 UI 覆盖率（100%）。
CI 在 Linux 上执行 gofmt / vet / `go test -race` / 构建，在 Ubuntu 与 Windows 上执行同一套 harness，另有交叉编译与每周文档新鲜度任务。
覆盖率、架构依赖和文档规则的执行细节见 [强制检查](docs/enforcement/index.md)，前端说明见 [前端](docs/FRONTEND.md)。

## 仓库结构

```text
cmd/crestload/     命令行入口（serve / run / validate / import / compare / selftest）
internal/          引擎、协议驱动、指标、健康检查、存储、控制面与 REST / SSE API
web/static/        内嵌 Web 控制台（零构建，含本地 ECharts）
examples/          YAML / Starlark 示例与演示服务 mockapi
scripts/           构建、检查、E2E 与 harness 门禁
deploy/            容器入口与主机 sysctl 配置
docs/              使用手册、设计文档、执行计划与验证报告
.agents/           仓库内 agent skills（评审、门禁、文档维护）
.github/           CI 工作流
```

## 常见问题

**端口 8089 被占用怎么办？** 用 `--listen 127.0.0.1:8090` 换端口，或停掉占用进程。

**QPS 上不去、延迟却很高？** 先确认压测机是否已被标记 `generator_limited`，再用 `crestload selftest` 测本机基线；端口耗尽、CPU 和 Wi-Fi 都可能成为瓶颈。

**Docker 里访问不到界面？** Compose 已把端口映射到宿主机所有网卡并传入 `--allow-remote`，检查防火墙与端口占用；跨网访问请走反向代理或 SSH 隧道。

**报告太大？** 降低 `--sample-rate`、限制 `--raw-max-mb`，或不用 `--out` 关闭逐请求样本。

**能多机分布式压测吗？** 当前是单机单进程工具，同一实例只允许一个活动运行，不提供分布式调度。

**Windows 上没有 make？** 直接用 `scripts/build.ps1`、`scripts/check.ps1`，它们只依赖 PowerShell 与仓库工具链。

## 文档与边界

- [文档索引](docs/README.md) · [架构](ARCHITECTURE.md) · [REST / SSE API](docs/api.md)
- [数据参数化](docs/datasets.md) · [导入场景](docs/importing.md) · [运行维护](docs/operations.md)
- [安全说明](docs/SECURITY.md) · [已知技术债务](docs/exec-plans/tech-debt-tracker.md)
- [名称迁移说明](docs/operations.md#crestload-名称迁移)

当前为单机单进程工具，同一实例只允许一个活动运行；不提供分布式负载调度，
也不直接运行 Locust 的 Python 脚本。不同协议的认证、连接和安全能力请以协议文档为准。
历史基准属于特定环境的测量记录，不代表所有机器或网络条件下的性能承诺。

## 贡献

- 开工前阅读 [AGENTS.md](AGENTS.md) 与 [架构](ARCHITECTURE.md)：仓库是唯一事实来源，非平凡改动先写执行计划。
- 提交 PR 时附上真实命令与退出码，`node scripts/harness/check-all.mjs` 应全绿，新增或修改代码需满足 100% 单测覆盖。
- 不要提交 `data/`、`output/`、运行日志、证书私钥，以及含内网地址或真实目标的报告与截图。

## 许可证

本仓库尚未指定项目许可证。公开源码不等于授予开源许可；发布者需在正式开放使用前确定许可条款。
若计划以开源方式发布，请在仓库根目录补充 `LICENSE`（例如 Apache-2.0 或 MIT）并同步修改本节。
第三方组件保留各自许可证，例如 [ECharts 许可证](web/static/vendor/echarts/LICENSE)。
