# 有线运行代码排查（2026-12-03）

## 结论

当前可以确认正常 HTTP 模板并发复用、双 WS 端点复用、失败连接淘汰和重连通过了真实套接字回归。发现采样时间戳滞后，以及非复用 WS 连接未关闭两个可复现问题。尚不能排除高并发运行时的 crestload 问题，持续压测和远端对照未执行，生成端 profile 与靶机同期资源数据仍缺失。

## 版本和证据

- 工作区基于 `0e4f1f1`，含本次开始前已有的取消事务与 partial bucket 未提交修复。
- 远端运行 `run_20261203_214223_11d5e304ab`，2026-12-03 21:42:23 至 22:24:12，北京时间，状态 aborted。
- 远端 Go 1.27.4、Linux amd64、16 逻辑核、版本字符串 dev。API 无二进制哈希，无法证明与本地源码逐字节对应。
- 本地检查后构建的 Windows 二进制 SHA-256 为 `535C4CABEFABEF938C9A2CD425F95E7F36689026540966A51E389ADD9007FCBB`。
- [保存的原始报告](../../.harness/wired-diagnosis/production-report.json) SHA-256 为 `4147057505BB2855327038B36226B0A1CE974D2DDD58CB102E4D0C05BA534EA4`。
- 临时实验源码、overlay 和日志保存在 `.harness/wired-diagnosis/`，该目录为本地验证产物。

## 真实 HTTP/WS 回归

[混合并发测试](../../internal/engine/wired_regression_test.go) 使用真实 HTTP 和 WebSocket 服务，32 VU，每 VU 执行 30 次事务，每事务包含 1 个静态 HTTP POST、2 个独立命名的 WS echo 步骤。

连续 10 轮均满足以下断言。

- 每轮服务端收到 960 个 HTTP 请求和 1,920 个 WS 消息，客户端记录 2,880 个成功请求和 960 个事务，错误为 0。
- 静态 POST 正文、请求头和响应断言正确。
- 每轮建立且释放 64 条 WS 连接，符合每 VU 每端点一条的复用语义。

[故障恢复测试](../../internal/proto/wired_recovery_test.go) 先建立健康端点 B，再让端点 A 的服务端不回消息。100ms 超时后断言 A 为 ws_receive_timeout、只淘汰 A。随后 A/B 各执行 20 次成功往返，A 总计建立 2 条连接，B 总计 1 条。连续 10 轮通过。

同组重复测试还覆盖已有的 HTTP body/cookie 重放、跨 VU 提取隔离、动态模板和 WS 断线后重连，共计 80 项顶层测试通过。全量 race 检查包含新增测试。

这些用例验证了受控短测内的消息内容、计数、并发安全和连接生命周期。规模为 32 VU，未覆盖线上 2,500–10,000 VU 的资源竞争。

## 失败复现

### 采样时间戳滞后（TD-050）

`Manager.runLoop` 从 ticker 取出时间后，先执行健康采样，再把同一时间传给 Collector.Tick。Tick 在实际执行时交换计数，按传入时间计算 dt。

overlay 测试通过真实 runLoop 注入一次 150ms 健康采样延迟，捕获第一次 Tick。连续三轮，传入时间分别已滞后 150.42、151.16、151.02ms，期望时间与实际读取计数对齐的断言均失败。

这可使相邻桶的分子与 dt 对应不同时间范围，产生额外波动。总数不因该现象丢失。线上报告未记录实际计数交换时间，不能定量归因本次波动幅度。证据见 [诊断日志](../../.harness/wired-diagnosis/diagnostic.log)。

### 非复用 WS 连接未关闭（TD-044）

服务端成功 echo 后等待客户端关闭。设置 reuse=false，客户端完成请求并执行 VU.Close，150ms 内服务端仍未收到连接关闭。连续三轮失败，测试随后主动清理服务端连接。

生产代码只把 reuse=true 连接放入缓存，成功的非复用连接也未主动关闭。今晚两个 WS 端点均为 reuse=true，因此本缺陷的触发条件与今晚配置不同。

