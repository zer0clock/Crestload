# 已完成执行计划

完成并验证过的计划归档于此。最近归档：

- [2026-12-04 品牌图标替换](2026-12-04-brand-icon.md) — 侧栏品牌标记与 favicon 共用本地峰形 PNG；深浅主题、内嵌资源 HTTP 验证、check.ps1、harness 7/7 与 PowerShell 7 E2E 通过。

- [2026-12-04 历史页全选、分页与批量操作](2026-12-04-history-pagination.md) — 服务端 status/q 筛选、15/30/50/100/自定义分页、全选当前页与跨页选择、批量删除/导出；Go 改动包 100%、UI 26 文件四维 100%、check.ps1 + harness 7/7；服务器容器 healthy，API 与真实浏览器 CDP 验证通过。见[截图](../../screenshots/history-pagination-dark.png)。

- [2026-12-03 QPS 抖动三处修复](2026-12-03-qps-jitter-fixes.md) — `Deps.Raw` 接线（TD-051）、Tick 时间戳在健康采样后取（TD-050）、业务图过滤 partial 桶（TD-052）；三处用例修复前失败/修复后通过，check.ps1 与 harness 7/7 通过；5000 VU 本地与服务器实测，QPS 平台由链路/靶机决定。见[报告](../../reports/2026-12-03-qps-jitter-verification.md)。

- [2026-12-01 修复取消事务计成功与 current 部分秒](2026-12-01-fix-cancelled-tx-and-current-rate.md) — 父上下文取消时 `EndTransaction` 不落账（TD-046）；新增 `TickFinal`/`SeriesPoint.Partial`，current 只平均完整秒（TD-045）；`go test`/`-race`/`vet`/gofmt、check.ps1、harness 7/7 通过，改动包 100% 覆盖；本地负对照复跑：`requests=0`、`tps.total=0`、series 尾点 `partial=true`。

- [2026-12-01 单机 HTTP 与 WebSocket 效率](2026-11-30-http-ws-efficiency.md) — 500 VU 三对对照每核成功吞吐提高 6.19%，补齐 WS 本地错误退避与计数。

- [2026-11-30 压测机容量：5000 并发下的生成端自保与主机调优](2026-11-30-load-generator-capacity.md) — 可控复现确认端口耗尽后 98.44% CPU 在内核 `syscall.connect`（约 20ms/次失败）；预检按常驻 socket+churn 计费、shed 风暴窗/10s 上限/释放空闲连接、`--pprof-contention`；应用 sysctl（64,512 端口/tw_reuse=1）后 5000 VU × 602s：生成端错误 0、local_socket 0、shed 0、均值 1.00 核、validity=true；门禁与覆盖率全绿。

- [2026-11-30 生成端瓶颈：可诊断性与自伤修复](2026-11-30-generator-bottleneck.md) — CPU 口径改用 OS 进程计数器（修复 0/1 交替使 CPU 永不触发 generator_limited）、端口预算按 churn×TIME_WAIT 建模、`local_socket` 计数与 `generator_reasons`、失败退避闸门、错误聚合去锁、`--pprof`；check.ps1（含 -race）+ harness 7/7 通过，全部改动包 100% 覆盖；实测 2000 VU 复现场景 CPU 0.06–0.23 连续；服务器 59k QPS 稳态 `cpu_cores`=2.84、`mutex_wait_ms`=29.9，说明锁成本不在请求热路径（TD-036）。

- [2026-11-29 HTTP + WebSocket 双 base URL](2026-11-29-ws-base-url.md) — RunConfig/API/UI/CLI 增加 `ws_base_url`（origin 覆盖，path/query 保留）；Go/UI 100%、harness/check.ps1 通过；本地与 192.0.2.123 容器 E2E：用户混合脚本五接口全 success、0 error（run_20261129_234434_48fb7a731d）。

- [2026-11-29 Docker 容器化部署](2026-11-29-docker-deployment.md) — 多阶段 Dockerfile、compose、预构建/离线路径；服务器实测：镜像 60.2MB、容器 healthy、uid 10001、LAN 8089 可访问、10VU 冒烟 QPS 107k 且报告落盘；源码构建受镜像拉取限制未验证（TD-028）。

- [2026-11-27 压测机每核 CPU 面板](2026-11-27-host-per-core-panel.md) — #/host 新增逐逻辑核使用率、峰值与饱和汇总；UI 403 测试 / c8 四维 100% / harness 7/7 / check.ps1 通过，8089 重建验证；TD-027（无每核历史）已登记。

- [2026-11-27 修复前端无法新增场景/脚本](2026-11-27-fix-new-scenario-script.md) — 静态路由遮蔽 `:id`、replace 自跳转死循环、编辑器/模板双重转义（TD-021 resolved）；UI 399 测试 / c8 四维 100% / Go+race / harness / e2e 通过，8089 实例重建验证。

- [2026-11-26 专业化能力演进（M0–M9 + UI）](2026-11-26-professional-capabilities.md) — 阈值门禁、负载模型、口径、报告、数据、网络、导入、gRPC/PostgreSQL/Redis/MQTT/RocketMQ、目标端 Prometheus、UI 编辑器/报告卡片/历史对比；Go/前端 100%，harness/E2E 通过。

- [2026-11-26 harness 初始化 + 严格覆盖率](2026-11-26-harness-init-strict-coverage.md) — Go/前端 100% + harness:check 通过。

- [2026-11-26 多协议场景构建器](2026-11-26-multi-protocol-scenario-builder.md) — HTTP/WebSocket/MySQL/ClickHouse/Kafka + 图形化构建器；Go/前端 100%，e2e/harness 通过。

归档时必须记录：验证命令、结果、相关 docs 更新、遗留债务。
