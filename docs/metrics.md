# 指标与生成端健康口径（internal/metrics、internal/health、internal/platform）

本文说明 crestload 运行期指标的统计口径、快照字段来源，以及生成端健康状态的判定规则。
实现位置：

- `internal/metrics`：请求/事务计数、HDR 延迟、1 秒序列、错误采样、快照。
- `internal/health`：runtime/metrics 采样、阈值状态机、Preflight、Environment。
- `internal/platform`：操作系统资源上限（动态端口、文件句柄、RSS）。

## 1. 请求（Request）与事务（Transaction）

每次目标侧 HTTP 尝试计为一次请求，由引擎在 `exec.Host.Do` 返回后调用
`RecordRequest(name, outcome, elapsed, bytesIn, bytesOut, errClass)`
记录一次。每个业务事务结束时调用 `RecordTransaction(name, outcome, elapsed)`。

outcome 只有三种，分别累计：

| outcome | 含义 | 计入 QPS/TPS 分子 | 记录延迟 | 失败率分子 |
|---|---|---|---|---|
| `success` | 目标返回且通过断言 | 是 | 是 | 否 |
| `target_error` | 目标/断言侧失败（HTTP 错误码、超时、校验失败） | 是 | 是 | 是 |
| `generator_error` | 压测机自身失败（DNS、连接池、脚本执行等） | **否** | **否** | 是 |

设计要点：

- 目标侧吞吐只衡量“能打到目标并拿到结果”的请求，因此
  `qps = (success + target_errors) / elapsed`，生成端错误不计入 QPS 分子；
  生成端错误仍计入 `total` 与 `generator_errors`，保证三类计数相加等于请求总数。
- 生成端错误不写入延迟直方图，避免压测机自身故障污染目标 P99。
- `RecordRequest` 的 `errClass` 参数仅为引擎接口对齐保留；错误分类与采样统一走
  `RecordError`，避免同一次错误被重复计数。
- 每个请求名/事务名独立累计，快照按 name 字典序排序输出。

### 速率（Rate）

对请求与事务分别计算 `model.Rate`：

- `total = success + target_errors + generator_errors`
- `Avg = (success + target_errors) / elapsed_seconds`（实际 elapsed，最终报告用 `FinalSnapshot` 的精确时长）
- `SuccessAvg = success / elapsed_seconds`
- `Current = 最近 10 个完整 1 秒桶的 QPS 值平均`；不足 10 个时按已有桶平均；还没有 Tick 的桶时为 0。
  收尾时控制层用 `TickFinal` 关闭最后一个不完整桶，该点标记 `partial=true`，**不进入 current 窗口**；
  它的请求/事务仍计入 totals 与 series 尾点
- `FailureRate = (target_errors + generator_errors) / total`（total 为 0 时为 0）

TPS 公式与 QPS 完全相同，只是数据源为事务。

## 2. 延迟（HDR Histogram）

- 依赖：`github.com/HdrHistogram/hdrhistogram-go v1.4.0`（go.mod 由项目统一维护）。
- 参数：最低可分辨值 1µs，最高可跟踪值 120s，3 位有效数字（`New(1, 120_000_000, 3)`）。
- 每个指标名持有自己的累计直方图与 1 秒区间直方图，由该指标的 `sync.Mutex` 保护；
  直方图在首次记录延迟时才分配（只有生成端错误的指标不占内存）。
- 记录范围：`success` 与 `target_error`；`generator_error` 不记录。
- 分位数 P50/P90/P95/P99 由 HDR 分位查询得到；`avg` 与 `max` 用采集时记录的
  精确微秒值计算，不受桶宽影响；`count` 等于 success + target_errors。
- 快照中的整体延迟（`Latency.Request` / `Latency.Transaction`）是各指标名累计直方图
  的合并结果，因此 `count` 与各 name 的 count 之和一致。
- 序列点中的 `P95RequestMS` / `P95TransactionMS` 是最近一个完整 1 秒桶的区间 P95：
  Tick 时把各指标区间直方图合并后取 P95，并把区间直方图清零。

## 3. 时间序列（1 秒桶）

控制层每秒调用一次 `Tick(now, gen)`；运行停止时调用一次 `TickFinal(now, gen)`。
`now` 必须是**区间关闭时刻**：调用方先完成健康采样，再取时间戳并立即调用，使本桶计数与 `dt`
覆盖同一窗口（旧实现沿用 ticker 时间戳，健康采样变慢时分子与分母错位，见 TD-050）：

