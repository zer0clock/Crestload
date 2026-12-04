# 性能基线

> 数据采集于 2026-11-26，硬件为开发机；仅用于本机基线，不代表任何被测服务容量。

## 环境

| 项 | 值 |
|---|---|
| CPU | Intel Core i7-4790，4C/8T，3.60GHz |
| 内存 | 17.1 GB |
| OS | Windows 11 专业版 10.0.26300 |
| Go | go1.27.4 windows/amd64 |
| crestload | dev（本地构建） |
| 目标 | examples/mockapi 独立进程，127.0.0.1:19200，512B 响应 |
| 场景 | examples/benchmark.yaml，无思考时间，QPS=TPS（自动事务） |

## 独立进程目标（推荐解读）

命令：

```powershell
.\dist\mockapi.exe --listen 127.0.0.1:19200 --body-size 512
.\dist\crestload.exe run -f examples/benchmark.yaml --users <N> --spawn-rate <N> --duration 10s --report dist/bench-<N>.json
```

| VUs | QPS | 请求延迟 P95 | 生成端 CPU | GC 占比 | 调度 P99 | 生成端错误 | 目标端错误 | 生成端 RSS |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 100 | 23,399 | 9.6 ms | 76% | 6.1% | 1.31 ms | 0 | 0 | — |
| 500 | 15,602 | 86.2 ms | 93.5% | 6.9% | 1.05 ms | 0 | 0 | — |
| 1,000 | 20,344 | 105.8 ms | 80.4% | 6.9% | 5.24 ms | 0 | 0 | — |
| 5,000 | 11,445 | 413.2 ms | 100% | 3.9% | 7.34 ms | 0 | 641 | 393.5 MB |

解读：

- 100 VU 是这台 8 线程机器上较平衡的工作点：约 2.3 万 QPS，生成端 CPU 76%。
- 500/1000 VU 的 QPS 低于 100 VU 不是因为生成器退化，而是目标进程与生成进程共享同一颗 8 线程 CPU：机器整体已经饱和，延迟由排队主导。这些数字描述整机联调能力，不是生成器单独能力。
- 5,000 VU 时 crestload 进程 CPU 100%、调度 P99 7.34ms、RSS 393MB；641 个错误全部是目标端 accept 失败（connection refused），**生成端 socket 错误为 0**。健康监控把本次运行标记为 generator_limited=true，符合“压测机可能先成为瓶颈”的提示目标。
- Windows 动态端口范围 49152–65535（16,384 个），单目标 5,000 个 keep-alive 连接在预算内；超过约 1.4 万连接需分布式/多源 IP。

## selftest（目标与生成器同进程，共享 CPU）

```powershell
.\dist\crestload.exe selftest --users 100 --duration 8s --body-bytes 512
```

实测：约 22,777 QPS，P95 9.8ms，进程 CPU 96%、GC 6.6%、调度 P99 2.62ms；健康状态 critical、generator_limited=true。这符合预期：同一个进程既跑目标又跑压测，整机已饱和。selftest 只用于确认修复/回归没有明显退化，不作为服务端容量结论。

## 如何复现与扩展

- 每次压测的报告 JSON 包含 environment、generator 事件、series、errors，可用于 A/B。
- 端口/TIME_WAIT 风暴回归：`scripts/bottleneck-repro.sh`（blackhole 或 mockapi 靶机，自动抓 CPU/goroutine/mutex profile）。
- 使用 --report 输出报告；或从 Web UI 历史页下载 export.zip。
- v1.2 起内置 `--pprof <addr>`（默认关闭、仅回环）：`go tool pprof -top -seconds 10 http://127.0.0.1:6060/debug/pprof/profile`。
- 任何基准请记录：CPU 型号/核数、内存、OS、Go 版本、目标进程是否独立、响应体大小、users/spawn/duration。


## v1.1 前端重做与压测机监控（2026-11-26）

### 界面

Mission Control 风格的新 UI，ECharts 6.1.0 本地 vendor，无 CDN/Node 构建。截图：

- docs/screenshots/home-dark.png、home-light.png
- docs/screenshots/run-dark.png
- docs/screenshots/host-dark.png
- docs/screenshots/report-dark.png、scripts-dark.png、history-dark.png

### hostmon 开销（本机 i7-4790 / Windows 11）

- 服务空闲 25s 采样：crestload 进程平均 CPU **0.12%**，RSS **25.8 MB**。
- 采样周期 1s；环形 900 点；CPU 用 times 差分；磁盘/网络用累计计数器差分。
- 运行中 50 VU shop 场景时，hostmon 与 run 同进程，压测机 CPU/内存/磁盘/网络曲线
  正常进入 run series 与报告。

### 真实 UI 冒烟（本机）

