# 5000 并发压测：压测机受限根因分析

> 样本：运行归档 `run_20261130_014310_10468413c1.zip`（report.json / series.csv / errors.csv），含内网地址与主机信息，未随仓库发布。
> 复现环境：压测机 192.0.2.123，目标 192.0.2.107:8080，2026-11-30。
> 所有数字均来自归档或本次实测，命令与产物路径见第 7 节。

## 1. 运行画像

| 项 | 值 |
|---|---|
| crestload | dev-20261130（go1.27.4） |
| 拓扑 | 压测机 192.0.2.123（i7-12650H，16 线程，31.8GB，容器 host 网络，WiFi wlp4s0），目标 192.0.2.107:8080 |
| 负载 | users=5000，spawn_rate=10/s，duration=600s，实际 539s 中止 |
| 脚本 | HTTP×3 + WS×2（ws-echo/ws-fixed 均 reuse），transaction 权重 3:1:3:1 |
| 超时 | 请求 10s / 连接 5s |
| 结果 | 8,967,047 次尝试；平均 QPS 16,437；成功 96.51%；目标侧错误 210,755；生成端错误 102,593；`status=aborted` |

## 2. 时间线（可复算）

| 时刻 | 现象 | 数据 |
|---|---|---|
| t=0–215s | 健康爬坡 | t=200s：2000 VU、33,869 QPS、生成端 **1.76 核**、sched p99 0.1ms、0 错误 |
| t=41–120s | 早期波动 | QPS 22.8k↔32k、p95 48–94ms；生成端仅 1.1–1.6 核；connect p95 157ms（WiFi/目标侧抖动） |
| t=216s | 断崖 | QPS 33,691→12,008→4,284（4s 内），生成端 CPU 0.04→**0.02**、sched p99 **0.1ms**、0 错误 |
| t=220s | 目标侧 WS 抖动 | 首个 `ws_dial_timeout`（01:46:50），全程 204,986 次；WS p95=5001ms（=5s 超时） |
| t=447s | 生成端端口耗尽 | 首个 `local_socket`（01:50:37）；HTTP 23,475 + WS 79,118 = 102,593 次 |
| t=449–539s | 生成端自伤 | CPU 0.62→**0.9465（15.14/16 核）**、sched p99 33–**167.77ms**、mutex wait **13,334ms/s**、33,042 goroutine、退避 27,296 次，01:52:09 中止 |

## 3. 判定：谁先成为瓶颈

1. **t<216s 不是压测机**：33k QPS 只占 1.76 核；早期波动期间生成端 CPU 反而下降，p95 尖峰来自目标/链路。
2. **t≈216s 的断崖是目标侧**：QPS 掉到 1/8 时生成端 CPU 只有 0.02 核、调度 p99 0.1ms，crestload 几乎空闲；同一时刻开始出现 5s 的 WS 握手超时。
3. **t≈447s 起压测机才是硬瓶颈**：15.14/16 核、调度 p99 168ms、27,296 次主动退避、端口耗尽。报告的 `validity.ok=false` 与 `generator_reasons=[ephemeral_port_exhaustion]` 是正确的。
4. 因此“5000 并发后频繁失败”= **目标 WS 不稳定触发连接 churn，叠加压测机端口耗尽后的自伤**；不能据此判定 .107 的容量。

## 4. 端口预算复算

- 本机动态端口 28,232（32768–60999，归档 `environment.limits`）。
- 常驻占用：5000 VU ×（HTTP 1 + reuse WS 2）≈ 15,000。
- churn：WS 超时被放弃的连接约 640 条/秒，TIME_WAIT 60s → 约 38,000。
- 合计远超 28,232；预检当时已告警“最坏需要约 30000 > 28232”，但只是 warn，运行照常开始。

## 5. 15 核去向：可控复现与函数级证据（E0）

归档无法给出函数级归因，因此用**可控靶机**复现端口耗尽：靶机 accept 后既不读也不关，客户端超时关闭的 socket 停在 `FIN_WAIT_2` 继续占用端口；1500 VU / timeout 500ms 时 churn ≈ 3,000 条/秒，约 9s 耗尽 28k 端口。

