# 安全

## 信任边界

- crestload 默认只监听 127.0.0.1，无鉴权；本机单用户工具模型。
- --allow-remote 会暴露 API/UI 与主机指标；远程使用必须放在受控网络/反向代理后，并自行加认证。
- 容器部署默认把 8089 映射到所有网卡（等价 --allow-remote，无鉴权）；边界与隧道方案见 [Docker 部署](docker.md)。
- UI 不加载第三方 CDN；CSP 只允许 self；ECharts 本地 vendor。

## 数据与秘密

- data/ 保存脚本、配置（redacted）、报告、错误样例；variables 中的值可能敏感，报告不保证脱敏。
- 报告/导出 ZIP 只应分享给可信对象。
- 脚本运行时：Starlark 沙箱限制文件/网络访问；HTTP 内置函数可访问脚本指定的目标 URL。
- 不在日志打印请求头/body；错误样例有长度与数量限制。
- 构建：CGO_ENABLED=0；无动态库依赖。

## 威胁模型（当前）

- 本地误用 > 远程攻击；主要风险是 0.0.0.0 暴露、恶意脚本、报告泄露。
- 远程部署需要：TLS 终止、认证、访问控制、网络隔离；这些不在 crestload 内实现。

## 报告漏洞

通过私有渠道联系 maintainers；不要在公开 issue 中贴敏感目标/凭据。

## 性能剖析端口（v1.2）

`--pprof <addr>` 会启动 Go 标准库 pprof 监听，**没有任何鉴权**，且能读取命令行、堆、goroutine 与 CPU profile。

- 默认关闭；`serve` 与 `run` 都需要显式传参才启用。
- 只应绑定回环地址（`127.0.0.1:6060` 或 `[::1]:6060`）。绑定到其他地址时程序会打印警告，但不会阻止。
- 容器部署时把端口映射到宿主机回环：`-p 127.0.0.1:6060:6060`，不要映射到 `0.0.0.0`。
- 与 8089 管理端口同属受信边界：跨网访问必须走 SSH 隧道。
## 多协议连接（v1.2）

- MySQL/ClickHouse/Kafka 的 host、user、password、DSN 参数保存在脚本 content 中；脚本内容会随报告保存。
- 优先使用 {{env.NAME}} 模板；构建器对明文字面量密码给出 warning，但不会阻止保存。
- 连接字段禁止 {{vu.*}}/{{vars.*}}/{{run.*}}，避免运行期把凭据写入指标/日志。
- 错误样例会截断，驱动错误不主动拼接密码/DSN；但第三方库错误文本仍可能包含主机信息，报告只应分享给可信对象。
- TLS：支持 true/skip-verify；不支持自定义 CA/mTLS/Kerberos。生产环境建议在受控网络内使用并避免 skip-verify。

## 网络配置（v1.6）

- `http.proxy_url`、`http.ca_file`、`http.cert_file/key_file` 由运行配置/CLI 提供，
  属于本机可信输入；脚本不能修改。证书/密钥文件以进程权限读取。
- 代理会看到目标 URI 与头；mTLS 私钥落在磁盘上时请限制权限。
- `base_urls` 只允许 http(s) URL；数量与权重在启动时校验。
- `ws_base_url` 只允许 ws(s) origin（拒绝 path/query/fragment）；运行启动时校验。
