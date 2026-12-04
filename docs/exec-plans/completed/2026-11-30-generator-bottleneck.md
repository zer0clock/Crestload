# 2026-11-30 生成端瓶颈：可诊断性与自伤修复

## 目标

让「压测机是否成为瓶颈、瓶颈是哪类资源」成为一次压测就能读出的事实，并消除生成端自伤（端口耗尽 + 失败风暴空转）。

成功标准：

1. 报告能回答：占用几核（`cpu_cores`）、是否端口耗尽（`local_socket` 计数与 `generator_reasons`）、是否有锁竞争（`mutex_wait_ms`）、goroutine 创建率、是否被退避（`shed_iterations`）。
2. CPU 曲线不再 0/1 交替；CPU 维度能正常触发 generator_limited。
3. 延迟目标复现实验（3000 VU × timeout 5s × mockapi 延迟 12s）能稳定复现 EADDRNOTAVAIL；修复后同场景 CPU 占用显著下降，且报告写明端口耗尽原因。
4. users=1000 对正常目标：`generator_limited=false`，`cpu_cores` 与 QPS 的比值稳定。
5. 五个必跑命令全绿；新增/修改代码 100% 覆盖。

## 非目标

- 分布式多机压测、多源 IP（下一期）。
- 目标端（被测服务）优化。
- 前端图表改造（只补字段与文案）。
- httptrace / 每请求分配等微优化：等 pprof 数据出来再单独计划。

## 背景

见 [根因分析](../../reports/2026-11-30-generator-limited-analysis.md)。一句话：目标先饱和（t=5s），超时导致连接 churn，1,063 条/秒 × TIME_WAIT 60s ≈ 63.8k 端口需求 > 28,232 可用端口，t=56s 起生成端本机端口耗尽，失败即重试把 16 核打满。

## 切片与状态

### S1 文档落盘 ✅
- 新增本计划与根因分析报告。
- 更新 `docs/exec-plans/active/README.md`、`docs/exec-plans/tech-debt-tracker.md`。

### S2 生成端 CPU 度量修正 ✅
- `internal/platform` 新增 `CPUSeconds()`：unix 用 `getrusage(RUSAGE_SELF)`，windows 用 `GetProcessTimes`，其它平台返回 false。
- `internal/health`：CPU 主口径改为 OS 计数器差分；`/cpu/classes/*` 仅用于 GC 占比，且仅在确有 GC 批次时更新（否则沿用上次值）。
- 新增诊断量：`cpu_cores`、`goroutines_created`（创建率/秒）、`runnable`、`mutex_wait_ms`（每秒锁等待毫秒）。
- `internal/hostmon` 同步输出 `process.cpu_cores`，不再被 clamp 截断。

### S3 端口预算与运行时诊断 ✅
- `internal/platform`：新增 `Limits.Container`，Detail 增加 `somaxconn`、`tcp_tw_reuse`、`tcp_max_tw_buckets`、`nf_conntrack_count/max`、`cgroup_cpu_max`、`gomaxprocs`。
- `internal/health/preflight.go`：端口预算改为最坏情况 `max(users, users × 60 / timeout)`，超过动态端口即告警并解释 TIME_WAIT；新增 `container_bridge_network` 告警。
- `internal/metrics`：`local_socket` 单独计数；`quality.generator_reasons` 输出 `ephemeral_port_exhaustion`；notes 带次数与结论；`validity.reasons` 标记容量结论不可用。

### S4 失败退避 + 错误热路径去锁 ✅
- 新增 `internal/engine/shed.go`：连续 3 次本地资源失败后关门，退避 200ms×2^n（上限 2s，±20% 抖动），成功即复位；`Wait` 未门控时只花一次原子读。
- `closedVULoop` / `arrivalWorker` 在每轮迭代前过闸；`vuHost.recordRequest`（HTTP 与协议的共同收口）喂状态。
- `internal/metrics/errors.go` 重写为无锁计数：热路径只碰原子量，消息与样本只在首次捕获时加锁；错误不再与 collector 主锁竞争。

### S5 pprof ✅
- `--pprof <addr>`（`serve` 与 `run`，默认关闭）：独立 `net/http/pprof` 监听，非 loopback 绑定会打印警告。

### S6 容器部署形态 ✅
- 新增 `docker-compose.host.yml` 与 `deploy/sysctl-99-crestload.conf`。
- `docs/docker.md`、`docs/operations.md` 补充 host 网络取舍、端口耗尽排查、pprof 抓取。

