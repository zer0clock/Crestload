# v1 验收记录

> 对应实施计划 §1.5。日期：2026-11-26。

| ID | 状态 | 证据 |
|---|---|---|
| A1 构建与启动 | 通过 | Windows 单二进制构建成功；serve 后 GET / 返回 200，index/app.css/js 模块均 200；UI 资源由 go:embed 内嵌，无外部 CDN；UI 子代理用 headless Chrome 完成 8/8 浏览器断言。 |
| A2 脚本管理 | 通过 | UI/API 支持创建、读取、更新、删除、上传、服务端校验；YAML/Starlark 示例均 validate 通过；校验错误带行号（Starlark file:line:col）。API 集成测试覆盖。 |
| A3 压测控制 | 通过 | users/spawn_rate/duration 生效；API E2E 验证 start→completed、409 单 active run、stop、abort；control 单测覆盖状态机、单 active、非法配置。 |
| A4 指标正确性 | 通过 | QPS/TPS/失败率/生成端错误公式有 metrics 单测（覆盖率 91.1%）；API E2E 校验快照/report 的 qps.total、tps.total、series；YAML shop 运行中 QPS=127、TPS=39，事务名与计数符合权重。 |
| A5 复杂事务 | 通过 | examples/shop.yaml 对 mockapi 运行成功：QPS 26.8、TPS 8.2；下单事务/查看商品详情分别统计；Starlark login.star 运行成功：browse_flow/checkout/relogin 事务；Token/Cookie 流程可用。 |
| A6 结果可信 | 通过 | 请求结果分 success/target_error/generator_error；5,000 VU 压测的 641 个错误全部为目标端 connection refused，生成端错误 0，报告 quality.generator_limited=true；健康事件与阈值单测。 |
| A7 实时与持久化 | 通过 | API E2E：SSE 首帧 snapshot、运行完成、report、export.zip；重启服务后历史仍可查询；启动时 RecoverInterrupted 标记未完成 run。 |
| A8 自监控 | 通过 | health 覆盖率 90.8%；100 VU selftest 触发 critical/limited；运行时快照包含 CPU/GC/调度 P99/goroutine/heap/RSS 与事件；UI 健康横幅由子代理浏览器验证。 |
| A9 性能 | 部分通过（见注） | 独立目标进程：100 VU 23,399 QPS（生成端 CPU 76%）；5,000 VU 11,445 QPS，生成端 socket 错误 0，RSS 393MB，健康 limited=true；500/1000 VU 因目标与生成器共享 8 线程 CPU，吞吐下降到 1.5–2 万。详见 docs/benchmarks.md。 |
| A10 安全默认 | 通过 | 默认 127.0.0.1:8089；非 loopback 必须 --allow-remote；CSP/安全头；请求头脱敏；脚本/请求体大小限制；Starlark 沙箱（无文件/OS/任意网络）。 |
| A11 质量 | 通过 | gofmt、go vet、go test ./...、go test -race ./...（本机便携 gcc）、Windows/Linux/Darwin 交叉编译均通过；总覆盖率 79.3%（≥70），核心包平均 83.7%（scenario 80.2、metrics 91.1、engine 76.6、control 86.7，≥80）。 |
| A12 文档 | 通过 | README + docs/{scenarios,scripts,metrics,api,architecture,operations,benchmarks,acceptance,internal-contracts}.md。 |

## 测试命令与结果

```powershell
.\scripts\check.ps1
# gofmt / vet / go test / go test -race / build / linux cross build：全部通过

.\scripts\e2e.ps1
# E2E PASS：脚本→启动 run→实时快照→report→export.zip→重启后历史仍在

.\dist\gostress.exe selftest --users 100 --duration 10s
# 约 22,777 QPS（目标与生成器同进程，共享 CPU）
```

覆盖率（2026-11-26）：

```
total: 79.3%
api 54.1% · control 86.7% · engine 76.6% · metrics 91.1%
health 90.8% · model 85.1% · platform 64.3% · runtime 79.2%
scenario 80.2% · script 81.5% · store 71.0%
```

## 已知差距与说明

1. **A9 不是“服务端容量”结论**：本机目标进程与生成器共享 CPU；100 VU 是较平衡点，5,000 VU 时整机饱和，数字用于验证高并发下不出现生成端 socket 错误及健康标记有效，不用于声称目标上限。
2. **API 包覆盖率 54.1%**：核心链路有端到端测试，但错误分支/CRUD 边界未全部单测；已记录为后续补测项。
3. **pprof 未内置**：v1 未提供 --pprof flag；性能分析可通过 go test/benchmark 或 v1.1 增加。
4. **Linux 仅交叉编译**：本机无 Docker/WSL，未在 Linux 运行时验收；v1.1 补 Linux CI/运行验证。
5. **未做分布式/开放环/CSV/gRPC/鉴权**：均在 v1 计划中明确为非目标。
6. **race 依赖本机 gcc**：check.ps1 检测不到 gcc 时会跳过并提示；本机使用仓库外便携 w64devkit 验证通过。
