# Docker 部署

把 crestload 作为**单容器服务**跑在压测服务器上：容器内运行 `crestload serve`，内置 Web UI/API，
脚本、运行记录与报告落在挂载卷，外部通过 8089 端口访问。

适用场景：Linux 压测机（x86_64 / arm64）上长期常驻，或用容器隔离运行环境。
单机压测的调度、指标、报告逻辑不因容器化改变。

## 前置条件

- Linux 主机，已安装 Docker Engine 20.10+ 与 compose v2（`docker compose version`）。
- 端口（默认 8089）可用；同机目标服务若只监听 127.0.0.1，见下文「网络与指标口径」。
- 构建阶段需要能拉取基础镜像和 Go 模块；模块代理可用 `CRESTLOAD_GOPROXY` 覆盖。

## 快速开始（在服务器上从源码构建）

```bash
cd /opt/crestload          # 仓库目录，或把仓库上传到服务器
docker compose up -d --build
docker compose ps
curl -s http://127.0.0.1:8089/api/v1/healthz    # {"ok":true}
```

浏览器打开 `http://<服务器IP>:8089`。

等价的单容器命令：

```bash
docker build -t crestload:dev .
docker run -d --name crestload --restart unless-stopped \
  -p 8089:8089 -v "$PWD/data:/data" --ulimit nofile=65536:1048576 \
  crestload:dev
```

## 镜像内容

| 项 | 值 | 说明 |
|---|---|---|
| 构建 | 多阶段 `Dockerfile` | 编译阶段 `golang:1.27.4-alpine`，运行阶段 `alpine:3.22`（可用 `--build-arg RUNTIME_IMAGE=...` 换成任一本地 alpine 标签），镜像不含 Go 工具链 |
| 入口 | `deploy/docker-entrypoint.sh` | 以 root 启动时修正数据目录属主，然后降权到 `crestload`(10001) 运行 |
| 默认命令 | `serve --listen 0.0.0.0:8089 --allow-remote --data-dir /data` | 容器内必须监听 0.0.0.0，端口映射由 Docker 负责 |
| 数据目录 | `/data` | 脚本、runs、报告；建议始终挂载卷 |
| 健康检查 | `GET /api/v1/healthz` | compose `ps` 显示 healthy/unhealthy |

## 配置项

compose 读取的环境变量（也可写进同目录 `.env`）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `CRESTLOAD_PORT` | 8089 | 宿主机端口；映射到容器 8089 |
| `CRESTLOAD_VERSION` | dev | 镜像标签，同时写入二进制版本号 |
| `CRESTLOAD_DATA` | ./data | 宿主机数据目录 |
| `CRESTLOAD_GOPROXY` | https://proxy.golang.org,direct | 构建阶段的 Go 模块代理，国内可设为 `https://goproxy.cn,direct` |
| `CRESTLOAD_RUNTIME_IMAGE` | alpine:3.22 | 运行阶段基础镜像；受限网络指向本地已有标签（如 `alpine:latest`） |
| `CRESTLOAD_DOCKERFILE` | Dockerfile | 改用 `Dockerfile.prebuilt` 走预构建二进制路径 |
| `TZ` | Asia/Shanghai | 容器时区（报告时间仍以 UTC 记录） |

`docker build` 直接传参时的构建参数：`VERSION`、`GO_IMAGE`、`RUNTIME_IMAGE`、`GOPROXY`。
基础镜像标签与内网镜像源不同时，用 `--build-arg GO_IMAGE=...` 覆盖。

## 预构建二进制路径（服务器装不了 Go 工具链时）

```powershell
# 开发机（Windows/macOS/Linux）：交叉编译
make cross        # 或在 Windows 上设置 GOOS/GOARCH 后 go build
```

把仓库目录（含 `dist/crestload-linux-<arch>`、`deploy/`、`Dockerfile.prebuilt`）传到服务器后：

```bash
CRESTLOAD_DOCKERFILE=Dockerfile.prebuilt docker compose up -d --build
```

`.dockerignore` 只放行 `dist/crestload-linux-amd64`、`dist/crestload-linux-arm64` 两个文件，
其余构建产物不进上下文。

## 受限网络 / 离线部署（实测路径）