- 关闭当前区间：交换并清零所有区间计数与区间直方图；追加一个 `model.SeriesPoint`。
- `TickFinal` 与 `Tick` 共用同一实现，只是把点标记为 `Partial=true`：它覆盖不足一整秒，
  因此 current 速率只平均非 partial 的点（见 §1 速率），业务图表也不绘制 partial 点
  （`web/static/js/chart-data.js` 的 `runBusinessRows`）。
- `T`：距运行开始的整秒数。
- `QPS/QPSuccess/TPS/TPSSuccess`：本桶计数 / 本桶实际时长（正常为 1s，边界抖动按实际时长归一）。
- `TargetErrors/GeneratorErrors`：本桶请求侧的对应计数。
- `Users`：最近一次 `SetUsers` 的 active 用户数。
- `CPU/GCCPU/SchedP99MS`：最近一次健康采样值（来自 `gen`）。
- 保留上限：`Options.SeriesLimit` 默认 14400（4 小时 × 1Hz），超出后丢弃最旧点。
- 快照窗口：`Snapshot(now, false)` 只返回最近 600 个点（API 默认），
  `Snapshot(now, true)` 与 `FinalSnapshot` 返回全部保留点；`Series()` 返回全部保留点的副本。

## 4. 错误采样

`RecordError(class, side, message, sample)` 由引擎/脚本运行时调用：

- 错误按 `class + side` 聚合，`count` 累加全部出现次数，`first_seen/last_seen` 记录首末时间。
- 最多保留 **50 类**：49 个具名类 + 1 个 `other` 溢出类；超出部分计入 `other`，
  不会丢计数。
- 每类最多保留 **3 条样例**（去重后按出现顺序，`Sample` 字段用换行连接）。
- `message` 截断到 **1KiB**（UTF-8 边界安全），`class` / `side` 也做了长度上限；
  `class` 为空记为 `unknown`，`side` 为空记为 `generator`。
- 快照 `Errors` 按 count 降序、class/side 升序排序，最多 50 条。

## 5. 指标基数上限

- 请求名与事务名各自最多 **1000 个**（含 `other`）。
- 新 name 超过上限时合并进保留名 `other`，计数不丢失；同时在
  `Quality.Notes` 中记录一条 warning：
  `metrics: request metric cardinality exceeded 1000; ...`（每个命名空间只记一次）。
- 空 name 归一为 `unnamed`，非法 UTF-8 会被修正，超长 name 截断到 256 字节。
- 说明：指标名来自脚本/场景配置，属于受信输入；上限用于防止意外或恶意脚本耗尽内存。

## 6. 快照与质量（Quality）

`Snapshot(now, includeSeries)` 在只读锁内复制指标引用后生成不可变副本，包含：

- `RunID/Name/Status/StartedAt/ElapsedSeconds/Config/Script/Users`
- `QPS/TPS`（公式见上）
- `Latency`、`Requests`（按 name 排序）、`Transactions`（按 name 排序）、`Errors`
- `Generator`：最近一次健康快照
- `Quality`：
  - `health_state` 取最近一次健康采样的 state（未采样时视为 ok）
  - `generator_limited = (health_state == critical)`，与契约一致
  - `notes` 包含内部 warning（如基数超限）与生成端 critical 提示
- `Preflight`：若通过 `SetPreflight` 注入则原样带出
- `Series`：按 `includeSeries` 截取

`FinalSnapshot(now)` 使用 `now - StartedAt` 的最终精确时长重算 Avg，
设置 `FinishedAt`；若状态仍为 active 则标记为 `completed`（调用方已 SetStatus 终态时保持不变），
并带出全部 series 与质量标记。

`Collector` 额外提供 `SetStatus`、`SetPreflight` 两个可选集成方法；契约要求的
`New/RecordRequest/RecordTransaction/RecordError/SetUsers/Tick/Snapshot/FinalSnapshot/Series`
签名保持不变。并发安全：计数为原子量，name 表用读写锁，延迟直方图用各指标互斥锁；
`-race` 测试覆盖并发记录 + Tick + 快照。

## 7. 生成端健康（internal/health）

每秒 `Sample(now)` 一次，读取以下 runtime/metrics（精确名称）：

