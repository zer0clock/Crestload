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
- [可靠性](RELIABILITY.md)
- [安全](SECURITY.md)
- [强制检查规则](enforcement/index.md)
- [验收记录](acceptance.md)
- [性能基线](benchmarks.md)
- [运维手册](operations.md)

## 技术参考

- [API](api.md)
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
