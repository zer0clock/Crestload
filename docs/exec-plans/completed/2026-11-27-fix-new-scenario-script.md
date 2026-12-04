# 修复：前端无法新增场景与脚本（路由遮蔽 + 编辑器双重转义）

- 日期：2026-11-27
- 状态：completed（2026-11-27 验证通过）
- 关联：[测试报告 §5.1](../../reports/2026-11-27-full-test-report.md)、[前端架构](../../FRONTEND.md)、[API](../../api.md)
- 关联债务：TD-021（模板内双重转义）、TD-023（路由表文档漂移）

## 目标

1. `#/scenario/new` 渲染图形化构建器（不再显示场景列表）；`#/scripts/new` 渲染带默认内容的源码编辑器（不再显示空态）。
2. 新建场景 / 新建脚本可以保存，并分别跳转到 `#/scenario/{id}` / `#/scripts/{id}`。
3. 脚本编辑器的名称与内容按原文显示与提交（引号、`<`、`&`、前导换行不丢失、不出现 HTML 实体）。
4. 不引入导航/请求死循环；既有列表/编辑/删除/导入导出行为不变。

## 根因（已验证）

- **路由遮蔽**：`web/static/js/app.js` 把 `/scenario/new`、`/scripts/new` 作为静态路由注册在 `:id` 之前；`router.js` 的 `matchPattern` 对静态命中返回 `params = {}`，页面用 `ctx.params.id === 'new'` 判断新建，于是走列表/空态分支。
- **replace 自跳转死循环**：`pages/scripts.js` 的 `startNewDraft()` 无条件 `navigate('/scripts/new', { replace: true })`；仅删静态路由会反复重挂载（jsdom 实测 1s 内 50+ 次导航）。
- **双重转义（TD-021）**：`html` 模板自动转义，页面又包 `escapeHTML`；`textarea` 渲染实体（`&quot;`/`&lt;`/`&amp;`、且 innerHTML 方式丢前导换行），用户编辑后保存会把实体写回，损坏脚本内容。

## 范围

- `web/static/js/app.js`：删除两条冗余静态路由，由 `:id` 承载 `params.id='new'`。
- `web/static/js/router.js`：replace 且目标等于当前 hash 时为 no-op。
- `web/static/js/pages/scripts.js`：名称/内容/校验文案去掉模板内多余 `escapeHTML`；textarea 改用 DOM `.value` 注入。
- `web/static/js/pages/home.js`、`host.js`、`report.js`、`run.js`：TD-021 收尾（9 处模板内多余转义 + 未使用的导入）。
- 测试：`web/test/router.test.js`、`app.test.js`、`app-autoboot.test.js`、`pages/scripts.test.js`、`pages/report.test.js`。
- 文档：本计划、`FRONTEND.md`、`api.md`、`tech-debt-tracker.md`；完成后归档。

## 非目标

- 不新增一等场景 API / 不改「脚本即场景」存储模型与 schema；Go 后端零改动。
- 不处理 TD-023 的其余文档漂移、报告页阈值展示（TD-022）、容量 SLO 文案（TD-025）等既有债务。
- 不引入前端构建步骤或新依赖。

## 切片

| # | 切片 | 验证 |
|---|---|---|
| 1 | 回归测试先行（router replace 守卫、新建路由渲染、编辑器原文/保存往返、报告文案断言、路由数 12→10） | 定向跑红：3 个用例失败 |
| 2 | 路由表 + 导航守卫 | `router.test.js`/`app.test.js`/`app-autoboot.test.js` 全绿 |
| 3 | 编辑器与 TD-021 转义收尾 | 全量 UI 单测全绿；c8 四维 100% |
| 4 | 文档/债务、全量门禁、重建重启、归档 | 见验收 |

## 验收

