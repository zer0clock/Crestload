# 运维手册

## 构建与安装

Windows（开发机，无需管理员）：

```powershell
.\scripts\install-go.ps1
. .\scripts\env.ps1
.\scripts\build.ps1
```

构建产物在 dist\crestload.exe，单文件，可复制到其他机器运行；不需要 Node、Python 或数据库。

Linux/macOS 交叉编译：

```powershell
.\scripts\build.ps1 -All
# 或
$env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'; go build -trimpath -o dist/crestload-linux-amd64 ./cmd/crestload
```

## 容器化部署

单容器常驻、数据卷、健康检查与预构建二进制路径见 [Docker 部署](docker.md)；
容器内的网络与指标口径差异同样记录在该文档。非容器场景继续使用下面的直接运行方式。

## 启动

```powershell
.\dist\crestload.exe serve
```

默认：

- 监听地址：127.0.0.1:8089
- 数据目录：.\data
- 无登录鉴权

常用参数：

| 参数 | 默认 | 说明 |
|---|---|---|
| --listen | 127.0.0.1:8089 | 监听地址 |
| --data-dir | ./data | 脚本与运行记录目录 |
| --allow-remote | false | 允许非 loopback 监听（仍无鉴权，谨慎） |
| --log-level | info | debug/info/warn/error |

绑定非本机地址前请确认网络边界；建议放在 SSH 隧道/反向代理+认证之后。

### 后台常驻示例（Windows）

```powershell
$p = Start-Process -FilePath .\dist\crestload.exe -ArgumentList 'serve' -PassThru -WindowStyle Hidden -RedirectStandardOutput crestload.out -RedirectStandardError crestload.err
$p.Id | Set-Content crestload.pid
```

停止：Stop-Process -Id (Get-Content crestload.pid)。服务收到 Ctrl+C/SIGTERM 会优雅停止 active run 并写报告。

## Linux 直接部署（systemd）

不依赖容器，把单个二进制装成系统服务。适合长期常驻、需要直接使用宿主网络栈的压测机。

```bash
# 1) 开发机交叉编译（也可以在服务器上直接 go build）
go build -trimpath -ldflags "-s -w" -o dist/crestload-linux-amd64 ./cmd/crestload

# 2) 上传二进制与 deploy/ 目录
scp dist/crestload-linux-amd64 root@192.0.2.123:/tmp/crestload
scp -r deploy root@192.0.2.123:/tmp/crestload-deploy

# 3) 服务器上安装：建用户、建数据目录、装 systemd 单元与内核参数
ssh root@192.0.2.123 "sudo bash /tmp/crestload-deploy/install-linux.sh /tmp/crestload"

# 4) 验证
systemctl status crestload --no-pager
curl -fsS http://127.0.0.1:8089/api/v1/healthz
journalctl -u crestload -n 50 --no-pager
```

安装后的位置：

| 项目 | 路径 |
| --- | --- |
| 二进制 | `/usr/local/bin/crestload` |
| systemd 单元 | `/etc/systemd/system/crestload.service` |
| 数据目录 | `/var/lib/crestload/data` |
| 内核参数 | `/etc/sysctl.d/99-crestload.conf` |
| 日志 | `journalctl -u crestload` |

默认只监听 `127.0.0.1:8089`。需要局域网访问时，编辑单元并重启：

```ini
ExecStart=/usr/local/bin/crestload serve --listen 0.0.0.0:8089 --allow-remote --data-dir /var/lib/crestload/data
```

```bash
systemctl daemon-reload && systemctl restart crestload
```

服务没有鉴权，开放到局域网时必须放在反向代理（带认证）或 SSH 隧道之后。

升级与卸载：

- 升级：覆盖 `/usr/local/bin/crestload` 后 `systemctl restart crestload`；`/var/lib/crestload/data` 里的历史与报告保留。
- 卸载：`systemctl disable --now crestload && rm -f /etc/systemd/system/crestload.service /usr/local/bin/crestload`，
  数据目录按需保留或删除。

不使用 systemd 时，直接 `./crestload serve --data-dir /data` 放进 tmux / nohup 也能常驻，但不会自动重启。

## 数据目录

