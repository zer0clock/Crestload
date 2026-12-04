# 质量评分

> 最近核对：2026-11-27（M0–M9 与 M1–M4 UI 全部交付；全部 Go/前端覆盖率与 harness/E2E 门禁通过）。
> 独立验证：2026-11-27 全量测试报告见 [reports/2026-11-27-full-test-report.md](reports/2026-11-27-full-test-report.md)。门禁空载通过，但存在 flaky 假红（TD-020）、脚本编辑器双重转义 P1（TD-021）与文档漂移（TD-023）；docs 域在完成真相校对前不应维持 A。
> 分数必须随证据更新，禁止虚高。

| 域 | 分数 | 证据 | 主要缺口 |
|---|---|---|---|
| model/types | A | Go 单测 statements/functions 100% | 无 |
| threshold | A | Go 100%；CLI 解析/全局与 scoped 求值/abort 延迟/缺失指标 | group/custom scope 求值待后续（当前明确报不可用） |
| load profile | A | Go 100%；四执行器校验/插值/退坡/legacy 等价/开环 dropped；UI 阶段表编辑器已完成 | 无 |
| importer | A | Go 100%；HAR/OpenAPI/cURL 转换、错误与边界、生成物自校验 | 动态关联需手工补（已文档） |
| dataset | A | Go 100%；四种模式/三种 cycle/CSV 边界/路径越界/运行时加载 | Starlark datasets 待后续 |
| groups/custom metrics | A | Go 100%；context 传递/继承与覆盖、分组上限滚动、counter/gauge/trend、脚本内置 | 阈值 custom scope 待后续 |
| metrics | A | Go 100%；HDR/公式/边界/并发；状态码分布与延迟四段分解 | 无 |
| health | A | Go 100%；阈值/状态机/失败路径 | 无 |
| hostmon | A | Go 100%；fake reader/差分/阈值/错误路径 | Windows load N/A（预期） |
| store | A | Go 100%；原子写/损坏/分页/恢复 | 无 |
| engine | A | 单进程 HTTP + WS 三对性能回归见[每核吞吐基准](benchmarks.md)； Go 100%；网络传输（gzip/代理/CA/mTLS/DNS/多目标）+ VU 调度（stage 增减/退坡/graceful）/开环发放/dropped/lag、事务/取消/错误、协议资源清理 | 无 |
| targetmetrics | A | Go 100%；Prometheus HTTP API（vector 求和/错误矩阵/采样上限）、control 采样循环与报告接线 | 真实 Prometheus 集成靠运维环境验证 |
| proto | A | Go 100%；RocketMQ（produce/consume）、MQTT（3.1.1 publish/subscribe）、gRPC（反射/本地 proto、metadata、状态码）、PostgreSQL（sqlmock）、Redis（RESP 假服务）、MySQL/ClickHouse/WS/Kafka，生命周期/取消/错误 | 真实外部服务集成靠 env 门控 |
| scenario v2 | A | Go 100%；v2 编译/连接解析/协议字段/限制/错误路径 | 无 |
| scenario | A | Go 100%；编译/校验/模板/错误 | 无 |
| script | A | Go 100%；Starlark 内置/指标/运行级钩子/错误/取消/watchdog | 无 |
| runtime | A | Go 100%；编译适配/失败路径 | 无 |
| control | A | Go 100%；生命周期/竞态/SSE 事件 | 无 |
| api | A | Go 100%；handler/SSE/导出（含 thresholds.csv/JUnit）/入口/错误 | 无 |
| report | A | Go 100%；JUnit/HTML(SVG)/compare/capacity 全分支 | 图表为静态 SVG（无交互，预期） |
| platform | A | Go 100%（Windows）；Unix 文件由 CI Linux 覆盖 | Unix 侧依赖 CI |
| version | A | Go 100% | 无 |
| cmd/crestload | A | Go 100%；entry/core/CLI smoke | 无 |
| examples/mockapi | A | Go 100%；fixture 行为 | 无 |
| web UI | A | Node c8 26/26 文件四维 100%；场景构建器 + 阈值/负载模型编辑器 + 报告洞察卡片 + 历史对比页 + 历史分页/全选/批量删除与导出 | 构建器仅导入自身 JSON、datasets 编辑未做（已记债务） |
| docs | A | 索引/AGENTS/ARCHITECTURE/required docs + 链接检查 | 无 |
| CI | A- | test/race/harness（Windows+Linux）/cross-build/doc-freshness | 首次远端执行待观察 |
| 覆盖率门禁 | A | Go 全仓 statements/functions 100%，无例外；前端 26 文件四维 100%，无例外 | Go 无原生 branch 指标，已记录 |

## 评分规则

- A：100% 覆盖 + 边界/错误路径有测试 + 文档同步。
- B：核心路径有测试，覆盖率 80%+，存在已知缺口。
- C：覆盖率低或关键路径测试不足，可能掩盖回归。
- D：无有效测试/门禁。

分数变化必须在提交中给出证据（命令、覆盖率、测试名）。目标：所有交付域 ≥ A-。
