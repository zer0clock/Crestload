# 运维手册

## 构建与安装

Windows（开发机，无需管理员）：

```powershell
.\scripts\install-go.ps1
. .\scripts\env.ps1
.\scripts\build.ps1
```

构建产物在 dist\gostress.exe，单文件，可复制到其他机器运行；不需要 Node、Python 或数据库。

Linux/macOS 交叉编译：

```powershell
.\scripts\build.ps1 -All
# 或
$env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'; go build -trimpath -o dist/gostress-linux-amd64 ./cmd/gostress
```

## 启动

```powershell
.\dist\gostress.exe serve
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
$p = Start-Process -FilePath .\dist\gostress.exe -ArgumentList 'serve' -PassThru -WindowStyle Hidden -RedirectStandardOutput gostress.out -RedirectStandardError gostress.err
$p.Id | Set-Content gostress.pid
```

停止：Stop-Process -Id (Get-Content gostress.pid)。服务收到 Ctrl+C/SIGTERM 会优雅停止 active run 并写报告。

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

- 每秒采样 runtime/metrics：CPU 忙占比、GC CPU 占比、调度 P99、goroutine、堆；RSS 由平台包读取。
- 默认阈值：CPU warn 85%/crit 95%（连续 3 次）；GC warn 10%/crit 20%；调度 P99 warn 2ms/crit 10ms。
- 连续 3 次 warn 升级 warn；critical 立即 latch 到 Limited（最终报告保留），当前状态可恢复。
- 预检 warning 会写进运行快照：数据目录、端口/句柄预算、base_url DNS、平台限制。
- 阈值可通过 RunConfig.health 覆盖（API/CLI 后续扩展）。

## 常见问题

### 1. UI 打不开 / 端口被占用

- 默认只监听 127.0.0.1；从其他机器访问需 --listen 0.0.0.0:8089 --allow-remote（仅限受信网络）。
- 用 netstat -ano | findstr :8089 查占用；换端口或结束占用进程。
- 升级二进制后浏览器若仍显示旧 UI：服务端已对静态资源返回 Cache-Control: no-cache，强制刷新一次即可。

### 2. 大量平台相关 connection refused / 本地端口耗尽

- 报告 errors[].side=target 的 connection refused 多是目标端 accept 失败（目标线程/backlog 不足）；
- 报告 errors[].side=generator 或 class=local_socket 才是压测机本地端口/句柄耗尽。
- 单机单目标连接上限受 Windows 临时端口影响（默认 16,384）；降低 users 或使用多目标/多机。
- 预检会给出 dynamic_ports/max_open_files；超过预算请先降低并发。

### 3. 压测机 CPU 100% / generator_limited

- 降低 users、使用 YAML 而非 Starlark、缩短响应体断言、关闭 HTTP/2 或 gzip。
- 检查是否在压测机同机跑目标/代理/抓包；分开部署。
- 关注 GC 占比和调度 P99；GC 高时减少分配（避免每请求大对象）。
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
$mingw = Join-Path $env:LOCALAPPDATA 'gostress-toolchain\w64devkit\w64devkit\bin'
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
2. 替换 gostress.exe（或重新构建）。
3. 启动后检查 interrupted 标记与历史报告。
4. 强制刷新 UI（静态资源 no-cache）。


## 压测机监控（v1.1）

- 服务启动即启动 hostmon 后台采样器，默认 1s 一次，保留 15 分钟（900 点）内存历史；
  与是否启动压测无关。
- 页面入口：#/host。可看整机 CPU/每核、内存/Swap、磁盘分区使用率、
  磁盘读写 MB/s 与 IOPS、网络收/发 MB/s 与 pps、进程 RSS/heap/goroutine/IO。
- 运行页与报告页同时展示本次运行期间的压测机资源曲线；旧报告无 system 字段时显示
  “旧版本无压测机数据”。
- 指标单位：百分比 0..1（UI 展示为 %），内存 MB（MiB），IO MB/s，host 曲线 t 为 Unix 秒。
- 系统 CPU 高只告警不判 critical（压测时高 CPU 是预期）；内存 ≥96% 或数据盘使用
  ≥95% 会标记 host critical，并使运行结果标记 generator_limited，报告带 note。
- 整机指标包含同机被测服务/其他进程；进程指标只统计 gostress。本机自压测时要结合两者解读。
- 平台差异：load average 在 Windows 不提供；磁盘 IO 部分平台可能包含分区重复计数，
  UI 标注 best effort；进程 IO/句柄在部分平台不可用，显示 N/A。
- 主机监控数据只保存在内存环中，不跨重启；需要长期历史请用 Prometheus 等后续集成（非 v1.1）。

### 前端 vendor

- ECharts 6.1.0 位于 web/static/vendor/echarts/（Apache-2.0，含 LICENSE/NOTICE/README）。
- 升级：从官方 npm 包替换 echarts.min.js、LICENSE、NOTICE，更新 README 版本，然后运行
  scripts/ui-e2e.ps1（若存在）或手工打开首页/运行/压测机/报告页检查 canvas 非空。
- 无 CDN；CSP 只允许 self；无外部字体。
