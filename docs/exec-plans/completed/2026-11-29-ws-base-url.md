# HTTP + WebSocket 双 base URL（ws_base_url）

- 日期：2026-11-29
- 状态：completed（2026-11-29 部署验证通过）
- 关联：[场景语法](../../scenarios.md)、[协议参考](../../protocols.md)、[API](../../api.md)、[Docker 部署](../../docker.md)

## 目标

1. `RunConfig` 增加 `ws_base_url`（JSON/API/UI/CLI），与 `base_url` 并列，用于同一次运行中单独指定 WebSocket 目标。
2. 设置后，所有 WS endpoint 的 scheme/host/port 统一替换为该 origin；脚本中 `websocket.url` 的 path、query 保留。
3. 不设置时不改变任何现有行为。
4. 用本地 + 远端真实混合压测验证 HTTP 与 WS 均成功。
5. 通过既有 `Dockerfile.prebuilt` 路径重新部署服务器容器。

## 背景

`run_20261129_224720_5a4e4bfe67` 中 HTTP 全部成功，但 WS 连接 `127.0.0.1:8080` 被拒
（`ws-echo` 102316、`ws-fixed` 34335 次 target error）。脚本用
`{{env.WS_URL|ws://127.0.0.1:8080/ws}}` 回退，而 UI/API 运行配置只能设置 HTTP
`base_url`，无法设置 env 或第二个目标。

## 设计

- `ws_base_url` 是**运行级 origin 覆盖**，不是脚本 defaults，也不是路径前缀。
- 只接受 `ws://host[:port]` / `wss://host[:port]`（可带结尾 `/`），拒绝 path/query/fragment。
- 覆盖时替换 scheme/host/port，保留 path/query/fragment，清空旧 userinfo。
- 空值完全走旧逻辑；`base_urls` 加权仍只作用于 HTTP；WS 单目标。
- 不做：`defaults.ws_base_url`、相对 WS path、WS 多目标加权、Starlark WS、自动 http→ws 推导。

## 范围

- 生产：`internal/model`、`internal/engine`、`internal/runtime`、`internal/health`、`cmd/crestload`、`web/static/js`。
- 测试：对应 Go/JS 单测 + 本地/远端 E2E。
- 文档：scenarios/protocols/api/README/ui-design/operations/metrics/internal-contracts/SECURITY/acceptance/docker/importing/tech-debt。
- 部署：交叉编译 → SFTP 分块传输 → `Dockerfile.prebuilt` 重建 → compose 重启 → E2E。

## 非目标

- 不改 v2 场景 schema、不改图形化构建器、不改用户已保存脚本。
- 不支持相对 WS path、WS 多目标加权、Starlark WS。
- 不重新上传服务器完整源码树；不跑源码构建路径（沿用 TD-028）。
- 不提交/推送 git。

## 切片

| # | 切片 | 验证 |
|---|---|---|
| 1 | model：字段、归一化、校验 | `go test ./internal/model` |
| 2 | engine：factory setter、`resolveWSURL`、buildWebSocket 接线 | `go test ./internal/engine` |
| 3 | runtime：Compiled 字段/accessor、NewFactory、plan | `go test ./internal/runtime` |
| 4 | health preflight：base_url + ws_base_url DNS | `go test ./internal/health` |
| 5 | CLI：run/validate 的 `--ws-base-url`、usage | `go test ./cmd/crestload` |
| 6 | API：POST /runs 透传 | `go test ./internal/api` |
| 7 | Web UI：运行表单、运行页/报告页展示 | `node web/test/check-coverage.mjs` |
| 8 | 文档同步 | `node scripts/harness/check-all.mjs` |
| 9 | 全量门禁 | 五条必跑命令 |
| 10 | 本地 E2E | loadtarget 127.0.0.1:8080 混合压测 |
| 11 | 部署 + 远端 E2E | 容器 healthy；用户脚本五个 endpoint 全成功 |

## 验收

- 用户脚本（内容不改）使用 `base_url=http://192.0.2.107:8080` + `ws_base_url=ws://192.0.2.107:8080` 重跑：五个 endpoint success > 0，`errors` 为空，报告保留 `config.ws_base_url`。
- 本地 `loadtest/crestload.yaml` 对 127.0.0.1:8080 同样通过。
- `go test ./...`、`go test -race ./...`、`go vet`、`gofmt -l`、`scripts/check.ps1`、`node scripts/harness/check-all.mjs` 全绿；新增/修改代码 100% 覆盖。
- 容器 `Up (healthy)`，healthz/about/version 正常；UI 资源含 `ws_base_url`。

## 风险

| 风险 | 缓解 |
|---|---|
| Docker Hub 拉取受限 | 预构建路径 + 服务器已有 `alpine:latest` |
| 32MB 二进制传输中断 | gzip+base64 256KiB 分块（MCP 单次写入上限）；SHA-256 校验；失败不替换旧文件 |
| 构建超时 | `terminal_start` 后台执行 + poll；构建成功前旧容器继续服务 |
| 重启中断运行 | 部署前确认无活动运行 |
| loadtarget 不可用 | 先检查 `/ping`；必要时请用户启动 |
| 覆盖语义误用 | UI/文档明确 origin 覆盖；不设置则不变 |
| TD-020 flaky | 空载复跑目标用例并记录 |

## 文档影响

- 新增本文；完成后移入 `completed/` 并更新索引。
- 更新 scenarios/protocols/api/README/ui-design/operations/metrics/internal-contracts/SECURITY/acceptance/docker/importing/tech-debt。

## 验证结果（2026-11-29）

| 检查 | 结果 |
|---|---|
| Go 单测 | `go test ./...` 23 个包全部 ok |
| Go race | `go test -race ./...` 全部 ok |
| 静态检查 | `gofmt -l cmd internal examples` 干净；`go vet ./...` ok |
| check.ps1 | `powershell -File scripts/check.ps1` → all checks passed（含 linux/amd64 交叉构建） |
| Harness | `node scripts/harness/check-all.mjs` → dependencies/sizes/logging/naming/docs/coverage/ui 全部 PASS |
| 覆盖率 | Go statements/functions 100%；UI 26 文件四维 100% |
| 本地 E2E | loadtarget 127.0.0.1:8080；20 VU/5s：http-ping 1983、http-json 1983、http-echo 657、ws-echo 2029、ws-fixed 620，errors=0 |
| 二进制 | sha256 `6e958308d01b7118f5f57c489f5abf04a73c1108233619a6be5b9699fbe35ee5`，32,174,240 bytes；与本地一致 |
| 部署 | 镜像 `crestload:dev` 经 `Dockerfile.prebuilt` 重建；容器 `Up (healthy)`；healthz `{"ok":true}`；UI 资源含 `f-ws-base-url`/`ws_base_url` |
| 远端 E2E | 用户脚本不改：`run_20261129_234434_48fb7a731d`；http-ping 3051、http-json 3051、http-echo 1043、ws-echo 3054、ws-fixed 1004，errors=0；QPS 1079.7、TPS 789.2 |
| 修复前对照 | `run_20261129_224720_5a4e4bfe67` 的 136651 次 `ws_dial_conn_refused` 在本次为 0 |

未覆盖/限制：服务器完整源码树未重新上传（镜像只依赖预构建二进制）；`ws_base_url` 仅单 origin，
无场景 defaults/相对 path/WS 多目标加权（TD-029）；源码构建路径仍受 Docker Hub 拉取限制（TD-028）。
