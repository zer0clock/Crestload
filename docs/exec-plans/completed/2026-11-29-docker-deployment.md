# Docker 容器化部署

- 日期：2026-11-29
- 状态：completed（2026-11-29 服务器部署验证通过）
- 关联：[运维手册](../../operations.md)、[Docker 部署](../../docker.md)、[安全](../../SECURITY.md)

## 目标

1. 提供可复现的容器镜像：多阶段 `Dockerfile`（Go 1.27.4 编译 → alpine 运行），单容器内运行 `crestload serve`。
2. 提供 `docker-compose.yml`：数据卷、端口、重启策略、nofile 上限、健康检查，一条命令在 Linux 服务器起停。
3. 提供预构建二进制路径 `Dockerfile.prebuilt`：服务器无法拉 Go 工具链镜像或访问模块代理时，用本机交叉编译产物构建镜像。
4. 容器内以非 root（uid 10001）运行；入口脚本修正 bind mount 属主后降权。
5. 写清容器的网络与指标口径：host 网络 vs bridge、hostmon 读取宿主 `/proc`、容器 CPU 限额对 `generator_limited` 的影响。
6. 在实际服务器上完成一次部署并验证（healthz、版本、数据目录、Web UI 可达）。

## 范围

- 新增：`Dockerfile`、`Dockerfile.prebuilt`、`docker-compose.yml`、`.dockerignore`、`deploy/docker-entrypoint.sh`、`docs/docker.md`、本计划。
- 更新：`Makefile`（docker/cross 联动）、`.gitattributes`（shell 脚本 LF）、`README.md`、`docs/README.md`、`docs/operations.md`、`docs/SECURITY.md`、`docs/exec-plans/tech-debt-tracker.md`。

## 非目标

- 不引入 Docker 内的分布式压测、Kubernetes 编排或多副本：crestload 仍是单活动运行的进程内状态机（`control` 只允许一个 active run），多副本无意义。
- 不改 Go 代码、API 契约、报告 schema；容器化不改变任何指标口径。
- 不在镜像内提供 TLS 终止或鉴权：对外暴露仍要求前置反向代理。
- 不把镜像构建接入 CI：本切片先交付可部署产物，CI 化记入技术债。

## 切片

| # | 切片 | 验证 |
|---|---|---|
| 1 | `.dockerignore` + 多阶段 `Dockerfile`（构建缓存、ldflags 版本注入、非 root 运行、healthcheck） | 服务器 `docker build` 成功；`docker compose exec crestload crestload version` 含期望版本 |
| 2 | `deploy/docker-entrypoint.sh` + 属主修正/降权 | 容器内 `id` 为 10001；bind mount 首次启动可写 |
| 3 | `docker-compose.yml`（端口/卷/ulimit/restart/healthcheck/日志轮转） | `docker compose up -d` 后 `ps` 为 healthy |
| 4 | `Dockerfile.prebuilt` + `make cross` 产物 | 用本地交叉编译的 `crestload-linux-amd64` 构建并启动成功 |
| 5 | 文档与索引同步（docker.md、operations、SECURITY、README、tech-debt） | `node scripts/harness/check-all.mjs` 通过 |
| 6 | 服务器部署与冒烟 | `curl /api/v1/healthz` 返回 ok；页面可打开；`/data` 落盘 |

## 验收

- `docker compose up -d --build` 在服务器成功，`docker compose ps` 显示 healthy。
- `curl -s http://127.0.0.1:8089/api/v1/healthz` → `{"ok":true}`；`/api/v1/about` 版本与镜像标签一致。
- 容器进程 uid 为 10001，`/data` 下生成 scripts/runs 目录且可写。
- `crestload run`（容器内 CLI）能完成一次针对可达目标的短压测，报告写入卷。
- `make cross` 产出 linux/amd64、linux/arm64 二进制；`Dockerfile.prebuilt` 路径可构建可启动。
- `node scripts/harness/check-all.mjs`、`go test ./...` 通过（Go 侧无改动，用于确认无回归）。
- 文档：`docs/docker.md` 可从 `docs/README.md` 与 `docs/operations.md` 到达，无死链。