实测（旧二进制 dev-20261130，`scripts/bottleneck-repro.sh`，E0）：

| 指标 | 值 |
|---|---|
| generator_errors（local_socket） | **22,518** |
| quality.generator_reasons | `["ephemeral_port_exhaustion"]` |
| 生成端 CPU | **9.92 核（0.62）** |
| sched p99 | 2.1ms |
| 20s CPU profile | **98.44% 样本在 `syscall.connect`**（`internal/runtime/syscall/linux.Syscall6`） |

结论：端口耗尽后，每次 connect 都要在内核里扫描整个已满的端口区间，**单次失败 connect 约 20ms CPU**（9.92 核 ÷ 约 500 次失败/秒）。这解释了归档里为什么只要约 1,200 次/秒的本地失败就能烧满 15 核——**CPU 不在 crestload 的请求热路径，而在内核的端口分配失败路径**。

同样的机制也解释了对照实验（E0'）：没有端口耗尽、但目标是 100% 即时 connection refused 时，3000 VU 可在 60s 内制造 1,000 万次失败、17 万 QPS 的空转，生成端 14.8 核——失败重试本身就是负载。

## 6. 修复

| 层 | 改动 |
|---|---|
| 主机 | 应用 `deploy/sysctl-99-crestload.conf`：端口 1024–65535（64,512）、`tcp_tw_reuse=1`、tw_buckets 262144、somaxconn 65535、conntrack 1048576；CPU governor 改 `performance`（PL1 仍为 45W） |
| 预检 | 端口预算改为“每 VU 常驻 socket（HTTP 1 + reuse WS N）+ churn”，并按 `tcp_tw_reuse` 折减；文案给出精确修复命令 |
| 生成端自保 | shed 风暴窗（成功不再立刻解锁）；本地资源失败时释放空闲连接；退避上限 2s→**10s**，避免对必然失败的 connect 每秒重试 |
| 诊断 | `--pprof` 同时开启 mutex/block 采样；新增 `docker-compose.pprof.yml` |
| 部署 | 交叉编译 linux/amd64，预构建镜像，host 网络 + pprof 覆盖 |

## 7. 验证（2026-11-30 实测）

部署：交叉编译 linux/amd64（sha256 `09a5ffee…`）→ 预构建镜像 → host 网络；排障期间用
`docker-compose.pprof.yml` 打开回环 6060，验证结束后已恢复不带 pprof 的常驻形态。
主机：`ip_local_port_range=1024 65535`（64,512）、`tcp_tw_reuse=1`、`somaxconn=65535`、
`tcp_max_tw_buckets=262144`、`nf_conntrack_max=1048576`、governor=`performance`。

| # | 场景 | 结果 |
|---|---|---|
| E0 | 端口风暴基线（旧二进制，1500 VU / 500ms / 45s / 黑盒靶机） | 22,518 次 local_socket、**9.92 核**、`ephemeral_port_exhaustion` |
| E1a | 同 E0，新二进制 | local_socket **1,121（−95%）**、shed 生效、10.69 核（仍高：端口表饱和后每次 connect 约 7ms 内核成本，见 §5） |
| E1b | 可行 churn（400 VU / 1s / 90s，需求 24k < 64k） | local_socket **0**、CPU **0.06 核**、sched p99 0.1ms、`generator_limited=false` |
| E2 | 1000 VU / 45s 对 .107 | 26,214 QPS、0 失败、p95 38.3ms、CPU **1.41 核**（基线序列均值 1.22 核；旧报告的“0.66 核”是最后一个采样点，不是稳态） |
| E3 | 5000 VU / spawn 50 / 600s 对 .107 | 13,385 QPS、成功 93.6%、目标侧错误 518,879（`ws_dial_timeout` 515,373）、**生成端错误 0**、`local_socket` 0、`shed` 0；稳态 CPU 均值 **1.00 核**（p50 0.79 / p95 1.37），1 秒级峰值 10.71 核（WS 重连突发）；quality=ok、validity=true |
| E4 | selftest 1000 VU / 20s | 194,593 QPS、p95 30.2ms、均值 14.64 核（目标同进程、整机饱和，仅作本机回归基线） |
| E5 | 环境核对 | `environment.limits`：dynamic_ports=64512、tcp_tw_reuse=1、somaxconn=65535；governor=performance |

