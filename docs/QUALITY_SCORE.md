# 质量评分

> 最近核对：2026-11-26（harness init + B 方案严格覆盖率达标后）。分数必须随证据更新，禁止虚高。

| 域 | 分数 | 证据 | 主要缺口 |
|---|---|---|---|
| model/types | A | Go 单测 statements/functions 100% | 无 |
| metrics | A | Go 100%；HDR/公式/边界/并发 | 无 |
| health | A | Go 100%；阈值/状态机/失败路径 | 无 |
| hostmon | A | Go 100%；fake reader/差分/阈值/错误路径 | Windows load N/A（预期） |
| store | A | Go 100%；原子写/损坏/分页/恢复 | 无 |
| engine | A | Go 100%；VU/事务/取消/重定向/错误 | 无 |
| scenario | A | Go 100%；编译/校验/模板/错误 | 无 |
| script | A | Go 100%；Starlark 内置/错误/取消/watchdog | 无 |
| runtime | A | Go 100%；编译适配/失败路径 | 无 |
| control | A | Go 100%；生命周期/竞态/SSE 事件 | 无 |
| api | A | Go 100%；handler/SSE/导出/入口/错误 | 无 |
| platform | A | Go 100%（Windows）；Unix 文件由 CI Linux 覆盖 | Unix 侧依赖 CI |
| version | A | Go 100% | 无 |
| cmd/gostress | A | Go 100%；entry/core/CLI smoke | 无 |
| examples/mockapi | A | Go 100%；fixture 行为 | 无 |
| web UI | A | Node c8 20/20 文件 lines/branches/functions/statements 全 100%；浏览器 E2E | 无 |
| docs | A | 索引/AGENTS/ARCHITECTURE/required docs + 链接检查 | 无 |
| CI | A- | test/race/harness（Windows+Linux）/cross-build/doc-freshness | 首次远端执行待观察 |
| 覆盖率门禁 | A | Go 全仓 statements/functions 100%，无例外；前端 20 文件四维 100%，无例外 | Go 无原生 branch 指标，已记录 |

## 评分规则

- A：100% 覆盖 + 边界/错误路径有测试 + 文档同步。
- B：核心路径有测试，覆盖率 80%+，存在已知缺口。
- C：覆盖率低或关键路径测试不足，可能掩盖回归。
- D：无有效测试/门禁。

分数变化必须在提交中给出证据（命令、覆盖率、测试名）。目标：所有交付域 ≥ A-。
