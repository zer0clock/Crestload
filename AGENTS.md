# AGENTS.md

Crestload：Go 单机多协议压测工具（HTTP/WebSocket/MySQL/ClickHouse/Kafka）+ 内嵌 Web UI。
人类负责方向，agent 负责实现与验证；
仓库是唯一事实来源。

## 快速开始

- Go 1.27.4；仓库本地工具链见 scripts/env.ps1（Windows）。
- 常用命令：make build / make test / make race / make check；Windows 也可用 scripts/check.ps1、scripts/e2e.ps1。
- 前端零构建，无需 npm 构建；UI 单元测试需先 `pnpm install --frozen-lockfile`，详见 docs/FRONTEND.md。

## 五个必跑命令

~~~powershell
go test ./...
go test -race ./...
go vet ./... ; gofmt -l cmd internal examples
powershell -File scripts/check.ps1
node scripts/harness/check-all.mjs
~~~

## 架构速览

单二进制：CLI/API -> control（单活动运行）-> engine（VU/事务）-> exec/proto（HTTP/协议驱动）-> target。
metrics/health/hostmon 采集，store 持久化；API 以 REST/SSE 输出，web 为内嵌静态资源。
完整分层、依赖矩阵、不变量见 ARCHITECTURE.md。

## 知识库

- [架构](ARCHITECTURE.md)
- [文档索引](docs/README.md)
- [设计原则](docs/design-docs/core-beliefs.md)
- [执行计划](docs/exec-plans/active/)
- [质量评分](docs/QUALITY_SCORE.md)
- [可靠性](docs/RELIABILITY.md)
- [安全](docs/SECURITY.md)
- [强制检查](docs/enforcement/index.md)
- [Playbook skills](.agents/skills/)

## 关键约定

1. 同时只能有一个活动运行；跨 run 状态必须由 store 持有。
2. QPS = success + target_error；TPS = 完成事务；generator_error 不计目标吞吐。
3. 每请求热路径不加锁、不记录日志、不做 JSON、不分配不必要对象。
4. JSON 字段只做增量；旧报告/旧 API 客户端必须可继续解析。
5. 生产内部代码用注入的 slog.Logger；禁止裸 fmt.Print/log.Print。
6. 前端保持零构建、本地资源；不引入 CDN、外部字体或运行时构建步骤。
7. 主机指标与进程指标分开；不可用指标 available=false，UI 显示 N/A。
8. 非平凡改动先写 docs/exec-plans/active/ 计划；完成后更新文档并把计划移入 completed/。
9. 测试必须断言真实行为；禁止无断言测试、跳过来凑覆盖率。
10. 覆盖率是交付门禁：新增/修改代码必须 100% 单测覆盖；历史文件按基线只升不降。

## 完成前检查

- [ ] 相关测试执行过并贴出真实命令/退出码
- [ ] go test ./...、go test -race ./... 通过
- [ ] make check 或 scripts/check.ps1 通过
- [ ] node scripts/harness/check-all.mjs 通过（或明确记录例外）
- [ ] 新增/改动文件达到 100% 覆盖率；未降低阈值/新增排除
- [ ] 更新了受影响的 docs 与 ARCHITECTURE（如边界变化）
- [ ] 在 tech-debt-tracker.md 记录沿途发现的债务