| 指标 | 用途 |
|---|---|
| `/cpu/classes/total:cpu-seconds` | CPU 总时间（累计） |
| `/cpu/classes/idle:cpu-seconds` | 空闲 CPU 时间（累计） |
| `/cpu/classes/gc/total:cpu-seconds` | GC 占用 CPU 时间（累计） |
| `/sched/latencies:seconds` | 调度延迟直方图（累计，取区间差分 P99） |
| `/sched/goroutines:goroutines` | goroutine 数 |
| `/memory/classes/total:bytes` | 进程内存总量（HeapMB） |

计算口径：

- `CPU = ((total - idle) 的区间增量 / elapsed) / CPUs`，钳制到 [0,1]。
- `GCCPU = gc/total 的区间增量 / total 的区间增量`，钳制到 [0,1]，即 GC 占全部 CPU 时间的比例。
- `SchedP99MS = 区间内 /sched/latencies 差分直方图的 P99`（首采样用累计直方图；
  区间无样本时沿用上次值）。
- `RSSMB` 来自 `platform.RSSMB()`。

阈值与状态机（默认值；`model.HealthThresholds` 中零值取默认）：

| 信号 | warn | critical |
|---|---|---|
| CPU 忙占比 | 0.85 | 0.95 |
| GC CPU 占比 | 0.10 | 0.20 |
| 调度 P99 | 2ms | 10ms |

- 进入 warn / critical 需要 **连续 3 次** 采样超过对应阈值（逐信号计数，满足任一信号即可升级）。
- 一旦当前瞬时值低于当前状态对应阈值，立即降级；降级不要求连续次数。
- 事件最多保留 100 条：记录状态变化，以及 critical 期间出现的不同关键信号（相同 critical 原因不重复刷事件）。
- `Limited()` 在**出现过** critical 后保持为 true（latch），用于标记本次运行结果可能受生成端影响；
  快照里的 `GeneratorLimited` 则严格按 `当前 health_state == critical` 计算（契约要求）。
- 第一个采样仅建立累计基线，CPU/GCCPU 返回 0；第二个采样起输出区间速率。

`Preflight(cfg, dataDir)` 只返回 warning，绝不阻塞启动：

1. `data_dir` 可写性（MkdirAll + 临时文件写入/删除）；
2. `platform.Detect()` 的连接预算（文件句柄、动态端口）；
3. `base_url`、`ws_base_url` 主机 DNS（各 3 秒超时；IP 字面量跳过解析）；
4. 平台资源信息（level=info）。

`Environment()` 返回 hostname、os/arch、CPUs、Go 版本、`internal/version` 的 crestload 版本、
启动时间与平台 limits（`limits` map，含 dynamic_ports / max_open_files / 平台 Detail）。

## 8. 平台资源（internal/platform）

`Detect()` 与 `RSSMB()` 按构建标签分为 Windows / Unix：

- **Windows**：`HKLMSYSTEMCurrentControlSetServicesTcpipParameters` 的
  `DynamicPortRangeStartPort` + `DynamicPortRangeNumberOfPorts`
  （未配置时回退 49152 / 16384，即默认 49152–65535）；`MaxOpenFiles = 0`（无低句柄上限）；
  RSS 用 `K32GetProcessMemoryInfo`（psapi 回退）读取进程工作集。
- **Unix**：`syscall.Getrlimit(RLIMIT_NOFILE)` 取 soft limit；
  动态端口读 `/proc/sys/net/ipv4/ip_local_port_range`（缺失则 0）；
  RSS 优先 `/proc/self/statm`，回退 `syscall.Getrusage(RUSAGE_SELF).Maxrss`
  （Linux/BSD 为 KB、macOS 为字节）。
- 其他平台：返回空 limits、RSS 0。

`Limits.Detail` 携带 `dynamic_port_start/end`、来源等可追溯信息，供环境报告展示。

## 9. 验证

`internal/metrics`、`internal/health`、`internal/platform` 的单元测试覆盖：

- QPS/TPS 三类 outcome 公式、失败率、per-name 聚合与排序、bytes、整体延迟合并；
- 当前速率（最近 10 个完整 1 秒桶）与累计 Avg（实际 elapsed）；
- HDR 分位精度（1µs–1000µs 精确）、序列窗口（600/全部）、SeriesLimit 截断；
- 错误采样（50 类上限、3 条样例、1KiB 截断、other 溢出）；
- 指标基数上限与 other 合并、Quality warning；
- FinalSnapshot 最终时长/FinishedAt/quality、空快照、并发记录 + Tick + 快照（-race）；
- 健康阈值注入（假采样器）：连续 3 次升级、立即降级、事件上限、Limited latch、GC/调度 P99 口径；
- Preflight（dataDir、DNS 3s、连接预算、IP 跳过解析）与 Environment 字段；
- Windows/Unix 构建标签与平台检测。