Docker Hub 直连不稳定时（例如 `docker pull alpine:3.22` 长时间无输出、`golang:*` 拉取超时），
可以只用服务器上**已经存在**的 alpine 系镜像做运行阶段，配合预构建二进制，完全绕开大镜像：

```bash
# 1) 开发机交叉编译，得到 dist/crestload-linux-amd64
make cross

# 2) 服务器上用本地已有标签构建（docker images | grep alpine 查看）
docker build -f Dockerfile.prebuilt \
  --build-arg RUNTIME_IMAGE=alpine:latest \
  --build-arg VERSION=dev \
  -t crestload:dev .

# 3) 启动已构建镜像，避免 compose 再次触发源码构建
docker compose up -d --no-build
```

要点：

- `RUNTIME_IMAGE` 指向本地已有标签即可，不要求 `alpine:3.22`（实测 `alpine:latest` = 3.24.x 可用）。
- 源码构建（`Dockerfile`）需要能拉 `golang:1.27.4-alpine` 并访问 Go 模块代理；受限网络优先走预构建路径。
- 构建阶段仍会 `apk add ca-certificates tzdata su-exec`，需要能访问 Alpine 软件源（实测约 70s）。
  完全离线时把这三个包预先做进本地基础镜像，或去掉 `apk` 步骤并保证基础镜像自带 CA 证书。
- 镜像里的 `CMD` 是 crestload 子命令（`serve ...`）；需要 shell 时用
  `docker run --rm -it --entrypoint sh crestload:dev`。

## 数据、备份与升级

- 数据默认落到 compose 文件同级的 `./data`，对应容器 `/data`；直接复制该目录即可备份。
- 容器以 uid 10001 写入；用已有数据目录启动前执行 `sudo chown -R 10001:10001 data`。
- 升级：`docker compose build --pull && docker compose up -d`；数据卷保留，历史报告仍可查看。
- 卸载：`docker compose down`；删除 `./data` 前确认报告已导出。

### 预构建二进制升级与回滚（源码构建不可用时）

1. 开发机交叉编译并校验：

   ```powershell
   make cross
   Get-FileHash -Algorithm SHA256 dist/crestload-linux-amd64
   ```

2. 把 `dist/crestload-linux-amd64` 传到服务器 `/opt/crestload/app/dist/`，替换前备份旧文件。
3. 在服务器重建镜像并滚动重启：

   ```bash
   cd /opt/crestload/app
   cp -p dist/crestload-linux-amd64 dist/crestload-linux-amd64.bak-$(date +%Y%m%d-%H%M%S)
   sha256sum dist/crestload-linux-amd64   # 与开发机一致
   docker tag crestload:dev crestload:prev
   docker build -f Dockerfile.prebuilt \
     --build-arg RUNTIME_IMAGE=alpine:latest --build-arg VERSION=dev \
     -t crestload:dev .
   docker compose up -d --no-build --force-recreate
   docker compose ps
   curl -s http://127.0.0.1:8089/api/v1/healthz
   ```

4. 回滚：

   ```bash
   docker tag crestload:prev crestload:dev
   docker compose up -d --no-build --force-recreate
   ```

   或恢复 `dist/crestload-linux-amd64.bak-*` 后重新 build。数据卷 `/data` 不受影响。

## 网络与指标口径（压测结果解读必须知道）

- 默认 bridge 网络 + 端口映射：容器可访问宿主机所在网段的目标服务；
  压测流量经过 NAT，多一层开销并受 `nf_conntrack` 表限制，高并发时优先改用 host 网络。
- 目标服务只监听宿主机 127.0.0.1 时，容器内访问不到；改用 host 网络或让目标监听内网地址。
- `hostmon` 读取的是宿主 `/proc`：CPU/内存/load 是整机口径（不受容器 CPU 限额影响，
  容器被 `--cpus` 限制时进程会先饱和，报告可能标记 `generator_limited`）。
- 网络吞吐在 bridge 网络下只统计容器 veth，不是宿主网卡；需要真实网卡口径时用 host 网络。
- 磁盘使用率统计的是容器内 `/data` 所在文件系统，不是宿主全部分区。

host 网络示例（Linux）：

```yaml
services:
  crestload:
    network_mode: host
    # 使用 host 网络时删除 ports；容器直接监听宿主 8089
```

## 访问控制