```
data/
├─ scripts/<id>.json           # 脚本
├─ runs/<run_id>/
│  ├─ meta.json                # 配置/脚本快照/状态
│  ├─ script.txt               # 运行时的脚本原文
│  ├─ snapshots.ndjson         # 每秒实时快照
│  ├─ report.json              # 完成后完整报告
│  └─ run.log                  # 预留
└─ tmp/
```

- 写入使用临时文件 + rename 原子替换。
- 服务启动时会把上次未完成的 run 标记为 interrupted，历史仍可查看。
- 没有自动清理；请定期按需删除 data/runs 下的目录（或通过 UI 删除）。删除脚本不会删除历史 run 中的脚本快照。
- 备份：直接复制 data 目录即可；报告 JSON 自包含（含 environment/script_content/series）。

## 运行生命周期

- 子命令 run 或 API POST /runs 启动；全进程同一时刻只允许一个 active run。
- duration=0 表示手工停止；停止方式：
  - stop：停止新增 VU，等待进行中迭代（最多 2 秒）后结束。
  - abort：立即取消所有请求，结果标记 aborted，指标只覆盖已完成部分。
- 运行结束状态：completed / aborted / failed / interrupted。
- 报告 quality.generator_limited=true 表示压测机自身出现过 critical 健康状态；该结果不适合用于判定服务端上限。

## 健康监控与预检

- 每秒采样：进程 CPU（OS 计数器 `/proc/self/stat` / `GetProcessTimes`）、GC CPU 占比（runtime/metrics，
  仅在 GC 批次更新时刷新）、调度 P99、goroutine、堆、goroutine 创建率、可运行数、锁等待总量；RSS 由平台包读取。
- v1.2 起 CPU 不再取自 `/cpu/classes/*`：Go 只在 GC 结束时累计这些计数，1Hz 采样会得到 0/1 交替，
  导致 CPU 维度永远无法连续越线、generator_limited 永远不因 CPU 触发。
- 默认阈值：CPU warn 85%/crit 95%（连续 3 次）；GC warn 10%/crit 20%；调度 P99 warn 2ms/crit 10ms。
- 连续 3 次 warn 升级 warn；critical 立即 latch 到 Limited（最终报告保留），当前状态可恢复。
- 预检 warning 会写进运行快照：数据目录、端口/句柄预算、base_url/ws_base_url DNS、平台限制。
- 阈值可通过 RunConfig.health 覆盖（API/CLI 后续扩展）。

## 常见问题

### 1. UI 打不开 / 端口被占用

- 默认只监听 127.0.0.1；从其他机器访问需 --listen 0.0.0.0:8089 --allow-remote（仅限受信网络）。
- 用 netstat -ano | findstr :8089 查占用；换端口或结束占用进程。
- 升级二进制后浏览器若仍显示旧 UI：服务端已对静态资源返回 Cache-Control: no-cache，强制刷新一次即可。

### 2. 大量平台相关 connection refused / 本地端口耗尽

- 报告 errors[].side=target 的 connection refused 多是目标端 accept 失败（目标线程/backlog 不足）；
- 压测机本地端口、句柄或缓冲区耗尽时，错误归入 `generator`。HTTP 的 `local_socket` 与 WS 的 `ws_dial_local_socket` 均计入本地资源错误并触发现有退避规则。
- 单机单目标连接上限受临时端口影响（Linux 默认 28,232 个；Windows 默认 16,384）。
- **关键：真正耗尽端口的是 churn，不是并发数。** 目标开始超时后，每条被放弃的连接在 TIME_WAIT
  占用本地端口 60 秒，所以需求约等于 `users × 60 / timeout`，而不是 `users`。
  实测：10000 VU、10s 超时、286s 内 30.4 万次目标侧失败 ≈ 1,063 条连接/秒 →
  需要约 63.8k 端口 > 本机 28,232 → 第 56 秒起持续 EADDRNOTAVAIL。
- 现在报告会直接给出结论：`quality.generator_reasons` 含 `ephemeral_port_exhaustion`，
  `validity.reasons` 标记「容量结论不可用」，`series[].local_socket_errors` 是每秒次数。
- 处理顺序：先修目标（超时是根因）→ 确保 keep-alive 复用（不要 `Connection: close`）→
  调大 `ip_local_port_range` 与 `tcp_tw_reuse`（见 `deploy/sysctl-99-crestload.conf`）→
  容器改 host 网络 → 最后才是多机/多源 IP。
