# 压测机（生成端）先受限的根因分析

> 样本：运行归档 `run_20261130_000409_f8b64b689d.zip`（report.json / series.csv / errors.csv），含内网地址与主机信息，未随仓库发布。
> 结论只使用该归档内的数据，全部可复算。

## 1. 运行画像

| 项 | 值 |
|---|---|
| 平台 | Linux 容器（hostname `container-host`），16 逻辑核，容器网段 172.19.0.2（bridge） |
| crestload | dev，go1.27.4 |
| 负载 | users=10000，spawn_rate=100/s，duration=300s（实际 286s） |
| 目标 | `http://192.0.2.107:8080`（开发机，与压测机不同机） |
| 拓扑 | 压测机 = 服务器 192.0.2.123（i7-12650H / 16 线程 / 31.8GB，容器）；目标 = 192.0.2.107。2026-11-30 部署核对确认两台机器相同硬件型号，但**不是同一台** |
| 超时 | 请求 10s / 连接 5s |
| 结果 | 尝试 1,047,448 次，成功 248,686（23.7%）；QPS 237–716/端点 |

## 2. 时间线（可复算）

| 时刻 | 现象 | 数据 |
|---|---|---|
| t=0–4s | 目标健康 | 17,349 QPS，p95 9.7ms，0 错误 |
| t=5s | 目标开始饱和 | 490 VU 时 QPS 17.3k→5.3k，p95 11ms→191ms |
| t=5–56s | 连接开始超时 | connect p95 5,324ms（= connect_timeout 5s），请求 p50 5,001ms |
| t=56s | 生成端本机端口耗尽 | `connect: cannot assign requested address` 首次出现（00:05:05） |
| t=56–286s | 失败即重试的风暴 | 39.6 万次本地 socket 失败；CPU 99%，sched p99 536.9ms，38,035 goroutine，RSS 1.07GB |

## 3. 为什么是端口先耗尽

- 目标开始超时后，每个超时请求都会放弃自己的连接：客户端取消上下文 → 连接关闭 → 本地端口进入 TIME_WAIT。
- Linux TIME_WAIT 固定 60 秒（TCP_TIMEWAIT_LEN，不受 `tcp_fin_timeout` 影响）。
- 目标侧失败 304,002 次（超时 123,173 + WS 拨号超时 176,034）/ 286s ≈ **1,063 条连接/秒被销毁**。
- 需要端口 ≈ 1,063 × 60 ≈ **63.8k**；容器内动态端口只有 **28,232**（32768–60999）。
- 按爬坡折算，耗尽点落在 26–50s，实测首次报错在 56s。

旧的预检只比较 `users` 与端口总数（10000 < 28232 → 不告警），因此这个必现的失败在开跑前是静默的。

因为目标与压测机是**两台不同的机器**，容器里那 16 核的 99% 全部由 crestload 进程自己烧掉，不存在「和被测服务抢 CPU」的解释。

## 4. 为什么生成端 CPU 被打满

可证事实：CPU 99%、sched p99 536ms、38,035 goroutine、每请求平均约 4.3ms CPU（16 核 ÷ 3.6k 请求/秒）。

不可证事实：**CPU 具体花在哪里，本次报告无法回答**，原因有两个已确认的度量缺陷：

1. `generator.cpu` 取自 `/cpu/classes/*`，而 Go 只在 GC 结束时累计这些计数（`runtime/metrics.go` 的 `cpuStatsAggregate.compute` 直接拷贝 `work.cpuStats`）。1Hz 采样于是得到 **0 与 1 交替**（本次 GC 周期约 11s，series 里 cpu 只有 0 和 1），而 `escalationSamples=3` 要求连续三拍越线 ⇒ **CPU 维度永远无法触发 generator_limited**。
2. `system.process.cpu_percent` 被 `clamp01` 截断到 1，无法区分「占满整机」与「远超整机」。同一份报告里 `generator.cpu=0` 与 `process.cpu_percent=1` 互相矛盾。

因此本次只能给出机制性判断（失败热循环 + 错误热路径全局锁 + 连接 churn 的 goroutine 抖动），不能给出函数级归因——这正是需要 pprof 的原因。

## 5. 结论

1. 目标先劣化（t=5s），压测机第二个成为硬瓶颈（t=56s）。
2. 第二个瓶颈里有一半是工具缺陷放大的：无端口预算模型、失败无退避、错误上报全局写锁、CPU 口径失真。
3. 1000 并发不会走到端口耗尽（1000 × 60 / 5 ≈ 12k < 28k）；那一轮的上限只可能是 CPU/调度或目标，需要新的度量才能判定。

## 6. 复现与验证方法

用延迟目标构造「必超时」，让连接 churn 可预测：

