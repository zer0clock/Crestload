# 历史页全选、分页与批量操作

- 日期：2026-12-04
- 状态：completed（2026-12-04 服务器部署验证通过）
- 关联：[API](../../api.md)、[前端架构](../../FRONTEND.md)、[UI 设计](../../ui-design.md)、[Docker 部署](../../docker.md)

## 目标

1. 历史列表改为分页：默认每页 15 条，预设 30/50/100，支持输入自定义（1–200，与服务端上限一致）。
2. 表头增加全选当前页；选择跨页保留，支持批量删除与批量导出；保留两两对比。
3. 状态/搜索改为服务端筛选（`GET /api/v1/runs?status=&q=`），筛选覆盖全部历史，总数与分页基于筛选结果。
4. 交叉编译后部署到服务器（root@192.0.2.123:2280）验证新 UI 与 API。

## 非目标

- 不改运行详情/报告页、对比页与存储目录结构。
- 不新增鉴权、审计、服务端批量事务删除；批量删除逐条调用既有 DELETE。
- 不做历史汇总聚合接口；摘要卡继续描述当前页。
- 不改变 `GET /api/v1/runs` 无 status/q 参数时的默认行为（limit=50，offset=0）。

## 设计

### 后端

- `model.RunListFilter{Status, Query}`：状态精确匹配（忽略大小写），Query 对 run_id/name/script_name 做不区分大小写子串匹配。
- `store.ListRuns(limit, offset, filter)`：空筛选保留原有快速路径（只读本页 meta）；有筛选时扫描全部 meta 过滤后再分页，`total` 为筛选后总数。
- `control.Manager.List` 与 `api.RunManager` 透传 filter。
- `GET /api/v1/runs/export.zip?ids=a,b`：最多 100 个 run，先全部读取报告校验，再流式输出一个 zip，条目前缀 `<run_id>/`；空/超限 400，未知 run 404。单 run 导出重构为共享写入函数，条目顺序与内容保持不变。

### 前端

- 分页状态 `page/pageSize/filter/total`；切换筛选、页大小、删除后按需回到有效页；搜索 250ms 防抖并中止过期请求。
- 表头 checkbox 全选当前页；部分选中时 indeterminate；选择集以 run_id 维护并跨页保留；超过 100 条时批量导出给出提示而不发请求。
- 批量删除逐条 DELETE 后汇总成功/失败并刷新；批量导出走 `/runs/export.zip?ids=`。
- 摘要卡标注本页口径（本页完成/本页平均 QPS/本页最近）。

## 切片

| # | 切片 | 结果 |
|---|---|---|
| 1 | model/store/control 筛选 | 完成，新增过滤与分页组合用例 |
| 2 | API 列表筛选 + 单/批量导出 | 完成，单 run 导出写入顺序不变 |
| 3 | Web API 封装与历史页 UI | 完成，页面/API/DOM 单测四维 100% |
| 4 | 文档同步（api/FRONTEND/ui-design/acceptance/docker） | 完成 |
| 5 | 全量门禁 | 全部通过（见下） |
| 6 | 交叉编译 + rzsz + 预构建镜像部署 | 完成，容器 healthy |
| 7 | 服务器验证 | 完成，API + 真实浏览器 CDP 交互验证 |

## 验收结果

### 门禁与覆盖率

| 检查 | 结果 |
|---|---|
| `go test -count=1 ./...` | 23 个包全部 ok |
| `go test -race -count=1 ./...`（scripts/check.ps1 内） | 全部 ok |
| `go vet ./...` / `gofmt -l cmd internal examples` | 干净 |
| `powershell -File scripts/check.ps1` | all checks passed（含 linux/amd64 交叉构建） |
| `node scripts/harness/check-all.mjs` | 7/7 PASS（dependencies/sizes/logging/naming/docs/coverage/ui） |
| Go 覆盖率 | 改动包 statements 100%（api/store/control/model） |
| UI 覆盖率 | 26 个 JS 文件 lines/branches/functions/statements 100% |

### 部署

| 项 | 值 |
|---|---|
| 二进制 | `dist/crestload-linux-amd64`，32,465,056 bytes，sha256 `29652e1dff95199ee23396a518e263f1a1c77451446d2439121aac37e55f6854` |
| 传输 | rzsz 上传 gzip（sha256 `6a66b89b95fc6b4fe3efb03605379237a4a86705b270cf2bf6a79802b4cb7b71`），服务器解压后校验一致 |
| 镜像 | `Dockerfile.prebuilt` + `alpine:latest` 重建 `crestload:dev`，旧镜像保留为 `crestload:prev` |
| 版本 | `crestload dev-20261204-history (0e4f1f1, 2026-12-03T17:45:01Z, go1.27.4)` |
| 健康 | 容器 `Up (healthy)`；healthz `{"ok":true}`；about 版本与构建时间一致 |
| 数据 | 部署前无活动运行；仅修正 `data/` 属主（45 个 root:root 600 历史目录 → 10001），内容未改 |

### 服务器 API 验证

- `/runs?limit=15&offset=0` → total 87、items 15；offset=15 → items 15。
- `status=completed` → total 78 且全部 completed；`q=srv10k` → total 1；`status=aborted&q=c` → total 9 且全部 aborted。
- `/runs/export.zip?ids=<3 个 run>` → 246 KB zip，3 个 `<run_id>/` 目录，各含 report.json/html、CSV、JUnit。
- 空 ids → 400 `invalid_ids`；未知 run → 404；101 个 ids → 400 `too_many_ids`。

### 真实浏览器验证

无头 Chrome + CDP 打开 `http://192.0.2.123:8089/#/history`，断言：

- 默认 15 条/页、共 87 条、6 页；页大小选项 15/30/50/100/自定义。
- 切 30 → 30 行；下一页 → 第 31–60 条 / 第 2/3 页；自定义 7 → 7 行且输入框可见。
- 全选 → 15 条选中、批量按钮启用、对比禁用；取消一行 → 14 条且 indeterminate；清空 → 0。
- 状态=已完成 → 78 条且徽章一致；搜索 srv10k → 1 条；重置 → 87 条。
- 批量删除弹窗文案正确，取消后数据不变；console error 为 0。

截图：[history-pagination-dark.png](../../screenshots/history-pagination-dark.png)

## 风险与遗留

| 项 | 说明 |
|---|---|
| total 口径 | `ListRuns` 的 total 仍按 run 目录数统计；损坏/不可读目录会计入 total 但分页时跳过，可能出现稀疏页。已登记 TD-053。 |
| 批量导出内存 | 最多 100 个 run 的报告在写 zip 前载入内存；单次上限与前端提示一致。 |
| 批量删除 | 服务器验证只覆盖确认/取消与失败反馈，未对真实历史执行删除。 |
| 部署数据属主 | 容器入口只在数据目录不可写时递归 chown；历史遗留 root:600 文件需要手工 `chown -R 10001:10001 data`，已补 docker.md 排查项。 |

## 文档影响

- 新增本计划；已移入 `completed/` 并更新索引。
- 更新 `docs/api.md`（runs 筛选、批量导出）、`docs/FRONTEND.md`、`docs/ui-design.md`、`docs/acceptance.md`（U6）、`docs/docker.md`（历史记录权限排查）、`docs/exec-plans/tech-debt-tracker.md`（TD-053）。
