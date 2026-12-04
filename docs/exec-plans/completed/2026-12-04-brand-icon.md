# 品牌图标替换

- 状态：completed
- 日期：2026-12-04

## 目标与范围

将用户选定的 Crestload 峰形 PNG 接入 Web UI 左侧品牌标记和 favicon，作为本地静态资源随单二进制内嵌。

## 非目标

不迁移项目名称、命令、模块路径或 API，不改导航功能图标。

## 切片

1. 确认现有品牌入口、静态嵌入方式与 PNG 文件。
2. 复制图标到 web/static，替换两个 HTML 引用，同步 UI 设计文档。
3. 检查资源可读取、深浅主题显示，并执行仓库门禁。

## 验收

- 两个品牌入口使用同一本地 PNG，图片有固定尺寸且不重复朗读链接名称。
- 静态资源随 Go embed 分发，不依赖 CDN 或构建步骤。
- scripts/check.ps1 与 node scripts/harness/check-all.mjs 通过，记录真实退出码。

## 风险

小尺寸的栅格图标需要检查可辨识性；已有可执行文件需重新构建才能包含新资源。

## 文档影响

更新 docs/ui-design.md 的品牌资源说明及执行计划索引。仅静态资源和 HTML 变动，不涉及可执行逻辑的覆盖率变化。

## 验证结果

- `powershell -ExecutionPolicy Bypass -File scripts/check.ps1`：退出码 0；包含 `gofmt -l cmd internal examples`（无输出）、`go vet ./...`、`go test -count=1 ./...`、`go test -race -count=1 ./...`、Windows 与 Linux 构建，全部通过。
- 加载 `scripts/env.ps1` 后运行 `node scripts/harness/check-all.mjs`：退出码 0，7 组检查通过，包括 Go 覆盖率、前端测试与覆盖率。
- `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/e2e.ps1`：退出码 0，E2E PASS。
- 独立启动新构建的可执行文件：HTML 恰好引用图标两次；图标 HTTP 200、Content-Type 为 image/png、SHA256 与源文件一致；验证脚本退出码 0。
- 浏览器检查：本地静态预览中深浅主题均显示新峰形标记，图片加载完成，显示尺寸 30×30px；静态预览不提供 API，业务 E2E 单独使用真实服务器验证。
- 差异审查：仅品牌 HTML 引用、PNG 与文档改动；资源保持本地内嵌，首页链接可访问名称保留，无生产逻辑或架构边界变化。
- 服务器部署（2026-12-04 14:08）：版本 `dev-20261204-brand`，二进制 sha256 `e960d8c9a41bcd77ae0f2eb7ac21472ef60ca7db6f06f9ac70cb19ccbe0da22a`，经 rzsz 上传后由 `Dockerfile.prebuilt` 重建镜像并 `--force-recreate`；容器 healthy，`/api/v1/about` 版本/构建时间一致，`/images/crestload-icon.png` 200 且 sha256 与源文件一致（`1a7f5c4d...`），HTML 引用两次。

## 遗留债务

本次在 Windows PowerShell 5.1 下复现既有 TD-024（预期阈值失败被 stderr 处理转为脚本异常），已更新债务记录并用 PowerShell 7 完整通过 E2E。首次未指定 ExecutionPolicy 的 check.ps1 被本机策略阻止；仅在子进程中指定 Bypass 后通过，未更改系统策略。
