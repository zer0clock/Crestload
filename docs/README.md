# Crestload 文档索引

这是项目知识库的唯一入口。AGENTS.md 链接本页；所有深度内容从这里按需展开。

## 入口

- [AGENTS.md](../AGENTS.md) — agent 入口、命令、约定、完成检查
- [ARCHITECTURE.md](../ARCHITECTURE.md) — 分层、域、依赖矩阵、不变量
- [README.md](../README.md) — 项目介绍、快速开始、功能
- [Crestload 名称迁移](operations.md#crestload-名称迁移) — CLI、监控指标、报告字段与部署配置升级

## 设计

- [设计原则](design-docs/core-beliefs.md) — 项目级黄金原则
- [设计文档索引](design-docs/index.md)
- [UI 设计说明](ui-design.md)
- [前端架构](FRONTEND.md)
- [设计系统](DESIGN.md)

## 计划与债务

- [执行计划](exec-plans/active/README.md)
- [已完成计划](exec-plans/completed/README.md)
- [计划写法](PLANS.md)
- [技术债务](exec-plans/tech-debt-tracker.md)

## 规格与产品

- [产品规格索引](product-specs/index.md)
- [多协议场景构建器规格](product-specs/multi-protocol-scenario-builder.md)
- [产品常识](PRODUCT_SENSE.md)

## 质量与运维

- [质量评分](QUALITY_SCORE.md)
- [QPS 抖动修复与 5000 VU 验证（2026-12-03）](reports/2026-12-03-qps-jitter-verification.md) — 三处代码缺陷修复与回归；10–10000 VU 实测：逐秒 QPS 波动 1–4%，10000 VU（Docker + 20 回环分片）3315 万请求 0 错误，生成端 8/16 核
- [四工具对比 HTML 报告（2026-11-30）](reports/2026-11-30-load-generator-comparison.html) — 单文件、图片 base64 内嵌，含连接数对照实验
- [四工具 10,000 VU 正式对比（2026-12-01 晚场）](reports/2026-12-01-four-tool-10k-campaign.md) — 四工具各跑到 3,495–5,992 VU 后因靶机/Wi-Fi 整体失联中止；受控 A/B 推翻正式轮"crestload 比 k6 慢"的假象（同 1,200 VU crestload 快 9.3%、CPU 少 3 倍），并复现取消事务计成功、current 部分秒两处逻辑问题
- [同靶机正式爬坡测试（2026-12-01）](reports/2026-12-01-lan-ramp.md) — Docker crestload 与 k6 的实际停止点、同并发成功吞吐、生成端 CPU 及事务对账
- [四工具局域网预检（2026-12-01）](reports/2026-12-01-lan-preflight.md) — 同一靶机的 32/128 VU 混合场景、事务对账与报告结束时的 current 速率偏差
- [四工具压测机瓶颈拐点分析（2026-11-30）](reports/2026-11-30-bottleneck-knee-analysis.md) — 13 档细粒度扫描 crestload/k6/Locust/JMeter：各自在哪个并发撞上 CPU/内存瓶颈、5000 并发“CPU 爆满”的真实原因（含功率墙与 JMeter 10000 不可用的证据）
- [k6 / Locust / crestload / JMeter 同场景对比（2026-11-30）](reports/2026-11-30-k6-locust-crestload-benchmark.md) — 100–10000 并发压同一 YAML：压测机 CPU/内存/吞吐/延迟；crestload 资源效率最高，Locust 约 4 万 QPS 触顶，JMeter 内存最贵
- [生成端瓶颈根因分析（2026-11-30）](reports/2026-11-30-generator-limited-analysis.md) — 10000 VU 时压测机为何先受限：端口耗尽 churn 模型、CPU 口径缺陷、可复现方法
- [5000 并发压测机受限分析（2026-11-30）](reports/2026-11-30-5000vu-collapse-analysis.md) — 归档日志时间线、端口耗尽自伤的 pprof 证据（98% CPU 在内核 connect）、修复与 E1–E5 实测
- [全量测试报告（2026-11-27）](reports/2026-11-27-full-test-report.md) — 独立验证：门禁/覆盖率/E2E/浏览器 UI 结果、缺陷清单与优化建议
- [可靠性](RELIABILITY.md)
- [安全](SECURITY.md)
- [强制检查规则](enforcement/index.md)
- [验收记录](acceptance.md)
- [性能基线](benchmarks.md)
- [运维手册](operations.md)
- [Docker 部署](docker.md) — 容器镜像、compose、数据卷、网络与指标口径
- [发布说明 1.2.0](releases/2026-12-04-v1.2.0.md) — Windows 安装包、Linux systemd 部署与升级说明
- [发布说明 1.2.1](releases/2026-12-04-v1.2.1.md) — MIT 许可证与重新打包

## 技术参考

- [API](api.md)
- [阈值与 CI 门禁](thresholds.md)
- [负载模型](load-model.md)
- [报告、对比与容量](reporting.md)
- [可观测性输出](observability.md)
- [数据参数化](datasets.md)
- [导入与调试](importing.md)
- [指标口径](metrics.md)
- [YAML 场景（含 v2 多协议）](scenarios.md)
- [多协议连接与接口语义](protocols.md)
- [Starlark 脚本](scripts.md)
- [内部包契约](internal-contracts.md)
- [v1.1 前端/后端契约](v1.1-contract.md)
- [v1 架构（历史指向）](architecture.md)
- [外部参考](references/README.md)

## 规则

- [2026-12-03 有线运行代码排查](reports/2026-12-03-wired-code-diagnosis.md)

1. 一个事实只写在一个地方；其他文档用链接引用。
2. 每个 docs 文件都必须能从本索引或 AGENTS.md 到达。
3. 改动行为/边界/命令时同步更新本索引与 ARCHITECTURE.md。
