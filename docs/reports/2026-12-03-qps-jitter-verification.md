# QPS 抖动修复与 5k/10k VU 验证（2026-12-03/04）

## 结论

1. 三处代码缺陷已修复并回归：raw 采样未接线（TD-051）、Tick 时间戳错位（TD-050）、图表绘制 partial 桶（TD-052）。
2. 并发 10–100 VU 的逐秒 QPS 波动为 1–4%，是 1 秒桶的统计涨落与闭环耦合，不是计数错误；用独立靶机计数对账，客户端 QPS 与靶机真实计数的比值为 1.000 ± 0.7%。
3. 爬到 5000 VU 后 QPS 不再增长，是链路/靶机饱和：服务器生成端只用了 2.0–2.8 核（16 核中的 13–18%），逐秒 QPS 与 p95 的相关系数为 −0.60。

## 版本与证据

- 工作区基于 `0e4f1f1` 加本次修复；本地二进制由当前工作区构建。
- 服务器 192.0.2.123（i7-12650H，16 线程，31.8 GB，容器）版本 `dev/none`，无法证明与工作区逐字节一致；其 series 已带 `partial` 字段，说明构建晚于 TD-045。三处修复的服务器侧验证受此限制，修复本身以本地构建与单测为准。
- 服务器在 2026-12-03 23:45 前后重启（`/api/v1/system` 的 `uptime_seconds=16`），其 127.0.0.1:8080 靶机在重启前已退出。

## 修复

| 缺陷 | 位置 | 修复 | 回归用例 |
|---|---|---|---|
| raw 采样未接线 | [manager.go](../../internal/control/manager.go) | `Manager.Start` 传 `Raw: m.deps.Raw` | `TestManagerPassesRawOptionsToEngine`、`TestCmdRunRawOutput` |
| TD-050 时间戳错位 | [manager.go](../../internal/control/manager.go)、[selftest.go](../../cmd/crestload/selftest.go) | 健康采样之后再取区间关闭时刻 | `TestRunLoopTickUsesCloseTimeAfterHealthSample` |
| partial 桶入图 | [chart-data.js](../../web/static/js/chart-data.js) | `runBusinessRows` 过滤 `partial === true` | `runBusinessRows drops the partial final bucket` |

修复前失败、修复后通过的证据：

- `go test ./internal/control -run 'TestManagerPassesRawOptionsToEngine|TestRunLoopTickUsesCloseTimeAfterHealthSample'`：修复前 `FAIL`（无样本；时间戳滞后 151.0982ms），修复后 `ok`。
- `go test ./cmd/crestload -run 'TestCmdRunRawOutput$'`：修复前 `FAIL`（no raw samples written），修复后 `ok`。
- `node --test --test-name-pattern "partial final bucket" web/test/chart-data.test.js`：修复前 3 !== 2 失败，修复后通过。

门禁：`scripts/check.ps1`（gofmt、vet、go test、go test -race、Windows/Linux 构建）通过；`node scripts/harness/check-all.mjs` 7/7 通过。

## 5000 VU 实验

### 本地：固定工作区构建，20 个回环靶机分片

5000 VU，0→5000 用 120 s，保持 40 s。生成端进程可见 8 个 CPU（`gomaxprocs=8`），20 个靶机进程与生成端同机。

| 指标 | 值 |
|---|---|
| 请求 / 成功 / 错误 | 3,244,029 / 3,244,029 / 0 |
| 平均 QPS | 20,125 |
| 请求 P95 / P99 | 287.7 / 411.1 ms |
| 保持窗口 QPS | 21,408 ± 1,820（CV 8.5%） |
| 保持窗口 P95 | 331 ms |
| corr(逐秒 QPS, P95) | −0.67 |
| 生成端进程 CPU | 2.3–3.0 核（8 核中的 29–37%） |
| 整机 CPU | 97–100%（20 个靶机进程占满其余核） |

QPS 与并发无关的部分由靶机决定：每 VU 在 288 ms 的 P95 下只能完成约 3 次请求/秒，5000 VU 合计约 2 万 QPS；生成端仍有 5 个核空闲。

### 服务器：5000 VU 经 WiFi 打本机靶机

脚本 `scr_20261203_6d7b9526b9a8`（HTTP-only probe），目标 `http://192.0.2.107:18080`，5000 VU，0→5000 用 120 s，保持 60 s。

| 指标 | 值 |
|---|---|
| 请求 / 成功 / 错误 | 6,752,009 / 6,751,907 / 102（`timeout`，0.0015%） |
| 平均 QPS | 37,265 |
| 请求 P95 | 209 ms |
| 保持窗口 QPS | 42,573 ± 5,300（CV 12.4%） |
| 保持窗口 P95 | 379 ms |
| corr(逐秒 QPS, P95) | −0.60 |
| 生成端 CPU | 2.0–2.8 核（16 核中的 13–18%） |

QPS 在约 1000 VU 后进入平台（37k–50k），继续加到 5000 VU 不再增长；P95 从 17 ms 涨到约 400 ms。服务器生成端只占 2–3 核，说明上限在 WiFi 链路与单靶机进程，不在生成端。

### 作废的一轮

23:37 的 5000 VU 回环运行全部为 `conn_refused`（31,413,928 次目标错误，成功 0），因为服务器 `127.0.0.1:8080` 靶机已退出；随后服务器重启，该轮不作为结论依据。


## 部署到服务器 Docker（2026-12-04）

