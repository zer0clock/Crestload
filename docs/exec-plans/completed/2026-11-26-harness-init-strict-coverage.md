# Harness 初始化 + 严格覆盖率达标

- 状态：completed（2026-11-26）
- Owner：maintainers
- 开始：2026-11-26
- 模式：project-harness init（B 方案：先达到严格覆盖率，再完成 harness）

## 目标

1. 将 Go 仓库（除明确登记的 main/组合根技术例外）补到 100% 单元测试覆盖率。
2. 为 web/static 建立可重复的 Node 测试与覆盖率；DOM/ECharts 层若无法 100%，逐文件登记例外。
3. 初始化 docs 知识库、AGENTS.md、ARCHITECTURE.md、.harness.json、scripts/harness、.agents/skills、CI gate。
4. 最终 harness:check 绿灯；旧行为不变。

## 非目标

- 不新增压测功能、不做分布式。
- 不改变 QPS/TPS 语义、报告 JSON 兼容性、单二进制/零构建约束。
- 不降低覆盖率阈值；不用无断言测试或覆盖忽略。

## 切片

1. 覆盖率摸底与例外清单（进行中）
2. Go 覆盖率：api/control/store/model
3. Go 覆盖率：engine/scenario/script/runtime
4. Go 覆盖率：health/hostmon/metrics/platform/version
5. Go 覆盖率：cmd/crestload、examples/mockapi、web embed（main 例外需登记）
6. 前端 Node 测试与覆盖率；纯逻辑 100%，DOM/ECharts 例外逐文件记录
7. Harness 脚手架：docs/AGENTS/ARCHITECTURE/.harness.json/scripts/skills/CI
8. 全量验证：go test、race、覆盖率、harness:check、e2e、交叉编译
9. 更新 QUALITY_SCORE/acceptance，退休本计划

## 最终结果

- Go 全仓 statements/functions 100%（含 cmd/examples；entry.go 由注入 osExit 的测试覆盖）。
- web/static/js 20 个文件 c8 lines/branches/functions/statements 全部 100%（299 tests）。
- harness:check 通过：dependencies / sizes / logging / naming / docs / coverage / ui。
- go test ./...、go test -race ./...、scripts/check.ps1、scripts/e2e.ps1 全部通过。
- fresh-agent 导航测试通过；建议的“变更落点速查”已补入 ARCHITECTURE.md。

## 验收

- Go 包含文件每文件 statements 100%、functions 100%；排除项只有 .harness.json 声明的例外。
- 前端测试可重复执行；覆盖率数字与例外清单写入 docs 与 .harness.json。
- node scripts/harness/check-all.mjs 通过。
- go test ./... 与 go test -race ./... 通过；E2E 通过。
- AGENTS.md ≤120 行；所有 docs 链接可解析。

## 风险

- main 包与 OS 特定文件无法单平台 100%：用抽取可测逻辑 + CI 双平台 + 显式例外控制。
- 前端 DOM/ECharts 行覆盖 100% 成本极高：纯逻辑优先，页面层由浏览器 E2E + 例外清单兜底。
- 大量测试可能改变测试时长：保持单元测试快速，E2E 分离。
