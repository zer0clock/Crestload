# 多协议场景构建器执行计划（HTTP / WebSocket / MySQL / ClickHouse / Kafka）

- 日期：2026-11-26
- 状态：completed（2026-11-26 验证通过）
- 关联规格：[多协议场景构建器](../../product-specs/multi-protocol-scenario-builder.md)
- 关联架构：[ARCHITECTURE.md](../../ARCHITECTURE.md)

## 目标

1. 场景升级到 version 2：connections + endpoints + transactions；v1 YAML/Starlark 不变。
2. 真正执行 HTTP、WebSocket、MySQL、ClickHouse、Kafka；协议操作计 QPS，事务计 TPS。
3. Web UI 新增图形化构建器：接口、连接、事务、场景设置、校验、保存、导出/导入、一键压测。
4. 多事务按权重混合压测；v2 事务使用用户事务名统计 TPS。
5. 保持单二进制、零前端构建、100% 覆盖率门禁、旧数据兼容。

## 范围

- internal/exec：协议请求/响应/连接契约，网络错误分类公共化。
- internal/scenario：v2 schema、连接解析、协议步骤编译、断言/提取复用。
- internal/proto：MySQL / ClickHouse / WebSocket / Kafka 驱动与运行时。
- internal/engine：YAML 执行器协议步骤、协议 Host 指标记录、VU/工厂资源生命周期。
- internal/runtime / internal/control：连接解析、RequiresBaseURL、空 base_url 放宽。
- internal/model：ValidationSummary 增量字段。
- web/static/js：scenario-schema/model/validate/view、构建器页面、路由、导航、导入导出、首页预选、脚本页导出。
- docs / .harness.json / examples / scripts/e2e.ps1。

## 非目标

- 分布式压测、开放环恒定 QPS、CSV 参数化、鉴权、远程多用户。
- Starlark 协议内置；Kafka admin/metadata；MySQL 数据库事务；gRPC/OpenAPI/mTLS/Kerberos。
- 构建器反向解析任意手写 YAML（只导入构建器 v2 JSON；登记债务）。

## 切片

| # | 切片 | 可独立验证 |
|---|---|---|
| 0 | exec 契约、错误分类迁移、summary 字段、RequiresBaseURL | go test 相关包 |
| 1 | scenario v2 解析/校验/编译、连接解析、示例 | go test ./internal/scenario |
| 2 | internal/proto 四协议驱动 + runtime/VU | go test ./internal/proto / -race |
| 3 | engine/runtime/control 集成、e2e v2 HTTP | go test 相关包 + scripts/e2e.ps1 |
| 4 | 前端模型/schema/校验纯模块 | node --test + c8 |
| 5 | 构建器页面、路由、导入导出、首页/脚本页 | node --test + c8 |
| 6 | 文档、harness、质量评分、全量门禁、计划归档 | 全部命令 |

## 验收

- v2 场景声明 5 种接口、3 种连接、多个加权事务；校验错误带路径/行号。
- 构建器可新建/编辑/保存/校验/导出/导入/删除，保存后可一键去压测。
- 纯协议场景无需 base_url；HTTP 相对路径场景仍要求 base_url。
- 协议操作计 QPS；事务计 TPS；target/generator 错误分类正确；资源关闭无泄漏。
- v1 YAML、Starlark、旧报告、旧 API 客户端兼容。
- Go 新增/修改文件 statements/functions 100%；前端 JS 四维 100%；无 coverage 例外。
- go test ./...、go test -race ./...、go vet、gofmt、scripts/check.ps1、node scripts/harness/check-all.mjs、node web/test/check-coverage.mjs、scripts/e2e.ps1 全部通过。

## 风险

| 风险 | 缓解 |
|---|---|
| 协议错误分支多、100% 覆盖难 | sqlmock / httptest / kfake 真实行为测试 + deps seam |
| 构建器 DOM 分支多 | model/schema/validate/view 纯模块 + 页面状态机；按区测试 |
| kfake group 消费能力 | 实现时验证；必要时直接分区消费 |
| 新依赖交叉编译 | 全部纯 Go；CGO_ENABLED=0 构建门禁 |
| manager.go grandfather 行数 | 新逻辑放 start_guard.go |
| 真实服务未进 CI | env 门控集成测试 + 文档；质量评分如实标注 |

## 文档影响

- 新增产品规格与本计划；完成时移到 completed/。
- ARCHITECTURE、.harness.json、README、AGENTS、docs/README、scenarios、FRONTEND、ui-design、metrics、api、internal-contracts、SECURITY、RELIABILITY、QUALITY_SCORE、acceptance、tech-debt 全部同步。