运行命令（Windows 本机需要 cgo 才能启用 race；仓库自带 Go 工具链见 `scripts/env.ps1`）：

```powershell
. scripts/env.ps1
$env:CGO_ENABLED = '1'   # 需要能用的 gcc（如 w64devkit）
go test -race ./internal/metrics ./internal/health ./internal/platform
```

无 C 编译器时可退化为不带 `-race` 的 `go test ./internal/metrics ./internal/health ./internal/platform`。


## 8. 压测机系统指标（v1.1，internal/hostmon）

hostmon 是服务常驻的独立采样器，与某次 run 解耦；每 1s 采样一次，保留 900 个
SystemPoint（15 分钟）。它只做监控，不进入 HTTP 请求热路径。

| 指标 | 单位 | 来源/口径 |
|---|---|---|
| system CPU | 0..1 | cpu.Times 前后差分：busy=total-idle-iowait；总 CPU 与 per-core 均计算 |
| 内存 used/available | MB、0..1 | mem.VirtualMemory；used_percent=used/total |
| swap | MB、0..1 | mem.SwapMemory |
| load avg | 数值 | Unix load.Avg；Windows 不提供，Available=false |
| 磁盘使用 | MB、0..1 | disk.Partitions(false)+disk.Usage；每 5s 刷新；DataDir 所在卷单独标记 |
| 磁盘 IO | MB/s、IOPS | disk.IOCounters 累计值差分；按设备 top-N；分区可能重复计数，best effort |
| 网络 IO | MB/s、pps | net.IOCounters(true) 累计值差分；包含 loopback |
| 进程 RSS/heap/goroutine | MB/个 | platform.RSSMB + runtime/metrics |
| 进程 IO/线程/句柄 | MB/s、个 | gopsutil/process；平台不支持时 Available=false |
| 主机信息 | — | host.Info/cpu.Info：OS、内核、CPU 型号、逻辑核、内存总量、uptime |

### 单位与可用性

- 百分比统一为 0..1，UI 展示时换算为 0..100%。
- 内存/磁盘容量使用 MiB（字段名 MB，按 1024² 计算）。
- 不可用指标一律 available=false 并显示 N/A，不用 0 伪装。
- 首样本 CPU/IO 只有差分基线，available=false，UI 显示“预热中”。
- 计数器回绕/重置：本秒速率记 0，不出现负值。

### 运行序列与快照

- SeriesPoint.System 携带每秒紧凑标量；
- Snapshot.Generator.System 携带当前完整快照（含设备/网卡数组）；
- /api/v1/host 返回当前完整快照 + 最近 N 秒 SystemPoint；
- run SSE 的 event: point 每秒携带一个 SeriesPoint；完整 snapshot 仍负责表格。

### 主机健康与结果质量

hostmon 内部阈值（当前不可配置）：

- 内存 used_percent ≥0.90 → warn；≥0.96 → critical
- 数据盘 UsedPercent ≥0.90 → warn；≥0.95 → critical
- 系统 CPU 高不单独判 critical（压测时高 CPU 是预期）

规则：

- SystemSnapshot.Health 是主机系统级状态；GeneratorSnapshot.State 仍是 crestload
  进程级状态（CPU/GC/调度）。
- 运行结束若主机为 critical：Quality.GeneratorLimited=true，并写入人类可读 note；
  warn 只写 note。
- 整机指标包含压测机上的被测服务/其他进程；本地压测时要结合 process CPU 解读。
- 旧报告没有 system 字段时，UI 显示旧版本无数据，不参与质量判定。

## 10. 多协议操作口径（v1.2）

- 非 HTTP 接口一次执行同样通过 `RecordRequest` 记一次请求指标：WebSocket send/receive、
  MySQL query/exec、ClickHouse HTTP 查询、Kafka produce/consume。
- outcome 口径不变：目标拒绝/超时/断言失败为 target_error；本地 socket/连接池/生成端资源
  问题为 generator_error；HTTP/CK 的状态码、MySQL 语法错误、Kafka broker 错误按目标侧处理。
