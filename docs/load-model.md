# 负载模型（load model）

负载模型决定“压测机如何产生请求”。crestload 支持闭模型（固定 VU）与开模型（固定到达率）
两类执行器，用 `profile` 描述阶段曲线。实现：`internal/model/profile.go`（校验/插值）、
`internal/engine/profile.go`（闭模型调度）、`internal/engine/arrival.go`（开模型调度）。

## 两种模型

| 模型 | 语义 | 目标劣化时 | 适用 |
|---|---|---|---|
| 闭模型（constant-vus / ramping-vus） | 固定并发 VU，每个 VU 循环执行 | 压测机自动降速，QPS 下降 | 会话型业务、VU 数就是资源上限的场景 |
| 开模型（constant-arrival-rate / ramping-arrival-rate） | 按固定速率“计划”迭代，与响应时间解耦 | QPS 保持不变，进度落后表现为 `iteration_lag` / `dropped_iterations` | 验证吞吐上限、复现线上请求速率 |

闭模型的 P99 在目标劣化时是**乐观偏差**的（coordinated omission）。需要吞吐结论时用开模型，
并检查 `dropped_iterations` 与 `iteration_lag`。

## 执行器

| executor | 语义 | 必填 |
|---|---|---|
| `constant-vus` | 固定 VU 数，单阶段 | `stages` 恰好 1 个，`target`=VU 数 |
| `ramping-vus` | 按 `stages` 线性增减 VU | `target`=VU 数（整数） |
| `constant-arrival-rate` | 固定迭代速率（次/秒），单阶段 | `target`=rate，`pre_allocated_vus`≥1 |
| `ramping-arrival-rate` | 按 `stages` 线性增减速率 | `target`=rate，`pre_allocated_vus`≥1 |

阶段线性插值：从 0 到第一阶段 target；阶段之间按 `(target-prev)/duration` 线性过渡；
最后一个阶段结束后保持最后 target 直到总时长耗尽。

```json
{
  "executor": "ramping-vus",
  "stages": [
    {"target": 200, "duration_seconds": 30},
    {"target": 1000, "duration_seconds": 600},
    {"target": 0, "duration_seconds": 30}
  ],
  "graceful_stop_seconds": 30
}
```

开模型：

```json
{
  "executor": "constant-arrival-rate",
  "stages": [{"target": 2000, "duration_seconds": 300}],
  "pre_allocated_vus": 200,
  "graceful_stop_seconds": 30
}
```

## CLI

```powershell
# 闭模型：30s 爬到 200 VU，稳态 10 分钟，30s 退坡
crestload run -f examples/shop.yaml --executor ramping-vus `
  --stage 200,30s --stage 1000,10m --stage 0,30s

# 开模型：恒定 2000 QPS，200 个预分配 VU
crestload run -f examples/shop.yaml --executor constant-arrival-rate `
  --stage 2000,5m --pre-allocated-vus 200
```

- `--stage TARGET,DURATION` 可重复；`--executor` 缺省 `ramping-vus`。
- 使用 `--stage` 时不能再传 `--duration`（总时长来自阶段之和）。
- `--graceful-stop` 默认 30s（profile），legacy 配置保持 2s。

## 开模型语义

- 调度器每 10ms 批量发放令牌；每次迭代从“计划时刻”起算 `iteration_lag`。
- 预分配 VU 池（`pre_allocated_vus`）满且队列满时，本次迭代记为 `dropped_iterations`
  并继续按计划发放：**QPS 不会被目标性能反向拖慢**，这是开模型与闭模型的关键区别。
- 报告/快照字段：`scheduled_iterations`、`dropped_iterations`、`iteration_lag{p99_ms,max_ms,count}`。
  `dropped` 比例 >1% 时 `quality.notes` 给出生成端跟不上计划的提示。
- `dropped_iterations` 不进入 QPS/TPS 口径，只描述生成端调度能力。

## 与 legacy 配置的等价关系

未设置 `profile` 时，`users/spawn_rate/duration_seconds` 映射为 `ramping-vus`：

- `ramp = ceil(users/spawn_rate)` 秒，从 0 爬到 `users`；
- 之后保持到 `duration_seconds` 结束；`duration=0` 时一直保持到手动停止；
- graceful stop 保持 2s，行为与旧版本一致。

因此旧 API 客户端、旧报告、旧脚本不受影响；报告 `config.profile` 会回显实际使用的 profile。

## 限制

- 阶段数 ≤100，单阶段时长 1–14400s，总时长 ≤14400s；VU target ≤1,000,000。
- 开模型的速率精度受操作系统定时器影响（Windows 约 1–15ms 粒度），不承诺微秒级。
- 同一运行只使用一个 profile；多场景并发留给后续版本。
