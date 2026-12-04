# Release 打包与 GitHub 发布

- 日期：2026-12-04
- 状态：active

## 目标

1. 产出 Windows 便携版单文件 exe 与安装包 exe（用户级安装，无需管理员）。
2. README 写明 Docker 部署与 Linux 直接部署（二进制 + systemd）两种方案。
3. 部署到服务器验证后补齐 README 截图。
4. 发布到 https://github.com/zer0clock/Crestload 。

## 非目标

- 不改压测算法、指标口径与报告 schema。
- 不引入容器化构建依赖；安装包只依赖 Inno Setup。

## 切片

1. 新增 `deploy/windows/crestload.iss`、`deploy/windows/ChineseSimplified.isl`、`scripts/build-installer.ps1`；
   生成 `dist/crestload.exe` 与 `dist/Crestload-Setup-<version>.exe`。
2. 新增 `deploy/crestload.service`、`deploy/install-linux.sh`；在 `docs/operations.md` 补 Linux systemd 部署。
3. README 新增「部署」章节（Windows 安装包 / Linux systemd / Docker），补截图与安装包说明。
4. 服务器部署验证：安装脚本、健康检查、systemd 状态、一次短压测。
5. 截图补全（概览/场景/脚本/历史/压测机/报告）。
6. 提交、打 tag、推送 GitHub 并创建 Release（含两个 exe 资产）。

## 验收

- 便携版 `crestload version` 显示发布版本；安装包可静默安装、运行、卸载且不留注册表残留。
- Linux：`systemctl status crestload` active，`/api/v1/healthz` 返回 `{"ok":true}`，一次 CLI 压测成功。
- README 截图来自本次部署，链接可在 GitHub 渲染。
- 仓库门禁全绿：`go test ./...`、`go test -race ./...`、`go vet ./...`、`node scripts/harness/check-all.mjs`。

## 风险

- 安装包不会自动停掉正在运行的 serve，升级前需退出托盘/控制台进程。
- 服务器与 GitHub 凭据不在仓库内，部署与发布依赖人工授权。
- 截图包含本机主机名与硬件信息，发布版仅用于演示。