```powershell
# 终端 1：目标每次响应延迟 12s，客户端超时 5s
.\dist\mockapi.exe --listen 127.0.0.1:19200 --delay-ms 12000

# 终端 2：3000 VU × 120s，churn = 3000/5 = 600 条/秒 → 需要 36k 端口 > 28k
.\dist\crestload.exe run -f examples/benchmark.yaml --base-url http://127.0.0.1:19200 --users 3000 --spawn-rate 300 --duration 120s --timeout 5s --report dist\bottleneck.json
```

### 实测（2026-11-30，Windows 11 + 本机 mockapi）

| 场景 | 结果 |
|---|---|
| 2000 VU / timeout 5s / 60s | 22,950 次目标侧 timeout，`quality.notes` 给出「最坏需要约 24000 个端口，本机只有 16384」的预检警告 |
| 2000 VU / timeout 1s / 45s | 97,705 次尝试（约 2,000/s），CPU 0.06–0.23（1.8 核峰值），`mutex_wait_ms` 峰值 1,109.9，`goroutines_created` 峰值 11,331/s |
| CPU 曲线连续性 | 46 个采样点，相邻差分 > 0.3 的次数 **0**（修复前只有 0 与 1 两个值） |

两个结论：

1. **CPU 口径修复生效**：同一台机器上，修复前只会出现 0/1，修复后是 0.06–0.23 的连续值，并能给出绝对核数（1.8 核）。
2. **端口耗尽的复现依赖操作系统**：Windows 上 2000 条/秒的 churn 先打满 mockapi 的 accept 队列，客户端看到的是 `conn_refused`（目标侧），没有出现 EADDRNOTAVAIL；现场 Linux 环境才会走到 `local_socket`。`local_socket` 的分类、计数、原因码与退避由单元测试覆盖（`internal/metrics`、`internal/engine/shed_test.go`）。

### 附带发现：`mutex_wait_ms` 指向 VU 生命周期，而不是请求热路径

两个对照：

| 场景 | 请求速率 | `mutex_wait_ms` |
|---|---|---|
| 服务器容器内，4 VU 稳态 | 59,252 QPS | **29.9**（0.03 核） |
| 本机，2,000 VU、spawn 1000/s、目标全超时 | 约 2,000 次/秒 | **1,109.9**（超一个核） |

稳态 59k QPS 只有 29.9ms/s 的锁等待，说明**每请求指标路径不是主要矛盾**；本机那次的锁等待更可能来自 VU 生命周期（每次 spawn/stop 触发 `SetUsers` 走 collector 写锁、engine 注册表加锁）与 2,000 个 VU 的集中爬坡。

因此下一轮优化的切入点应先用 pprof 区分「VU 生命周期锁」还是「请求热路径锁」，不要直接改直方图分片。

## 7. 部署后对照实验（2026-11-30）

同一份脚本 `scr_20261129_81dd0a873302`（HTTP + WebSocket 五端点）、同一目标 `192.0.2.107:8080`、同一台压测机（192.0.2.123），只改部署形态与并发：

| 运行 | users | QPS | 失败率 | 请求 p95 | 生成端 CPU | 核数 | 调度 p99 | local_socket | generator_limited |
|---|---|---|---|---|---|---|---|---|---|
| bridge | 1,000 | 24,811 | 0% | 40.1ms | 10.12% | 1.62 | 0.08ms | 0 | false |
| host | 1,000 | 24,261 | 0% | 45.7ms | **4.14%** | **0.66** | 0.08ms | 0 | false |
| host | 3,000 | 9,559 | 4.91% | 69.7ms | 0.59% | 0.09 | 0.05ms | 0 | false |

三条结论：

1. **host 网络把生成端 CPU 降到 2.5 分之一**（1.62 核 → 0.66 核），吞吐不变。bridge 的 NAT/conntrack 在 2.4 万 QPS 下约等于一个核的开销——这是可观的容量，不是理论值。
2. **3,000 VU 时天花板完全在目标侧**：失败 4.91% 全是 `ws_dial_timeout`，生成端只用了 0.09 核（0.59%）、调度 p99 0.05ms、`generator_limited=false`。压测机离上限还很远。
3. **对照历史**：00:02 那轮 1,000 VU 只有 6,220 QPS、connect p95 320ms；今天同参数跑到 24,261 QPS、p95 45.7ms。差异来自目标当时的状态，不是压测机。也就是说**当时「压测机受限」的判断并不成立**——生成端在 2.4 万 QPS 时只用了 0.66 核。

换算：24,261 QPS / 0.66 核 ≈ **每条请求 27µs CPU**。而现场那次 10,000 VU 的运行是每请求约 4.3ms，差两个数量级——差距全部来自失败风暴里的重试与资源耗尽，不是正常发压路径。

## 8. 相关文档

- [执行计划](../exec-plans/completed/2026-11-30-generator-bottleneck.md)
- [运维手册](../operations.md)（端口耗尽、pprof）
- [Docker 部署](../docker.md)（bridge vs host 网络）