- crestload serve + examples/mockapi，50 VU shop 场景运行 25s；
- headless Chrome CDP 实测：首页 2 个迷你图、运行页 9 个 ECharts（业务 4 + 系统 4 + gauge 1）、
  压测机页 10 个 ECharts（7 图 + 3 gauge）、报告页 9 个；canvas 全部非空；无 console error。
- 深浅主题切换、1m/5m/15m 时间窗、旧报告无 system 提示、首页隐藏冲突 banner 均有自动化检查。

### 说明

- 截图中的真实压测数值来自 mockapi 演示目标（QPS 294.9 / TPS 90.7），只用于 UI 验证，
  不是服务端容量或生成器性能基线。
- 大负载容量数据仍参考上方 v1.0 基线；v1.1 未改变 HTTP 发压热路径。
## v1.2 压测机容量基线（2026-11-30，Linux 容器 host 网络）

环境：i7-12650H（16 线程）、31.8GB、go1.27.4、crestload dev-20261130、容器 host 网络、
WiFi `wlp4s0`（有线口 down）、包功耗 PL1=45W；目标 192.0.2.107。

口径：`cpu_cores` 是进程 getrusage 差分的每秒值；**比较容量时用序列均值/分位数，
不要用报告最后一个采样点**（收尾阶段会回落到接近 0，旧文档的“0.66 核”就是这个坑）。

### 正常路径（HTTP×3 + WS×2 混合脚本）

| VUs | QPS | 失败 | p95 | 生成端 CPU（均值/峰值） | 调度 p99 |
|---:|---:|---:|---:|---:|---:|
| 1000 | 26,214 | 0 | 38.3ms | 1.41 / 1.43 核 | 0.1ms |
| 2000（归档 run_014310 t=200s） | 33,869 | 0 | 80ms | 1.76 核 | 0.1ms |
| 5000（run_024723，目标抖动） | 13,385 | 6.4%（全部目标侧 `ws_dial_timeout`） | 5001ms | 1.00 / 10.71 核（1s 突发） | 3 秒 >10ms |

换算：正常路径约 52–56µs CPU/请求。5000 VU 的稳态 CPU 远低于 16 核上限，
瓶颈在目标与端口预算，不在生成端算力。

### 端口耗尽路径（可控黑盒靶机）

| 场景 | 端口需求 | 结果 |
|---|---|---|
| 1500 VU / 500ms / 45s，调 sysctl 前 | 180k > 28k | 22,518 次 `local_socket`、**9.92 核**；CPU profile **98.44% 在 `syscall.connect`** |
| 1500 VU / 500ms / 45s，调 sysctl 后 | 180k > 64.5k | `local_socket` 1,121、10.69 核（端口表饱和后每次 connect 约 7ms 内核成本） |
| 400 VU / 1s / 90s，调 sysctl 后 | 24k < 64.5k | `local_socket` 0、**0.06 核**、调度 p99 0.1ms |

结论：端口耗尽时 CPU 在内核 connect 路径，不在 crestload；预防靠 sysctl + 预检，
退避只能减少必然失败的重试（22,518 → 1,121）。

### selftest（目标同进程，机器饱和基线）

`crestload selftest --users 1000 --duration 20s`：194,593 QPS、p95 30.2ms、
均值 14.64 核（16 线程基本打满）。只用于确认版本间无退化，不作为服务端容量结论。
## 三工具同场景对比（2026-11-30）

在同一 16 线程压测机、同一 HTTP+WebSocket YAML、100–10000 并发下对比 k6 / Locust / crestload；
主实验使用 20 个回环 loadtarget 分片以排除 WiFi 约 25k QPS 的上限。

| 10000 并发 | QPS | 压测机 CPU | CPU/请求 | 压测机 RSS | HTTP p95 |
|---|---:|---:|---:|---:|---:|
| crestload | 145,292 | 10.59 核 | 72.9 µs | 1,897 MB | 224.6 ms |
| k6 | 93,142 | 12.60 核 | 135.2 µs | 4,786 MB | 235.8 ms |
| Locust | 36,439 | 13.12 核 | 359.9 µs | 4,419 MB | 669.7 ms |

完整表格、方法与复现见 [对比报告](reports/2026-11-30-k6-locust-crestload-benchmark.md)，原始数据见
[summary.csv](reports/assets/three-way/summary.csv)。

## 压测机瓶颈拐点（2026-11-30，13 档细粒度）

在同一台 16 线程压测机上，用 13 个并发档位（100/500/1000/1200/1400/1600/1800/2000/2200/2500/3000/4000/5000）
定位四个工具（crestload / k6 / Locust / JMeter）“压测机先成为瓶颈”的位置。回环拓扑，靶机与压测机同机。