### S7 回归验证 ⚠️（部分）
- `examples/mockapi` 新增 `--delay-ms`，可构造必超时目标复现 churn。
- 实测（Windows）：2000 VU / timeout 1s / 45s → 97,705 次尝试、CPU 0.06–0.23（峰值 1.8 核）、`mutex_wait_ms` 峰值 1,109.9、`goroutines_created` 峰值 11,331/s、CPU 曲线相邻差分 >0.3 的次数为 0。
- 未复现 EADDRNOTAVAIL：Windows 上先打满目标 accept 队列（`conn_refused`）。Linux 现场的端口耗尽由单元测试覆盖分类/计数/原因码/退避路径。
- 未单独提交 `scripts/bottleneck-repro.ps1`：复现命令在根因分析报告第 6 节，手工执行更可移植。

## 公开契约变化（严格增量）

| 位置 | 新增 |
|---|---|
| `series[]` | `cpu_cores`、`local_socket_errors`、`goroutines_created`、`mutex_wait_ms`、`shed_iterations` |
| `generator` | `cpu_cores`、`goroutines_created`、`runnable`、`mutex_wait_ms` |
| `generator.system.process` | `cpu_cores` |
| `quality` | `generator_reasons[]` |
| `environment.limits` | `container`、`gomaxprocs`、`somaxconn`、`tcp_tw_reuse`、`tcp_max_tw_buckets`、`nf_conntrack_count`、`nf_conntrack_max`、`cgroup_cpu_max` |
| preflight | `container_bridge_network`；`port_budget_low` 语义加严 |
| CLI | `--pprof <addr>` |

`ReportSchemaVersion` 保持不变（只加可选字段）。

## 验收

- `go test ./...`、`go test -race ./...`、`go vet ./...`、`gofmt -l`、`scripts/check.ps1`、`node scripts/harness/check-all.mjs`。
- 新增代码 100% 覆盖（`internal/engine/shed.go`、`internal/metrics/errors.go`、pprof、mockapi delay、preflight 预算）。

## 风险与回滚

| 风险 | 处置 |
|---|---|
| 退避改变负载语义 | 只对本地资源错误生效；`shed_iterations` + `quality.notes` + `validity` 三重显性化 |
| CPU 口径切换导致历史报告不可横比 | 旧字段 `cpu` 语义保持，新字段并列 |
| 热路径去锁引入竞态 | `-race` 全量 + 并发测试 |
| pprof 暴露面 | 默认关闭、默认 loopback、非 loopback 绑定告警 |
| 端口预算加严误报 | 仅 warn，不阻塞 |

## 待办（下一期）

- 用 pprof 数据决定是否关闭默认 httptrace、复用每请求请求头 map、批量化错误上报。
- 分布式多机压测与多源 IP。
- `--pprof` 之外增加 run 级 profile 自动采集（运行中一键出火焰图）。
## 完成记录（2026-11-30）

验证命令与结果：

- `scripts/check.ps1` → gofmt/vet/`go test ./...`/`go test -race ./...`/build/cross build（linux/amd64）全部通过，`all checks passed`。
- `node scripts/harness/check-all.mjs` → dependencies / sizes / logging / naming / docs / coverage / ui 七组全 PASS。
- 覆盖率（profile 实测）：engine 100%、metrics 100%、health 100%、hostmon 100%、control 100%、exec 100%、model 100%、platform 100%、cmd/crestload 100%、examples/mockapi 100%。
- 现场复现（Windows，见根因分析 §6）：2000 VU / timeout 1s / 45s → 97,705 次尝试；`cpu` 0.06–0.23（峰值 1.8 核），相邻差分 >0.3 的次数 0；`mutex_wait_ms` 峰值 1,109.9；`goroutines_created` 峰值 11,331/s。

服务端部署（2026-11-30）：交叉编译 linux/amd64（version=dev-20261130）→ 服务器 /opt/crestload/app/dist → `Dockerfile.prebuilt` 重建 `crestload:dev`（旧镜像保留为 `crestload:prev`）→ 切 host 网络重建容器。容器 healthy，`crestload version` = dev-20261130，`--pprof` 可用；`ss` 显示 crestload 直接监听 8089（无 docker-proxy）。

对照实验（同脚本同目标）：1,000 VU 时 bridge 24,811 QPS / 生成端 1.62 核 vs host 24,261 QPS / 0.66 核（吞吐相同，host 省 2.5 倍 CPU）；3,000 VU 时 9,559 QPS、失败 4.91% 全为目标侧 `ws_dial_timeout`，生成端仅 0.09 核、`generator_limited=false`、`local_socket=0`。换算约 27µs CPU/请求，说明正常发压路径离上限很远。

遗留债务：TD-033（退避仅覆盖 local_socket）、TD-034（TIME_WAIT 未按 OS 建模）、TD-035（无脚本化复现）、TD-036（`mutex_wait_ms` 峰值来源未定位，疑似 VU 生命周期锁）。
