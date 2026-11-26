# 强制检查

所有规则由 node scripts/harness/check-all.mjs 统一执行；CI 与本地跑同一命令。
失败信息必须包含规则 ID、文件:行、原因、修法、重跑命令。

## 规则

| Rule | 检查 | 脚本 | 失败修法 |
|---|---|---|---|
| HARNESS-DEP-001 | 分层/域 import 边界 | scripts/harness/check-dependencies.mjs | 移除禁止的 import；确需例外则登记 .harness.json 并更新 ARCHITECTURE |
| HARNESS-SIZE-001 | 生产 .go ≤500 行、测试 ≤300 行（非空行口径） | scripts/harness/check-file-sizes.mjs | 拆分文件；历史文件 grandfather 只减不增 |
| HARNESS-LOG-001 | internal 生产代码禁止裸 fmt.Print/log.Print/println | scripts/harness/check-logging.mjs | 改用注入的 slog.Logger |
| HARNESS-NAME-001 | Go/JS/CSS 文件名命名约定 | scripts/harness/check-naming.mjs | 改为小写、Go 下划线/JS 连字符 |
| HARNESS-DOC-001 | required docs 存在、内部链接可解析、ARCHITECTURE 域齐全 | scripts/harness/check-docs.mjs | 补文档/修链接/更新域表 |
| HARNESS-COV-001 | Go 每文件 statements/functions 100% | scripts/harness/check-coverage.mjs | 补有断言单测；禁止忽略/跳过/降阈值 |
| HARNESS-UI-001 | 前端 JS 语法 + Node 覆盖率命令 | scripts/harness/check-ui.mjs | 修语法/补 UI 测试；例外记录在 .harness.json |

## 覆盖率策略（B 方案）

- Go：所有包含文件 100% statements，100% functions；Go 原生 coverprofile 不提供 branch 指标，
  以 functions + 100% statements 作为分支的近似证据。main/组合根逻辑已拆到可测函数；
  cmd 与 examples 当前也达到 100%，coverage.exceptions 为空。
- 前端：Node V8 coverage 的 lines/branches/functions 目标 100%；DOM/ECharts 页面层如不能
  100%，逐文件登记例外并由浏览器 E2E 覆盖。
- 不使用 legacy baseline 作为长期门槛；迁移期的基线只允许被删除，不允许下调。
- CI：Windows + Linux 双平台跑 Go 覆盖率；前端在 Linux 跑 Node 覆盖率 + 浏览器 smoke。

## 例外

所有例外必须同时出现在这里、.harness.json、ARCHITECTURE.md（如涉及边界）与 QUALITY_SCORE.md。
