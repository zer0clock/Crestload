# 可靠性

## 运行模型

- 单进程、单活动 run；control.Manager 负责状态机：
  running -> stopping -> completed/aborted/failed。
- 运行开始前做预检（platform/health/hostmon）；warning 不阻断，critical 影响报告质量标记。
- 每个 run 每秒 tick：metrics 序列、health/host 快照、SSE snapshot + point。
- 运行结束：FinalSnapshot + Report 落盘；中断的运行在 serve 启动时标记 interrupted。

## 失败模式

| 失败 | 行为 |
|---|---|
| 目标返回 5xx/断言失败 | target_error；计入 QPS，不计成功；错误样例限流 |
| DNS/连接/脚本执行失败 | generator_error；不计目标 QPS/延迟；报告标注 |
| 进程 CPU/GC/调度 critical | generator_limited；报告 note |
| 主机内存/数据盘 critical | generator_limited；报告 note；host warning |
| SSE 客户端断开 | 服务端继续采样；客户端重连后 series 回填 |
| 服务崩溃/重启 | 运行中的 run 标记 interrupted；报告可能不完整 |
| 数据盘写失败 | report 持久化失败日志；运行本身继续/完成 |

## 运维

- 默认 127.0.0.1:8089；远程需 --allow-remote。
- 数据目录 data/：scripts/、runs/、reports/；定期备份。
- 日志到 stderr；serve 可重定向文件。
- 性能基线见 docs/benchmarks.md；断言不基于单次运行，取多次中位数。

## 非目标

- 当前无高可用/多副本/分布式压测；不承诺跨重启保留主机监控历史（仅 15 分钟内存环）。

## 多协议运行（v1.2）

| 场景 | 行为 |
|---|---|
| MySQL/CK/Kafka 连接失败 | 首次使用即报 target/generator 错误；运行继续，错误表可见 |
| 连接池/consumer 资源耗尽 | 按 generator_error 记录；不影响其他事务 |
| WebSocket 断线 | 非 reuse 自动关闭；reuse 连接在错误时关闭，下次重连 |
| Kafka 无消息 | min_records>0 记 target_error（kafka_empty），=0 成功 |
| 运行停止/崩溃 | VU 关闭 WS/consumer，factory 关闭 pool/producer/CK client；下次 serve 标记 interrupted |
| 纯协议场景无 base_url | 允许启动；HTTP 相对路径场景仍拒绝 |