- 预检 `port_budget_low` 按「每 VU 常驻 socket（HTTP 1 + reuse WS N）+ users×60/timeout 的 churn」判定，
  `tcp_tw_reuse=1` 时 churn 项按 1/4 折减；开跑前即可预警，文案会直接给出 sysctl 修复命令。
- 5000 VU 实测（2026-11-30）：未调 sysctl 时 28,232 端口在第 447 秒耗尽，
  15.1/16 核全部烧在内核 connect；应用 `deploy/sysctl-99-crestload.conf` 后端口 64,512、
  `tcp_tw_reuse=1`，同规模运行的 `environment.limits` 可直接核对。

### 3. 压测机 CPU 100% / generator_limited

- 看 `generator.cpu_cores`（绝对核数）而不是 `cpu`（占整机比例）：`cpu=0.99` 在 16 核机器上等于吃掉 15.8 核。
- 看三个诊断量定位「CPU 花在哪」：
  - `goroutines_created`：goroutine 创建率，连接 churn 的代理（每条新连接两个 goroutine）；
  - `mutex_wait_ms`：每秒锁等待毫秒，>1000 表示有一个核被锁竞争吃掉；
  - `runnable`：可运行 goroutine 数，持续偏高说明调度排队。
- 降低 users、使用 YAML 而非 Starlark、缩短响应体断言、关闭 HTTP/2 或 gzip。
- 检查是否在压测机同机跑目标/代理/抓包；分开部署。
- 需要函数级归因时开 pprof（v1.2）：

  ```bash
  crestload serve --pprof 127.0.0.1:6060 --listen 127.0.0.1:8089
  go tool pprof -top -seconds 10 http://127.0.0.1:6060/debug/pprof/profile
  ```

  pprof 无鉴权，只能绑回环地址；容器内需把端口映射到 127.0.0.1。
- 更大压力请升级到 v2 分布式（见路线图）。

### 4. 延迟很高但 QPS 上不去

- 闭环压测下先看目标是否饱和、连接是否复用、是否命中代理/DNS。
- 检查 health 的调度 P99 与 CPU：可能是压测机排队。
- 打开 --log-level warn 查看前 20 条 VU 错误（之后只进指标，不刷日志）。

### 5. Module 下载失败

本机验证时 go.dev/proxy.golang.org 可用；如遇网络问题：

```powershell
$env:GOPROXY='https://goproxy.cn,direct'
go mod download
```

### 6. -race 无法运行

Windows 上 -race 需要 cgo/gcc。本机可安装仓库外便携工具链（例如 w64devkit）后：

```powershell
$mingw = Join-Path $env:LOCALAPPDATA 'crestload-toolchain\w64devkit\w64devkit\bin'
$env:PATH = $mingw + ';' + $env:PATH
$env:CGO_ENABLED='1'
$env:CC = Join-Path $mingw 'gcc.exe'
.\scripts\check.ps1
```

没有 gcc 时 check.ps1 会跳过 race 并给出提示。

## 安全

- 默认 loopback + 无鉴权；远程监听必须显式 --allow-remote，仍无鉴权。
- 脚本沙箱：Starlark 不能读写文件/执行命令/发起任意网络请求，只能通过 http 内置能力发压。
- 请求头 Authorization/Cookie/X-Api-Key 在运行配置与报告中脱敏；脚本内容本身不脱敏（不要硬编码生产密钥）。
- 服务端返回 CSP 等安全头；前端无外部资源。
- 压测目标由用户控制，请勿对未授权系统压测。

## 升级

1. 备份 data 目录。
2. 替换 crestload.exe（或重新构建）。
3. 启动后检查 interrupted 标记与历史报告。
4. 强制刷新 UI（静态资源 no-cache）。


## 压测机容量清单（v1.2）

开跑前逐项确认，缺一项都可能把压测机误判成目标上限：