| 工具 | 整机 CPU 90% | 95% | 吞吐拐点（距峰值 <1%） | 推荐单机上限 |
|---|---:|---:|---:|---:|
| JMeter | ≈1395 VU | ≈1525 VU | ≈1800 VU | ≤1000 VU（内存受限） |
| k6 | ≈1090 VU | ≈1200 VU | ≈1800 VU | ≤600–800 VU |
| Locust | ≈1400 VU | ≈1670 VU | ≈1000 VU | ≤400–500 VU |
| crestload | ≈1570 VU | ≈1750 VU | ≈3000 VU | ≤1200 VU |

5000 VU 时生成端 10.4–13.0 核 + 靶机 2.2–4.7 核 = 15.1–15.3 核（16 线程），没有余量。

**JMeter 的短板是内存不是 CPU**：100 VU 523 MB（JVM 基线），5000 VU 6.6 GB（1.3 MB/VU，
crestload 的 7 倍）；10000 VU 需要 20 个 JVM、峰值 10.5 GB，45 s 计划实际跑 105.7 s，单机不可用。

**功率墙**：i7-12650H PL1=45W，连续压测下 P 核从 3.8 GHz 降到 3.2 GHz（−16%），
同样 5000 VU 的 QPS 从 180.5k 掉到 144.6k（−20%）。绝对 QPS 应带 ±20% 误差带。

完整表格、拐点口径与复现见 [瓶颈拐点分析](reports/2026-11-30-bottleneck-knee-analysis.md)，
数据见 [summary.csv](reports/assets/three-way-fine/summary.csv)。
## 单进程 HTTP + WebSocket 每核吞吐（2026-12-01）

通过 Motty 在 192.0.2.123（i7-12650H，16 线程）比较同一工具链构建的 2016f7b 与优化版。单个生成进程使用同机独立回环靶机，运行仓库的 [HTTP + WS 混合脚本](reports/assets/three-way/crestload.yaml)。固定单个目标端口、500 VU、spawn 500/s、seed 117、每轮 24 秒。两版都使用 `--no-http-trace`，六轮按旧新、新旧、旧新排列。每轮取第 6–21 秒的 16 个完整样本，按成功请求数除以同窗口进程 CPU 秒数计算效率。RSS 和请求 p95 列取这些逐秒指标的均值。

| 版本 | 成功 QPS | 生成端核数 | 成功 QPS/核 | 平均 RSS（MiB） | 请求 p95（ms） |
|---|---:|---:|---:|---:|---:|
| 2016f7b | 41,008 | 1.764 | 23,245 | 74.61 | 0.1587 |
| 优化版 | 41,000 | 1.661 | 24,684 | 76.35 | 0.1535 |

六轮均完成，目标端和生成端错误均为 0。三对每核吞吐分别提高 6.14%、6.36%、6.09%，合并提高 6.19%。进程 RSS 增加 2.32%，请求 p95 下降 3.23%。保留脚本原有思考时间时，收益主要体现为同吞吐下的 CPU 节省。容量回归可用 `--no-http-trace`，定位 DNS、建连、TLS 或首字节耗时时使用默认分段计时。该开关在另一组独立短测中节省约 3.28% CPU。

旧版健康负载的 alloc_space 采样中，HTTP renderHeaders 累计约 75.5 MiB，time.NewTimer 累计约 53.5 MiB。本机 `go test ./internal/engine -run '^$' -bench BenchmarkRequestBuild -benchmem` 的请求构建结果为 HTTP 712→112 B/op（7→1 alloc/op），静态 WS 416→48 B/op（6→1 alloc/op）。微基准使用 stub host，只涵盖 YAML 请求构建。

服务器目录 `/tmp/crestload-eff-g6nryii0/` 保存 bench.py、validated.log、fault-validated.log 和每轮的 report.json。基线和优化版 Linux 二进制的 SHA-256 前缀分别为 `3575033d54bb`、`c6d9c77dd3cd`。

### WS 本地句柄耗尽与恢复

同一回环 WS echo 靶机，单进程 500 VU，spawn 100/s，事务等待 10–30 ms，运行 35 秒。只降低测试进程的 RLIMIT_NOFILE 软限至 120，第 12 秒恢复。故障窗口取第 6–11 秒，恢复参照为第 27–33 秒平均成功 QPS；恢复时间以首次达到该值的 90% 计。每版各跑一轮。

| 指标 | 2016f7b | 优化版 |
|---|---:|---:|
| 故障窗口成功 QPS | 5,520 | 0 |
| 故障窗口 CPU 核数 | 1.068 | 0.0034 |
| 全程生成端错误 | 166,869 | 152 |
| 其中进入本地资源错误计数 | 0 | 152 |
| 退避迭代次数 | 0 | 760 |
| 解除限制后的恢复时间 | 1 s | 4 s |
| 恢复窗口成功 QPS | 24,294 | 24,306 |

现有全局退避也会暂缓仍能收发消息的 VU。此次 CPU 降幅同时来自少做失败重连与少发成功请求。该实验注入的是进程句柄耗尽；现场临时端口耗尽的恢复时间还取决于连接释放速度。