- 新二进制 `dist/crestload-linux-amd64` SHA-256 `e4ff82911b66b681de610c569c1419fdc84c0db7a111332cdfa85568311a9311`，服务器校验一致。
- `docker build -f Dockerfile.prebuilt --build-arg RUNTIME_IMAGE=alpine:latest --build-arg VERSION=dev -t crestload:dev .` 成功，旧镜像保留为 `crestload:prev`。
- `docker compose up -d --no-build --force-recreate` 后容器 healthy（host 网络），`/api/v1/about` 返回 dev，`/api/v1/healthz` 返回 ok。
- 服务端 `/js/chart-data.js` 第 170 行含 `point.partial !== true`，确认新 UI 已生效。
- 靶机：服务器本地 20 个 `loadtarget-linux` 分片，监听 `127.0.0.1:18080–18099`。

## 10000 VU（Docker 服务，20 个回环分片）

脚本 `scr_20261203_6d7b9526b9a8`（HTTP-only），`base_urls` 指向 20 个分片，ramping-vus 0→10000 用 300 s，保持 60 s。

| 指标 | 值 |
|---|---|
| 请求 / 成功 / 错误 | 33,153,765 / 33,153,765 / **0** |
| 状态码 | 200 × 33,153,765 |
| 平均 QPS | 92,026 |
| 请求 P50 / P95 / P99 | 1.04 / 254 / 438 ms |
| 保持窗口 QPS（≥9,900 VU） | 94,403 ± 3,601（CV 3.8%） |
| 保持窗口 P95 | 333 ms |
| corr(逐秒 QPS, P95) | −0.74 |
| 生成端 CPU | 7.7–8.0 核（16 核中的 48–50%） |
| GC CPU / sched p99 | 8–9% / 1.8–3.7 ms |
| 判定 | `generator_limited=false`、`validity.ok=true` |

QPS 在约 2,000 VU 后进入 95k 平台，继续加到 10,000 VU 仍在 94–98k；P95 从 4 ms 涨到约 330 ms。生成端稳定占用 8 核，剩余 8 核由 20 个靶机进程与内核共享，整机 92.4%，属于靶机/整机饱和而非生成端失控。

修复在线上可见：末桶 `t=360` 为 `partial=true`（QPS 55,275、users=0），`qps.current` 93,921 恰好等于最近 10 个完整桶的均值，说明 partial 桶已不再参与 current 与业务图表。

与 2026-12-03 21:42 的 10,000 VU 运行对比：那轮用 HTTP+WS 混合脚本打单个 WiFi 靶机，出现 333 万次 `ws_dial_timeout`、后期塌陷；本轮改用 20 个回环分片后 **0 错误**，且生成端只用了 8 核。两轮的差异在靶机拓扑与脚本，不在生成端计数。

## 复现（Docker）

~~~bash
# 服务器
cd /opt/crestload/app
wget -q -O dist/crestload-linux-amd64.gz http://192.0.2.107:18080/crestload-linux-amd64.gz
gunzip -f dist/crestload-linux-amd64.gz && chmod +x dist/crestload-linux-amd64
sha256sum dist/crestload-linux-amd64
docker build -f Dockerfile.prebuilt --build-arg RUNTIME_IMAGE=alpine:latest --build-arg VERSION=dev -t crestload:dev .
docker compose up -d --no-build --force-recreate

# 20 个回环分片
cd /opt/bench/local-target && : > pids
for i in $(seq 0 19); do nohup /opt/bench/tools/loadtarget-linux -addr 127.0.0.1:$((18080+i)) > target-$i.log 2>&1 & echo $! >> pids; done
~~~

~~~powershell
# 10000 VU（POST /api/v1/runs）
# script_id=scr_20261203_6d7b9526b9a8
# base_urls=[{url:"http://127.0.0.1:18080"}, … 20 个]
# profile={executor:"ramping-vus", stages:[{target:10000,duration_seconds:300},{target:10000,duration_seconds:60}]}
~~~

## 局限

- 服务器二进制无法从本机部署（Motty 无终端会话），5000 VU 的服务器侧数据来自重启后的现有构建，不含本次三处修复；修复的行为验证以本地构建与单测为准。
- 本地靶机与生成端同机，5000 VU 时整机饱和，绝对 QPS 不代表生成端容量。
- WiFi 链路的容量与波动未单独测量，只以 p95 相关性归因。

## 复现

~~~powershell
# 本地：20 个回环靶机分片 + 5000 VU 爬坡
1..20 | ForEach-Object { Start-Process .harness/bin/qpstarget.exe -ArgumentList "-addr","127.0.0.1:$(18079+$_)","-delay","1ms" -WindowStyle Hidden }
$urls = (1..20 | ForEach-Object { "http://127.0.0.1:" + (18079 + $_) }) -join ","
.\dist\crestload.exe run -f .harness/qps-jitter/scenario.yaml -executor ramping-vus `
  -stage 5000,120s -stage 5000,40s -base-urls $urls -max-conns 5000 -report local5k.json -quiet

# 服务器：5000 VU 经 WiFi 打本机靶机（POST /api/v1/runs，profile=ramping-vus）
#   stages: [{target:5000,duration_seconds:120},{target:5000,duration_seconds:60}]
#   script_id: scr_20261203_6d7b9526b9a8
~~~

原始 series 保存在 `.harness/qps-jitter/`（本地验证产物，未入库）。