| 项 | 检查方式 | 期望 |
|---|---|---|
| 端口池 | 报告 `environment.limits.dynamic_ports` / `sysctl net.ipv4.ip_local_port_range` | 64512（1024–65535） |
| TIME_WAIT 复用 | `sysctl net.ipv4.tcp_tw_reuse` | 1（2 只对回环生效） |
| 文件句柄 | `ulimit -n`、报告 `max_open_files` | ≥ 单次运行 socket 数的 2 倍 |
| 容器网络 | `docker inspect --format '{{.HostConfig.NetworkMode}}'` | host |
| CPU governor | `cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor` | performance |
| 上联 | `ip -brief addr` | 有线；WiFi 的 p95/connect 抖动会污染目标结论 |
| 后台负载 | `top` | 目标、代理、抓包不要同机；本机数据库等按需暂停 |
| 包功耗 | `cat /sys/class/powercap/intel-rapl:0/constraint_0_power_limit_uw` | 记录上限；45W 的移动 CPU 全核会降频 |

现场示例（192.0.2.123）：`sysctl --system` 后 governor 改 performance，其余同机
ClickHouse/1Panel 在测试窗口内可暂停；WiFi 是唯一上联，connect p95 曾达 157ms。

## 压测机监控（v1.1）

- 服务启动即启动 hostmon 后台采样器，默认 1s 一次，保留 15 分钟（900 点）内存历史；
  与是否启动压测无关。
- 页面入口：#/host。可看整机 CPU/每核、内存/Swap、磁盘分区使用率、
  磁盘读写 MB/s 与 IOPS、网络收/发 MB/s 与 pps、进程 RSS/heap/goroutine/IO。
- 「CPU 核心」卡片逐逻辑核显示实时使用率（85%/95% 着色）、本次打开页面后的峰值，
  以及最忙核心/平均/≥95% 饱和核心数；每核数据缺失时显示空态，不伪装 0%。
- 运行页与报告页同时展示本次运行期间的压测机资源曲线；旧报告无 system 字段时显示
  “旧版本无压测机数据”。
- 指标单位：百分比 0..1（UI 展示为 %），内存 MB（MiB），IO MB/s，host 曲线 t 为 Unix 秒。
- 系统 CPU 高只告警不判 critical（压测时高 CPU 是预期）；内存 ≥96% 或数据盘使用
  ≥95% 会标记 host critical，并使运行结果标记 generator_limited，报告带 note。
- 整机指标包含同机被测服务/其他进程；进程指标只统计 crestload。本机自压测时要结合两者解读。
- 容器部署时 network/bridge 口径差异见 [Docker 部署 §网络与指标口径](docker.md#网络与指标口径压测结果解读必须知道)。
- 平台差异：load average 在 Windows 不提供；磁盘 IO 部分平台可能包含分区重复计数，
  UI 标注 best effort；进程 IO/句柄在部分平台不可用，显示 N/A。
- 主机监控数据只保存在内存环中，不跨重启；需要长期历史请用 Prometheus 等后续集成（非 v1.1）。

### 前端 vendor

- ECharts 6.1.0 位于 web/static/vendor/echarts/（Apache-2.0，含 LICENSE/NOTICE/README）。
- 升级：从官方 npm 包替换 echarts.min.js、LICENSE、NOTICE，更新 README 版本，然后运行
  scripts/ui-e2e.ps1（若存在）或手工打开首页/运行/压测机/报告页检查 canvas 非空。
- 无 CDN；CSP 只允许 self；无外部字体。

## Crestload 名称迁移

项目展示名为 **Crestload**，命令、Go 模块、Docker 服务与镜像名为 `crestload`。
升级时同步调整外部脚本和监控配置：

- CLI 路径为 `cmd/crestload`，构建产物为 `dist/crestload` 或 `dist/crestload.exe`。
- Compose 与工具脚本环境变量统一使用 `CRESTLOAD_*`；配置示例见 [Docker 部署](docker.md)。
- Prometheus 指标使用 `crestload_*` 前缀，Grafana / PromQL 查询需要同步更新。
- 新报告的环境版本字段为 `environment.crestload_version`；旧报告仍可读取，但旧版本字段不再展示，数值结果不受影响。
- 浏览器主题键为 `crestload.theme`；升级后重新选择主题。调试对象改为 `window.__crestload`。
- 数据目录仍为 `./data`，升级前停止旧实例，避免两套 Compose 同时占用端口和数据目录。
- Windows 工具链目录为 `%LOCALAPPDATA%\crestload-toolchain`，可运行 `scripts/install-go.ps1` 安装。

历史报告中的命令与路径文本已按新名称统一；历史截图和外部服务器文件不代表当前部署状态。