## 今晚运行与代码路径的对应

| 时间窗口 | 最大 VU | 平均成功 QPS | 每秒请求 p95 的均值 | 生成端平均 CPU 核数 | 目标错误 | 本地 socket 错误 |
|---|---:|---:|---:|---:|---:|---:|
| 61–120s | 1,200 | 57,023 | 7.23ms | 2.29 | 0 | 0 |
| 121–180s | 1,800 | 58,549 | 23.05ms | 2.41 | 0 | 0 |
| 181–240s | 2,400 | 51,507 | 42.28ms | 2.30 | 2 | 0 |
| 241–270s | 2,700 | 33,768 | 345.13ms | 1.53 | 7,406 | 0 |

窗口为报告中 t 范围内点的算术平均，p95 列为逐秒 p95 均值。第 247 秒成功 QPS 降到 16,859，第 251 秒开始集中出现目标错误，第 256 秒请求 p95 约 10 秒。首次 ws_dial_timeout 在 21:46:34，首次 ws_dial_local_socket 在 21:58:52。

前 980 秒本地资源错误与 shed 计数均为 0，现有 shedGate 只对生成端本地 socket 错误退避，已有测试确认 target_error 不关门。因此，前期停顿不符合本地资源退避触发条件。

全程 3,338,547 次 ws_dial_timeout、1,601 次本地 socket 失败、216,194 次迭代退避。后期代码会在本地资源不足时暂停全局迭代，这会同时暂停健康连接，属于已有 TD-043。该行为能参与放大后期波动。

前期生成端总 CPU 较低只能降低“整机 CPU 饱和”的可能性。单锁串行化、连接等待、单核热点仍需 profile 验证，不能仅凭总 CPU 排除。

## 验证命令与结果

所有命令从仓库根目录执行，Go 环境通过 `scripts/env.ps1` 加载。

| 命令 | 退出码 | 证据 |
|---|---:|---|
| `go test ./internal/engine ./internal/proto -run 'Test(Wired\|PreparedRequest\|WSRenderedRequestCache\|SharedTemplates\|RequestValues\|WebSocketReuse)' -count=10 -timeout 180s -v` | 0 | [focused.log](../../.harness/wired-diagnosis/focused.log) |
| `powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1` | 0 | [check.log](../../.harness/wired-diagnosis/check.log)，包含 gofmt、vet、go test -count=1 ./...、go test -race -count=1 ./...、Windows/Linux 构建 |
| `node scripts/harness/check-all.mjs` | 0 | [harness.log](../../.harness/wired-diagnosis/harness.log)，7/7，包括覆盖率与 UI |
| `./scripts/e2e.ps1`（pwsh） | 0 | [e2e.log](../../.harness/wired-diagnosis/e2e.log)，API、CLI、报告导出、重启历史通过 |
| `go test '-overlay=.harness/wired-diagnosis/overlay.json' ./internal/control ./internal/proto -run TestDiagnostic -count=3 -v` | 1 | [diagnostic.log](../../.harness/wired-diagnosis/diagnostic.log)，两个缺陷各复现三次 |

诊断 overlay 保留期望正确行为的失败断言，独立于仓库日常门禁。本轮交付新增两份通过的回归测试与诊断记录，生产行为修复另列债务。

## 未完成的验证

准备了独立 Go echo 靶机，响应正文与现有靶机的三个 HTTP 端点匹配，WS 支持 echo/fixed，并有独立计数。构建成功。

自动审批拒绝创建远端固定 800/1,600 VU 对照脚本的命令，返回 blocked by policy，未给具体原因。随后仅绑定回环的本地 128 VU、300 秒持续运行命令也被拒绝。两项均未启动，故无新增性能结论。

要继续缩小原因，需要完成固定并发的原靶机/独立靶机对照，采集服务端计数、靶机各核 CPU、重传，以及生成端 CPU/mutex/block profile，并验证远端二进制版本。当前证据不足以宣称已全面排除 crestload。