### E3 与归档运行的对照（同目标、同脚本）

| 指标 | 归档 `run_20261130_014310` | 本次 E3 `run_20261130_024723` |
|---|---|---|
| 并发/爬坡 | 5000 VU，10/s | 5000 VU，**50/s**（更快压满，条件更严） |
| 时长 | 539s 中止 | **602s 完成** |
| 生成端错误 | 102,593（HTTP 23,475 + WS 79,118） | **0** |
| `local_socket_errors` / `shed_iterations` | 102,593 / 27,296 | **0 / 0** |
| 生成端 CPU | 15.14/16 核、调度 p99 168ms | 均值 1.00 核、p95 1.37 核、调度 p99 3 秒 >10ms |
| 健康/有效性 | critical、`generator_reasons=[ephemeral_port_exhaustion]`、validity=false | ok、无 reason、**validity=true** |
| 目标侧错误 | 210,755 | 518,879（目标同样抖动，生成端不再自伤） |

E3 的 CPU 峰值出现在 t=135s：目标 WS 抖动导致 5,000 VU 集中重连，1 秒内 `goroutines_created` 8,853/s、
瞬时 10.71 核、`mutex_wait` 14,665ms/s；随后回落。全 603 个采样点中 >2.5 核的只有 12 秒、>5 核 2 秒，
从未达到 CPU warn（85% = 13.6 核），健康状态全程 ok。这正是修复前后的关键差别：
**同样的目标抖动，归档运行把它放大成端口耗尽 + 15 核自伤，本次只留下 1 秒级抖动。**

E1a 的结论需要特别说明：**端口池满后，connect 的成本与是否失败无关**（内核要在已满的端口表里找可用端口）。
因此“风暴下 CPU 仍高”是测试靶机（60s FIN_WAIT_2 + 无思考时间）把连接率推到硬件上限的结果，
不是退避失效；退避把“必然失败的 connect”从 22,518 次压到 1,121 次，避免了更坏的自伤。
真正要求是**不要耗尽**：E1b/E2/E3 走的是正常路径。

## 8. 结论与边界

1. **5000 并发不是“压测机算不动”**：正常路径 1000 VU/26k QPS 约 1.4 核、2000 VU/34k QPS 约 1.8 核；
   5000 VU 稳态均值 1.00 核（目标抖动时 1 秒级峰值 10.7 核）。
2. **归档运行的失败链是“目标抖动 → 连接 churn → 生成端端口耗尽 → 内核 connect 自伤”**，
   路径已用可控靶机复现并在函数级确认（98.44% CPU 在 `syscall.connect`，约 20ms/次失败）。
3. **修复有效**：64,512 端口 + `tcp_tw_reuse=1` + 退避上限 10s + 风暴窗/释放空闲连接后，
   同规模 5000 VU/602s 运行 `local_socket=0`、`shed=0`、`generator_limited=false`、validity=true。
4. **报告口径要按序列均值**：旧文档引用的“0.66 核”是该 run 最后一个采样点（收尾阶段），
   稳态均值是 1.22 核。本次 E2 的 1.41 核属于同一水平，不是回归。
5. **仍需目标侧修复**：E3 的目标侧错误 518,879（几乎全是 `ws_dial_timeout`），
   目标容量结论必须在目标稳定后重跑；生成端已不再污染结论。
6. **硬件边界**：45W PL1 的移动级 CPU + WiFi 上联；更大压力需换服务器/有线网络或 v2 多机。
   5,000 VU 本身不是这台机器的上限，端口与目标才是。