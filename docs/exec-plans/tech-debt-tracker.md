# 技术债务

| ID | 债务 | 严重度 | 影响 | 计划 |
|---|---|---|---|---|
| TD-001 | ~~Go 覆盖率 73.6%~~ | resolved | 已补齐到 100% statements/functions，无例外 | 2026-11-26 |
| TD-002 | runtime -> store 依赖（HashContent） | medium | 分层边界例外 | 迁移到 foundation 工具包；.harness.json 已登记 |
| TD-003 | ~~main/组合根覆盖率~~ | resolved | main 已抽到 entry.go 并可由测试注入 osExit；包 100% | 2026-11-26 |
| TD-004 | ~~前端测试/覆盖率缺失~~ | resolved | c8 20/20 文件四维 100%；harness UI gate 通过 | 2026-11-26 |
| TD-005 | platform Unix 文件仅由 CI 验证 | medium | 本地只能验证 Windows | CI Windows+Linux harness |
| TD-006 | hostmon DataDisk 挂载点可能是长路径（Windows） | low | UI 展示不够紧凑 | hostmon 归一化或 UI 截断 |
| TD-007 | ~~docs 无索引/无根 ARCHITECTURE/AGENTS~~ | resolved | 已建立知识库与入口 | 2026-11-26 |
| TD-008 | ~~无机械分层/大小/日志/文档检查~~ | resolved | node scripts/harness/check-all.mjs | 2026-11-26 |
| TD-009 | project-harness 参考 checkout 在 repo 根且被 ignore | low | 容易误认为已安装 harness | 文档说明；不提交 |
| TD-010 | 构建器只导入自身导出的 v2 JSON，不能反向解析手写 YAML | low | 手写 YAML 需用源码编辑器 | 可加服务端 YAML⇄模型转换端点 |
| TD-011 | 多协议无真实外部服务 CI 集成 | medium | 仅 sqlmock/httptest/kfake 覆盖 | 增加 env 门控集成任务与专用 CI runner |
| TD-012 | Kafka consume 每 VU 一个 consumer | medium | 高 VU 数时 broker 压力大 | 可增加共享 consumer/分区直连模式 |
| TD-013 | ClickHouse 仅 HTTP 接口、无 mTLS/自定义 CA | low | 受限于标准库 transport | 后续增加证书与认证方式 |
