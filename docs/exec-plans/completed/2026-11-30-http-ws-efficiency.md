# 单机 HTTP 与 WebSocket 效率
目标为提高成功 QPS/核并降低故障建连开销。范围为错误分类和有 profile 依据的请求构建优化，保留错误明细、动态模板、断言和公开 API。先测旧版，再修复并执行回归。使用 Motty 在同一服务器上做单进程 500 VU 三对健康对照及故障恢复对照。健康目标为成功 QPS/核提高 5%，RSS 与 p95 增幅小于等于 5%，零错误。风险为频率漂移和靶机饱和。验证后更新容量基准与质量记录。

## 完成记录（2026-12-01）

- model 统一识别带协议前缀的本地 socket 错误，engine 与 metrics 使用同一判断。历史组合 17,761 + 975 在总数、明细和秒级计数上通过回归。
- 服务器 allocs 与微基准定位 HTTP headers、YAML 请求构建和定时器开销。按运行共享静态 HTTP 模板、按 VU 保留断言与 Cookie、按已渲染 URL 复用 WS 请求，并复用 VU 等待定时器。只消费 WS 正文的 YAML 步骤省去合成响应头，脚本调用与 header 断言仍获得帧类型。
- 单进程三对 A/B 与一次句柄耗尽恢复对照均已完成。成功 QPS/核提高 6.19%，RSS 增加 2.32%，请求 p95 下降 3.23%。故障期全局退避的恢复代价已记录为 TD-043。原始数据位置、采样窗口与复现条件见[性能基准](../../benchmarks.md)。
- `go test ./...`、`pwsh -NoProfile -File scripts/check.ps1`（gofmt、vet、go test、race、Windows/Linux 构建）、`pwsh -NoProfile -File scripts/e2e.ps1`、`node scripts/harness/check-all.mjs` 均返回 0。Go 语句与函数覆盖率门禁通过，无阈值或排除项改动。