## 风险

| 风险 | 缓解 |
|---|---|
| 服务器拉不到 `golang`/`alpine` 镜像 | 预构建路径 `Dockerfile.prebuilt`（只需 alpine）；必要时 `--build-arg RUNTIME_IMAGE=...` 换内部镜像源 |
| Go 模块下载慢/超时 | `CRESTLOAD_GOPROXY=https://goproxy.cn,direct`；层缓存让源码改动不重下模块 |
| bind mount 属主导致写失败 | 入口脚本检测不可写后 `chown -R` 到 10001；文档给出手工命令 |
| 容器 CPU 限额造成 `generator_limited` 误判 | 文档明确「不要限制 CPU」并在解读报告时区分宿主/容器口径 |
| bridge 网络 NAT 影响高并发吞吐 | 文档给出 host 网络配置；压测目标只在宿主 127.0.0.1 时同样要求 host 网络 |
| 8089 无鉴权暴露到局域网 | 默认端口映射仅用于可信内网；文档给出 127.0.0.1 + SSH 隧道方案，并在 SECURITY.md 交叉引用 |

## 文档影响

- 新增 `docs/docker.md` 并挂到 `docs/README.md`「质量与运维」。
- `docs/operations.md` 增加容器化入口与指标口径链接；`docs/SECURITY.md` 增加容器暴露说明。
- `README.md` 快速开始补 Docker 一条命令；`docs/exec-plans` 索引与 tech-debt 更新。
## 验证结果（2026-11-29）

部署环境：Ubuntu 24.04 / x86_64 / 16 核 / 31GiB，Docker 29.10.1 + compose v5.8.1，
`root@192.0.2.123:2280`（Motty 终端会话），部署目录 `/opt/crestload/app`。

| 检查 | 结果 |
|---|---|
| 源码包完整性 | 服务器 `sha256sum` = `431bf7f2…5daa`，与本地 tar.gz 一致 |
| 二进制 | 服务器 `crestload version` → `crestload dev (none, unknown, go1.27.4)` |
| 镜像 | `crestload:dev` 60.2MB（`Dockerfile.prebuilt` + `RUNTIME_IMAGE=alpine:latest`） |
| 容器 | `docker compose ps` → Up (healthy)，`0.0.0.0:8089->8089/tcp` |
| 进程身份 | `/proc/1/status` Uid/Gid = 10001；`ulimit -n` = 65536 |
| 健康检查 | `GET /api/v1/healthz` → `{"ok":true}`；`/` 200；`/api/v1/about` 版本 dev |
| 局域网访问 | 开发机 `http://192.0.2.123:8089/api/v1/healthz` → 200 |
| 压测冒烟 | API 建脚本 + 10 VU × 5s：QPS 107097、failure_rate 0、generator_limited false |
| 报告落盘 | `data/runs/run_20261129_214804_50903a7dbf/`（meta/report/script/snapshots，属主 10001）；`report.html` 200、`export.zip` 200 |
| 主机监控 | `/api/v1/host`：per_core 16、memory 31867MB、health ok |
| compose 语法 | 服务器 `docker compose config -q` 通过 |
| 文档门禁 | `node scripts/harness/check-all.mjs` 通过（Go/前端零改动） |

未验证 / 限制：

- **源码构建路径**（`Dockerfile`：`golang:1.27.4-alpine` + `go mod download`）在本网络未跑通：
  Docker Hub 拉大镜像长时间无输出（`docker pull golang:1.27.4-alpine` >14 分钟无进展，
  `alpine:3.22` 同样卡住；`hello-world` 与 `alpine:latest` 可正常拉取），因此本次用预构建路径交付。
  已登记 TD-028，并在 docs/docker.md 增加「受限网络 / 离线部署」章节。
- 容器构建阶段 `apk add` 需访问 Alpine 软件源（实测 69s）；完全离线环境需预置依赖。
