# 2026-11-30 压测机容量：5000 并发下的生成端自保与主机调优

## 目标

1. 用最新日志回答「5000 并发频繁失败是否压测机瓶颈」，并给出可复算证据。
2. 消除压测机在端口耗尽后的自伤（CPU 烧满 + 退避无效）。
3. 部署到压测机并在 5000 并发下验证：生成端不再是瓶颈，报告可判定目标侧上限。

成功标准见 [分析报告](../../reports/2026-11-30-5000vu-collapse-analysis.md) 第 8 节的验收表。

## 根因（已确认）

- `run_20261130_014310_10468413c1`：t≈216s 目标 WS 握手停顿（生成端 0.02 核）；t≈447s 端口耗尽后
  15.14/16 核、调度 p99 168ms、27,296 次退避。压测机是**第二瓶颈**，不是第一阶段瓶颈。
- 可控复现（1500 VU / timeout 500ms / 完全不响应的黑盒靶机）：22,518 次 `local_socket`、
  9.92 核；20s CPU profile **98.44% 在 `syscall.connect`**——端口池满后单次失败 connect
  约 20ms CPU（内核端口扫描），不是 crestload 热路径。
- 主机侧：sysctl 未应用（28,232 端口、`tcp_tw_reuse=2`）、governor=powersave、唯一上联是 WiFi。

## 切片与状态

### S1 诊断与可观测 ✅
- `--pprof` 只开监听；新增 `--pprof-contention`（mutex 1/5、block 1ms 采样）用于 `mutex_wait_ms` 归因。
- 新增 `docker-compose.pprof.yml`（仅回环 6060），`docs/docker.md` 补充用法。
- 教训：最初把 contention 采样默认塞进 `--pprof`，1000 VU 的 CPU 从 0.66 升到 1.52 核；已回滚为显式开关。

### S2 端口预算 v2 ✅
- `model.SocketDemand` + `runtime.Compiled.SocketDemand()`（HTTP 1 + reuse WS N，嵌套 transaction 递归、按名去重）。
- `health.PreflightWithDemand`：常驻 + churn（`tcp_tw_reuse=1` 时折减 1/4），文案给出 sysctl 命令；
  `control.Deps.PreflightWithDemand` 可选注入，旧 `Preflight` 保持不变。

### S3 风暴自保 ✅
- shed 风暴窗 1s：成功不再立刻解锁；首个风暴沿释放 HTTP 空闲连接；
- 退避上限 2s → **10s**：端口排空需要 60s，2s 上限等于每分钟重跑几十次必然失败的内核扫描。

### S4 热路径（按 profile 判定跳过）✅
- 决策表：syscall/内核 ≥60% → 不做微优化。实测 98.44% 在 connect，故跳过；
  稳态 1000 VU 的单价与历史一致（见验证 E2）。

### S5 主机调优与部署 ✅
- 应用 `deploy/sysctl-99-crestload.conf`（64,512 端口、tw_reuse=1、tw_buckets 262144、somaxconn 65535、conntrack 1048576）；
- governor=performance；cross 产物 gzip 上传（rz 上传 33MB 会超时）；
- `Dockerfile.prebuilt` 重建镜像，host 网络 + `docker-compose.pprof.yml` 重启。

### S6 验证（E1–E5）
见分析报告第 7 节；命令与产物路径一并记录。

## 公开契约变化（增量）
| 位置 | 新增 |
|---|---|
| CLI | `--pprof-contention`（serve/run） |
| config/report | 无字段变更；`ReportSchemaVersion` 不变 |
| 内部 | `model.SocketDemand`、`health.PreflightWithDemand`、`control.Deps.PreflightWithDemand`、`runtime.Compiled.SocketDemand` |

## 验收
- `go test ./...`、`go test -race ./...`、`go vet`、`gofmt -l`、`scripts/check.ps1`、`node scripts/harness/check-all.mjs`。
- 覆盖率 100%（新增代码全部有断言）。

## 风险与回滚
| 风险 | 处置 |
|---|---|
| sysctl 影响同机其它服务 | 只改端口/TIME_WAIT/backlog/conntrack；回滚删除 `/etc/sysctl.d/99-crestload.conf` 后 `sysctl --system` |
| 新镜像异常 | `docker tag crestload:prev crestload:dev` + 重建容器 |
| 10s 退避改变负载语义 | 仅 `local_socket`；`shed_iterations`/notes/validity 显性 |
| contention 采样影响 CPU 对比 | 默认关闭；容量对比禁用 |

## 完成记录（2026-11-30）

代码：`--pprof-contention`（默认关闭，避免污染容量对比）、`model.SocketDemand`、
`health.PreflightWithDemand`（常驻 + churn，tw_reuse 折减）、shed 风暴窗 + 释放空闲连接 + 10s 上限；
新增 `scripts/bottleneck-repro.sh`、`docker-compose.pprof.yml`，`make cross` 增加 mockapi。

门禁：`scripts/check.ps1` → gofmt/vet/test/race/build/cross 全部通过（`all checks passed`）；
`node scripts/harness/check-all.mjs` 7/7 PASS，覆盖率 100%。

部署：linux/amd64 sha256 `09a5ffee…` → `/opt/crestload/app/dist` → `Dockerfile.prebuilt` 重建
`crestload:dev`（旧镜像保留 `crestload:prev`）→ host 网络 + `docker-compose.pprof.yml` 重启；
`environment.limits` 回显 64,512 端口、`tcp_tw_reuse=1`、somaxconn 65535。
验证结束后用不带 pprof 覆盖的 compose 命令重启，恢复常驻形态；`docker-compose.pprof.yml` 保留在服务器供复现。

实测（详见 [分析报告](../../reports/2026-11-30-5000vu-collapse-analysis.md) §7）：

| # | 结果 |
|---|---|
| E0 旧二进制端口风暴 | 22,518 次 local_socket、9.92 核、98.44% CPU 在 `syscall.connect` |
| E1a 新二进制同场景 | local_socket 1,121（−95%），退避生效 |
| E1b 可行 churn | local_socket 0、0.06 核、sched p99 0.1ms |
| E2 1000 VU | 26,214 QPS / 1.41 核（基线序列均值 1.22 核，无回归） |
| E3 5000 VU / 602s | completed；生成端错误 0、local_socket 0、shed 0、均值 1.00 核；validity=true；目标侧 515,373 次 ws_dial_timeout |
| E4 selftest | 194,593 QPS / 均值 14.64 核（同进程目标，机器饱和基线） |
| E5 主机 | governor=performance、sysctl 生效 |

遗留：TD-036（mutex_wait 归因，已提供 `--pprof-contention`）、TD-037（端口耗尽熔断未做）、
TD-038（示例场景无思考时间，瞬时失败会放大成 CPU 饱和）。