- 事务 TPS 由 v2 `transactions` 的显式事务包裹记录，名称为用户事务名；QPS 按 endpoint 名聚合。
- 错误 class 以协议前缀区分：`ws_*`、`mysql_*`、`clickhouse_*`、`kafka_*`；
  HTTP 保持既有 class。
- 延迟为客户端观测的完整操作墙钟时间：MySQL 包含查询与读取（capture 时扫描行到 max_rows）、
  ClickHouse 包含 HTTP 往返与响应读取、Kafka consume 为一次轮询等待、WebSocket 包含拨号（reuse
  时仅收发）。

## 11. 负载模型调度指标（v1.3）

开模型（`constant-arrival-rate`/`ramping-arrival-rate`）额外统计生成端调度能力，
与目标侧 QPS/TPS 严格分开：

| 字段 | 含义 | 口径 |
|---|---|---|
| `scheduled_iterations` | 调度器计划发出的迭代数 | 每个 10ms tick 按 rate×dt 累积取整；只表示“计划” |
| `dropped_iterations` | 因 VU 池与队列已满而未开始的迭代 | 每 drop 一次计数 +1；不进 QPS/TPS 分子 |
| `iteration_lag` | 实际开始时间 − 计划开始时间 | P99/max/count，HDR 直方图（1µs–120s）；开模型独有 |

- `dropped_iterations` 比例 >1% 时，报告 `quality.notes` 追加“arrival-rate scheduler
  dropped iterations”，提示生成端未跟上计划；阈值可用 `dropped_iterations` 全局指标做门禁。
- 闭模型（VU）没有 scheduled/dropped；退坡通过停止 VU 实现，指标口径不变。
- `iteration_lag` 是 coordinated omission 的可见化信号：lag 持续上升说明生成端饱和，
  不能把该段延迟当作目标容量结论。详见 [负载模型](load-model.md)。

## 12. 诊断与有效性（v1.4）

### 12.1 状态码分布

HTTP 响应按 100–599 逐码计数（`RecordStatus`），报告 `status_codes[{code,count}]`。
传输失败（无响应）不进入分布，仍按错误 class 统计。ClickHouse 走 HTTP 接口同样计入；
MySQL/WebSocket/Kafka 没有 HTTP 状态码，只出现在错误表。

### 12.2 延迟四段分解

启用 httptrace（默认开启，`http.disable_timing` 或 `--no-http-trace` 关闭）时，按请求记录：

| 段 | 定义 |
|---|---|
| dns | DNS 查询耗时（仅新建连接且真正走 DNS 时非 0） |
| connect | TCP 建连耗时 |
| tls | TLS 握手耗时（仅 https） |
| ttfb | 请求开始到收到首字节 |
| transfer | 总耗时 − ttfb（读响应体） |

报告 `latency.breakdown` 给出各段 p95/avg/count。0 值表示该段未发生（连接复用/明文），
不计入平均。分解用于回答“慢在网络、握手、服务端还是传输”。

### 12.3 结果有效性（validity）

运行结束时 control 计算 `validity{ok,reasons[]}`，`ok=false` 表示该次结果不应作为容量结论：

- 生成端 health critical（latch）；
- 开模型 dropped 比例 >1%；
- 运行被 abort/interrupted；
- 样本不足（<5s 或 <100 请求）；
- preflight critical。

旧字段 `quality.generator_limited` 保留，含义不变。

### 12.4 稳态窗口（warm-up）

`warmup_seconds` 指定预热时间。报告 `steady` 段给出预热后 1s 序列的聚合：
平均 QPS/TPS、每桶 P95 的平均、目标端/生成端错误总数。
注意：`steady.p95_request_ms` 是**每秒 P95 的平均**，用于趋势判断；精确分位数仍以
全量 HDR 的 `latency.request` 为准。

## 13. 分组与自定义指标（v1.5）

### 13.1 group 维度

请求/接口/事务可以声明 `group`：

~~~yaml
# v1
- request: {path: /login, group: auth}
- transaction: {name: checkout, group: buy, steps: [...]}
# v2
- name: health
  protocol: http
  group: api
  http: {path: /healthz}
- name: browse
  group: tx
  steps: [...]
~~~

同一个 group 内聚合 QPS/TPS/P95/失败率，报告 `groups[]`：

~~~json
{"name":"checkout","requests":1200,"qps":40.2,"p95_ms":85.1,"failure_rate":0.01,
 "transactions":300,"tps":10.0}
