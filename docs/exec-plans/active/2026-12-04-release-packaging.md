# Release 打包与 GitHub 发布

- 日期：2026-12-04
- 状态：active（部署验证已完成，GitHub 发布待授权）

## 目标

1. 产出 Windows 便携版单文件 exe 与安装包 exe（用户级安装，无需管理员）。
2. README 写明 Docker 部署与 Linux 直接部署（二进制 + systemd）两种方案。
3. 部署到服务器验证后补齐 README 截图。
4. 发布到 https://github.com/zer0clock/Crestload 。

## 进展

- [x] Windows：`scripts/build-installer.ps1` + Inno Setup，产出 `dist/crestload.exe`（32 MB）与 `dist/Crestload-Setup-1.2.0.exe`（10.3 MB）；静默安装/运行/卸载已实测。
- [x] Linux：`deploy/crestload.service`、`deploy/install-linux.sh`；README 与运维手册补充 systemd 部署。
- [x] 服务器验证（192.0.2.123，Ubuntu 24.04）：安装为 systemd 服务、healthz 通过、50 VU 混合场景 25s 跑出 144,727 QPS / 0 错误。
- [x] 截图：`docs/screenshots/2026-12-04-server/` 六张（概览/场景/脚本/历史/压测机/报告），已写入 README。
- [ ] GitHub：推送与 Release 需要可写仓库的凭据（PAT 或设备码登录）。

## 非目标

- 不改压测算法、指标口径与报告 schema。
- 不引入容器化构建依赖；安装包只依赖 Inno Setup。

## 验收

- 便携版 `crestload version` 显示发布版本；安装包可静默安装、运行、卸载且不留注册表残留。
- Linux：`systemctl status crestload` active，`/api/v1/healthz` 返回 `{"ok":true}`，一次 CLI 压测成功。
- README 截图来自本次服务器部署，链接可在 GitHub 渲染。
- 仓库门禁全绿：`go test ./...`、`go test -race ./...`、`go vet ./...`、`node scripts/harness/check-all.mjs`。

## 风险

- 安装包不会自动停掉正在运行的 serve，升级前需退出控制台进程。
- 服务器上的旧 gostress 容器已停止并删除（镜像保留可回滚），新服务占用 8089 且只监听回环。
- 截图包含服务器主机名与硬件信息，发布版仅用于演示。