- 全量 UI 单测通过（396 基线 + 3 新增 = 399）。
- `node web/test/check-coverage.mjs`：26 个 JS 文件 lines/branches/functions/statements 100%，零例外。
- `node scripts/harness/check-all.mjs` 7/7 组 PASS；`go test ./...`、`go test -race ./...`、`go vet`、`gofmt`、`scripts/check.ps1`、`scripts/e2e.ps1` 通过。
- 重建并重启 8089 实例后：线上 `/js/app.js` 不再注册 `/scenario/new`、`/scripts/new`，`/js/router.js` 含同目标短路；jsdom + 真实 HTTP 完成「新建场景/脚本 → 保存 → 打开」冒烟。

## 风险

| 风险 | 缓解 |
|---|---|
| 删除静态路由改变 `routes.length` | 同步 3 处测试断言（12→10） |
| replace 同目标 no-op 影响既有保存后重挂载 | 页面已在本地更新 `savedScript`/`dirty`；脚本页既有保存用例 + 新增用例覆盖 |
| 转义修复改变实体字符显示 | 仅 `report.test.js` 一处既有断言更新；新增 scripts 原文/往返断言 |
| 重启 8089 中断当前页面 | 确认无活动运行后重启，`data/` 保留；可跳过重启，下次启动生效 |

## 文档影响

- 新增本计划；更新 `docs/FRONTEND.md`、`docs/api.md` 路由表；TD-021 标记 resolved、TD-023 去掉路由子项；完成后移入 `completed/` 并更新两个 README。

## 验证结果

| 命令 | 结果 |
|---|---|
| `node --test --test-force-exit "web/test/**/*.test.js"` | **399/399 pass**（基线 396 + 新增 3），exit 0 |
| `node web/test/check-coverage.mjs` | **26/26 文件** lines/branches/functions/statements 全 100%，零例外，exit 0 |
| `gofmt -l cmd internal examples` / `go vet ./...` | 无输出 / exit 0 |
| `go test -count=1 ./...` | 23/23 包 ok，exit 0 |
| `go test -race -count=1 ./...`（w64devkit gcc） | 23/23 包 ok，无 data race，exit 0 |
| `node scripts/harness/check-all.mjs` | **7/7 组 PASS，exit 0**（第 3 次运行；前两次见下方 flakes） |
| `pwsh -NoProfile -File scripts/check.ps1` | gofmt/vet/test/race/build/cross 全通过，exit 0 |
| `pwsh -NoProfile -File scripts/e2e.ps1` | **E2E PASS**，exit 0（临时端口，未占用 8089） |
| 重建 + 重启 8089 | `dist/crestload.exe` 12:40:45 重建；重启后 pid 15620，health ok；线上 `/js/app.js` 10 条路由、无 `/new` 静态路由，`/js/router.js` 含同目标短路，`/js/pages/scripts.js` 含 `.value` 注入 |
| 线上 jsdom 冒烟（真实 HTTP） | 新建场景→保存→重新打开（v2 JSON）通过；新建脚本（名称含 `<>&"`、内容含引号/`<`/`&`/前导换行）→保存，服务端内容与原文逐字节一致；重新打开编辑器 `.value` 与原文一致、无 `&quot;`/`&amp;`；测试数据已删除（data/scripts 仍为 6 个示例） |

测试先行证据：修复前定向跑 `router.test.js`+`scripts.test.js`+`report.test.js` 恰好 3 个新/改用例失败（replace 守卫、编辑器原文、报告文案），修复后全绿。

门禁 flake 记录（TD-020，非本次改动引入）：`check-all` 第 1 次 docs 组因 5 处**既有**失效链接失败（已顺带修正：`tech-debt-tracker.md` 的 `reports/…` 与测试报告里的 4 个仓库相对链接），第 2 次覆盖组复发 `TestArrivalRateSchedulesIterations`（`scheduled = 44, want about 100`）——与 [测试报告 §3](../../reports/2026-11-27-full-test-report.md) 记录的负载敏感 flaky 一致；空载第 3 次 7/7 全绿。

遗留：真实浏览器点击复验依赖用户刷新已打开的 8089 页面（本会话 browser lane 不可用，已用 jsdom+真实 HTTP 覆盖同一路径）；TD-022/TD-023 其余项/TD-025 不在本计划范围。