~~~

- group 通过 context 传递：事务内请求继承事务 group，请求级 group 覆盖；
- 上限 100 个 group，超出折叠进 `other`（计数不丢）；
- group 不改变 QPS/TPS 主口径，只是额外切片。

### 13.2 自定义指标（Starlark）

```python
orders = metric.counter("orders")      # 累加
depth = metric.gauge("queue_depth")    # 取最后值
latency = metric.trend("checkout_ms")  # 观测值，报告 p50/p95

def task():
    orders.add(1)
    depth.add(8)
    latency.add(42.5)
add_task("task", task)
```

- 三个方法统一为 `add(value)`；counter 记录总和，gauge 记录最后值，trend 记录分布。
- 只能在 VU 执行阶段调用（注册阶段报错）；名称 `[A-Za-z_][A-Za-z0-9_.-]{0,63}`。
- 上限 100 个指标名，超出折叠进 `other`；NaN/Inf 忽略。
- 报告 `custom_metrics[]`：`count/sum/last/min/max`，trend 额外 `p50/p95`。
- 与主指标分开：自定义指标不进入 QPS/TPS/阈值（阈值可用 `custom` scope 留待后续）。


## 15. 生成端瓶颈诊断字段（v1.2）

这一组字段回答的是「压测机自己是不是瓶颈、瓶颈是哪类资源」，与目标侧指标无关。

| 字段 | 位置 | 含义 |
|---|---|---|
| `cpu` | generator / series | 进程 CPU 占整机比例（0..1，16 核机器上 0.99 ≈ 15.8 核） |
| `cpu_cores` | generator / series / system.process | 进程 CPU 的绝对核数（不截断）；与 `cpu` 同源 |
| `goroutines_created` | generator / series | goroutine 创建率（个/秒）。每条新连接产生 2 个 goroutine，是连接 churn 的代理 |
| `runnable` | generator | 当前可运行 goroutine 数（调度队列深度） |
| `mutex_wait_ms` | generator / series | 每秒因锁等待损失的毫秒数；>1000 表示超过一个核被锁竞争吃掉 |
| `local_socket_errors` | series | 每秒本地 socket 资源失败次数（EADDRNOTAVAIL / EMFILE 等） |
| `shed_iterations` | series | 每秒被生成端退避延迟的迭代次数 |
| `generator_reasons` | quality | 机器可读原因码，当前有 `ephemeral_port_exhaustion` |

口径说明：

- **CPU 不再来自 `/cpu/classes/*`**。Go 只在 GC 结束时累计这些计数，1Hz 采样会得到 0 与 1 交替，
  且 `escalationSamples=3` 使 CPU 永远无法触发 critical。现在用 OS 进程计数器（Linux `getrusage`、
  Windows `GetProcessTimes`），`/cpu/classes/*` 只保留给 `gc_cpu`，且仅在确有 GC 批次时刷新。
- 生成端的 `local_socket` 及带协议操作前缀的本地资源错误共用计数，错误明细保留原分类。出现时
  `quality.generator_reasons` 与 `validity.reasons` 会同时标记本次容量结论不可用。
- 旧报告没有这些字段，读取端必须按「缺省为 0 / 无原因」处理。

## 14. 目标侧指标（Prometheus，v1.7）

运行配置 `target_metrics` 在压测期间按间隔抓取目标环境 Prometheus 指标，随报告持久化：

```yaml
target_metrics:
  url: http://prometheus:9090
  interval_seconds: 5          # 0 表示使用默认 5s
  timeout_ms: 3000
  headers: {Authorization: "Bearer t"}
  queries:
    - {name: target_cpu, query: "avg(rate(node_cpu_seconds_total[1m]))"}
    - {name: queue_depth, query: "sum(kafka_consumergroup_lag)"}
```

CLI：`--prometheus-url URL --prometheus-metrics name=expr,name2=expr2 [--prometheus-interval 5s]`。

- 每条 query 用 Prometheus HTTP API `/api/v1/query`，返回 vector 时对多序列求和；
- 采样点写入报告 `target_metrics.samples[]`（时间 + 各指标值），汇总为 `summary[]`（min/mean/max/last/samples）；
- 抓取失败不中断压测：记录 `errors` 次数与 `last_error`，保留已有样本；上限 600 点；
- 与生成端指标并列展示在 HTML 报告「目标侧指标」表，可用于区分“压不上去”是生成端还是目标端瓶颈。
