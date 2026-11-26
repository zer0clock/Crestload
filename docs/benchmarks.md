# 性能基线

> 数据采集于 2026-11-26，硬件为开发机；仅用于本机基线，不代表任何被测服务容量。

## 环境

| 项 | 值 |
|---|---|
| CPU | Intel Core i7-4790，4C/8T，3.60GHz |
| 内存 | 17.1 GB |
| OS | Windows 11 专业版 10.0.26300 |
| Go | go1.27.4 windows/amd64 |
| gostress | dev（本地构建） |
| 目标 | examples/mockapi 独立进程，127.0.0.1:19200，512B 响应 |
| 场景 | examples/benchmark.yaml，无思考时间，QPS=TPS（自动事务） |

## 独立进程目标（推荐解读）

命令：

```powershell
.\dist\mockapi.exe --listen 127.0.0.1:19200 --body-size 512
.\dist\gostress.exe run -f examples/benchmark.yaml --users <N> --spawn-rate <N> --duration 10s --report dist/bench-<N>.json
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
- 5,000 VU 时 gostress 进程 CPU 100%、调度 P99 7.34ms、RSS 393MB；641 个错误全部是目标端 accept 失败（connection refused），**生成端 socket 错误为 0**。健康监控把本次运行标记为 generator_limited=true，符合“压测机可能先成为瓶颈”的提示目标。
- Windows 动态端口范围 49152–65535（16,384 个），单目标 5,000 个 keep-alive 连接在预算内；超过约 1.4 万连接需分布式/多源 IP。

## selftest（目标与生成器同进程，共享 CPU）

```powershell
.\dist\gostress.exe selftest --users 100 --duration 8s --body-bytes 512
```

实测：约 22,777 QPS，P95 9.8ms，进程 CPU 96%、GC 6.6%、调度 P99 2.62ms；健康状态 critical、generator_limited=true。这符合预期：同一个进程既跑目标又跑压测，整机已饱和。selftest 只用于确认修复/回归没有明显退化，不作为服务端容量结论。

## 如何复现与扩展

- 每次压测的报告 JSON 包含 environment、generator 事件、series、errors，可用于 A/B。
- 使用 --report 输出报告；或从 Web UI 历史页下载 export.zip。
- 当前版本未内置 pprof flag；可在本地用 go test/benchmark 或自行加 --pprof（v1.1）。
- 任何基准请记录：CPU 型号/核数、内存、OS、Go 版本、目标进程是否独立、响应体大小、users/spawn/duration。


## v1.1 前端重做与压测机监控（2026-11-26）

### 界面

Mission Control 风格的新 UI，ECharts 6.1.0 本地 vendor，无 CDN/Node 构建。截图：

- docs/screenshots/home-dark.png、home-light.png
- docs/screenshots/run-dark.png
- docs/screenshots/host-dark.png
- docs/screenshots/report-dark.png、scripts-dark.png、history-dark.png

### hostmon 开销（本机 i7-4790 / Windows 11）

- 服务空闲 25s 采样：gostress 进程平均 CPU **0.12%**，RSS **25.8 MB**。
- 采样周期 1s；环形 900 点；CPU 用 times 差分；磁盘/网络用累计计数器差分。
- 运行中 50 VU shop 场景时，hostmon 与 run 同进程，压测机 CPU/内存/磁盘/网络曲线
  正常进入 run series 与报告。

### 真实 UI 冒烟（本机）

- gostress serve + examples/mockapi，50 VU shop 场景运行 25s；
- headless Chrome CDP 实测：首页 2 个迷你图、运行页 9 个 ECharts（业务 4 + 系统 4 + gauge 1）、
  压测机页 10 个 ECharts（7 图 + 3 gauge）、报告页 9 个；canvas 全部非空；无 console error。
- 深浅主题切换、1m/5m/15m 时间窗、旧报告无 system 提示、首页隐藏冲突 banner 均有自动化检查。

### 说明

- 截图中的真实压测数值来自 mockapi 演示目标（QPS 294.9 / TPS 90.7），只用于 UI 验证，
  不是服务端容量或生成器性能基线。
- 大负载容量数据仍参考上方 v1.0 基线；v1.1 未改变 HTTP 发压热路径。
