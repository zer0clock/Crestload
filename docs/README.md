# gostress 文档索引

这是项目知识库的唯一入口。AGENTS.md 链接本页；所有深度内容从这里按需展开。

## 入口

- [AGENTS.md](../AGENTS.md) — agent 入口、命令、约定、完成检查
- [ARCHITECTURE.md](../ARCHITECTURE.md) — 分层、域、依赖矩阵、不变量
- [README.md](../README.md) — 项目介绍、快速开始、功能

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
- [四工具对比 HTML 报告（2026-11-30）](reports/2026-11-30-load-generator-comparison.html) — 单文件、图片 base64 内嵌，含连接数对照实验
- [四工具压测机瓶颈拐点分析（2026-11-30）](reports/2026-11-30-bottleneck-knee-analysis.md) — 13 档细粒度扫描 gostress/k6/Locust/JMeter：各自在哪个并发撞上 CPU/内存瓶颈、5000 并发“CPU 爆满”的真实原因（含功率墙与 JMeter 10000 不可用的证据）
- [k6 / Locust / gostress / JMeter 同场景对比（2026-11-30）](reports/2026-11-30-k6-locust-gostress-benchmark.md) — 100–10000 并发压同一 YAML：压测机 CPU/内存/吞吐/延迟；gostress 资源效率最高，Locust 约 4 万 QPS 触顶，JMeter 内存最贵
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

1. 一个事实只写在一个地方；其他文档用链接引用。
2. 每个 docs 文件都必须能从本索引或 AGENTS.md 到达。
3. 改动行为/边界/命令时同步更新本索引与 ARCHITECTURE.md。