crestload **没有鉴权**，容器默认映射到 `0.0.0.0:8089`，只应部署在可信局域网：

- 需要限制来源时，把 compose 端口改为 `127.0.0.1:${CRESTLOAD_PORT:-8089}:8089`，
  本机通过 `ssh -L 8089:127.0.0.1:8089 user@server` 访问。
- 需要公网访问时，必须在前置 Nginx/Caddy 上做 TLS 与认证，并限制 API/SSE 路径；
  crestload 自身不提供登录、审计与限流。

## 常见问题

| 现象 | 处理 |
|---|---|
| `docker compose up` 卡在拉取镜像 | 配置镜像加速器，或改用 `Dockerfile.prebuilt` 路径 |
| `go mod download` 超时 | `CRESTLOAD_GOPROXY=https://goproxy.cn,direct docker compose build` |
| 端口被占用 | `CRESTLOAD_PORT=18089 docker compose up -d` |
| 容器启动即退出 | `docker compose logs --tail=100 crestload`；多数是参数错误或数据目录不可写 |
| 写 `/data` 权限不足 | `sudo chown -R 10001:10001 data`；或 `docker compose down` 后重跑入口脚本 |
| 设置 nofile 失败 | 宿主机 hard limit 更低，下调 compose 里的 `ulimits.nofile.hard` |
| healthcheck unhealthy | `docker compose exec crestload wget -qO- http://127.0.0.1:8089/api/v1/healthz` 排查 |
| 历史报告缺失 | 确认 `./data` 卷挂载成功，且没有删掉 runs 目录 |
| 部分历史不可见 / 日志 `permission denied` | 曾在宿主机以 root 直接运行 crestload 会留下 `600` 的 meta/report；容器内 uid 10001 读不到。执行 `sudo chown -R 10001:10001 data` 后刷新页面 |

## 部署验证清单

```bash
docker compose ps                                  # crestload 为 running/healthy
docker compose exec crestload crestload version      # 版本号与镜像标签一致
curl -s http://127.0.0.1:8089/api/v1/healthz       # {"ok":true}
curl -s http://127.0.0.1:8089/api/v1/about         # 版本/构建信息
docker compose exec crestload ls -ld /data          # 属主 crestload:crestload
```

浏览器再确认首页、`#/host` 页面渲染正常；需要时跑一次小规模压测，确认报告写入 `/data/runs`。


## 高并发：host 网络与内核参数（v1.2）

千级以上并发、或目标会超时的场景，bridge 网络是额外的失败源：

- 每条连接经过 NAT 与 conntrack，CPU 与表项双开销；`nf_conntrack` 打满后表现为连接超时。
- 目标超时时每条被放弃的连接在 TIME_WAIT 占用本地端口 60 秒，端口池比 host 网络更快耗尽。

推荐形态：

```bash
docker compose -f docker-compose.yml -f docker-compose.host.yml up -d --build
```

宿主内核参数（端口范围、TIME_WAIT 复用、backlog、conntrack）见 `deploy/sysctl-99-crestload.conf`：

```bash
sudo cp deploy/sysctl-99-crestload.conf /etc/sysctl.d/99-crestload.conf
sudo sysctl --system
```

容器内无法修改这些参数，必须在服务器上执行。运行报告的 `environment.limits` 会回显
`ip_local_port_range`、`somaxconn`、`tcp_tw_reuse`、`nf_conntrack_max`、`cgroup_cpu_max`、`gomaxprocs`，
可直接核对是否生效。

### 采集 profile

```bash
docker run --rm --name crestload -p 8089:8089 -p 127.0.0.1:6060:6060 \
  crestload:dev serve --listen 0.0.0.0:8089 --allow-remote --data-dir /data --pprof 0.0.0.0:6060

# 宿主机抓 10 秒 CPU profile
go tool pprof -top -seconds 10 http://127.0.0.1:6060/debug/pprof/profile
```

pprof 没有鉴权：不要绑定到可路由地址；容器内必须把端口映射到 `127.0.0.1`。

## 相关文档

- [运维手册](operations.md) — 非容器部署、后台常驻、指标与健康口径
- [安全](SECURITY.md) — 信任边界与远程暴露要求
- [API](api.md) — REST/SSE 端点（healthz 即容器健康检查）