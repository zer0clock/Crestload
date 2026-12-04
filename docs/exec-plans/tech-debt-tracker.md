# 技术债务

| ID | 债务 | 严重度 | 影响 | 计划 |
|---|---|---|---|---|
| TD-056 | E2E 的预期阈值失败在 Windows PowerShell 5.1 下被 native stderr + Stop 提前中断 | low | scripts/e2e.ps1 无法检查预期退出码 99；使用 PowerShell 7 可执行该路径，README 已注明 | 下次修改 E2E 脚本时兼容 native stderr 捕获，并分别在 Windows PowerShell 5.1 / PowerShell 7 验证退出码 99 |
| TD-054 | 项目尚未指定 LICENSE；README 明确说明许可状态 | medium | GitHub 公开源码后，使用者仍缺少明确授权条款 | 仓库所有者在正式开放使用前选择许可证，再添加根 LICENSE 与 README 链接 |
| TD-055 | 历史截图与基准图保留采集时的视觉名称 | low | docs 历史证据中的像素名称可能与当前 Crestload 不一致；新版 README 不引用旧截图 | 后续更新产品截图时使用新构建重新采集；历史基准图保留原始证据，不伪造重绘结果 |
| TD-001 | ~~Go 覆盖率 73.6%~~ | resolved | 已补齐到 100% statements/functions，无例外 | 2026-11-26 |
| TD-002 | runtime -> store 依赖（HashContent） | medium | 分层边界例外 | 迁移到 foundation 工具包；.harness.json 已登记 |
| TD-003 | ~~main/组合根覆盖率~~ | resolved | main 已抽到 entry.go 并可由测试注入 osExit；包 100% | 2026-11-26 |
| TD-004 | ~~前端测试/覆盖率缺失~~ | resolved | c8 20/20 文件四维 100%；harness UI gate 通过 | 2026-11-26 |
| TD-005 | platform Unix 文件仅由 CI 验证 | medium | 本地只能验证 Windows | CI Windows+Linux harness |
| TD-006 | hostmon DataDisk 挂载点可能是长路径（Windows） | low | UI 展示不够紧凑 | hostmon 归一化或 UI 截断 |
| TD-007 | ~~docs 无索引/无根 ARCHITECTURE/AGENTS~~ | resolved | 已建立知识库与入口 | 2026-11-26 |
| TD-008 | ~~无机械分层/大小/日志/文档检查~~ | resolved | node scripts/harness/check-all.mjs | 2026-11-26 |
| TD-009 | project-harness 参考 checkout 在 repo 根且被 ignore | low | 容易误认为已安装 harness | 文档说明；不提交 |
| TD-010 | 构建器只导入自身导出的 v2 JSON，不能反向解析手写 YAML | low | 手写 YAML 需用源码编辑器 | 可加服务端 YAML⇄模型转换端点 |
| TD-011 | 多协议无真实外部服务 CI 集成 | medium | 仅 sqlmock/httptest/kfake 覆盖 | 增加 env 门控集成任务与专用 CI runner |
| TD-012 | Kafka consume 每 VU 一个 consumer | medium | 高 VU 数时 broker 压力大 | 可增加共享 consumer/分区直连模式 |
| TD-013 | ClickHouse 仅 HTTP 接口、无 mTLS/自定义 CA | low | 受限于标准库 transport | 后续增加证书与认证方式 |
| TD-014 | RocketMQ/PostgreSQL/Redis/MQTT 真实集群集成不在 CI | medium | 驱动层仅 seam/sqlmock/假 broker 覆盖；真实协议语义靠人工冒烟 | 增加 env 门控集成 job（专用 runner） |
| TD-015 | MQTT 仅单主题 publish/subscribe、QoS 0/1 | low | 无 QoS2/持久会话/多订阅 | 按需求扩展；文档已声明边界 |
| TD-016 | RocketMQ consume 为每 VU push consumer（广播模式） | low | 高 VU 数时连接数高 | 可增加共享 consumer/集群模式 |
| TD-017 | 场景构建器 UI 未覆盖 datasets/阈值/profile 编辑 | medium | 这些能力需手写 YAML 或运行页表单 | 场景构建器 datasource 编辑器列为后续 UI 切片 |
| TD-018 | 历史对比仅客户端拉两份报告 | low | 无服务端 compare API；跨版本字段差异需客户端兼容 | 可复用 report 包增加 /compare 端点 |
| TD-019 | UI 单测串行执行（concurrency=1） | low | UI 门禁约 70s（原并发下 jsdom 拖拽测试抖动） | 修复拖拽测试时序后可恢复并发 |
| TD-020 | 实时/时序测试负载敏感 flaky：`TestArrivalRateSchedulesIterations`（internal/engine/arrival_test.go）、`TestKafkaAdaptersWithKfake`（internal/proto/kafka_adapters_test.go）、`TestHostRecordsTLSPhase`（internal/engine/timing_test.go） | high | 并发验证时全量门禁多次假红（空载复跑通过）；2026-11-27 UI 修复复跑复现 `scheduled = 44, want about 100`；同日每核面板交付时 `TestHostRecordsTLSPhase` 在 coverage 组偶发 `tls phase = 0`（隔离 `-count=5` 全绿，空载全量复跑通过） | 到达率调度注入时钟/手动 tick；kfake 消费改 eventually 断言；TLS phase 断言改为注入时钟或容忍零值；CI 门禁串行 + `-count=5` 稳定性 job |
| TD-021 | ~~前端 `html` 模板双重转义~~ | resolved | 2026-11-27 修复 14 处模板内多余 `escapeHTML`（scripts 5 / home 2 / host 4 / report 2 / run 1）：脚本编辑器改 `.value` 注入、校验文案与宿主展示按原文渲染；新增 jsdom 原文/保存往返断言，UI 四维 100% | 2026-11-27 [计划](completed/2026-11-27-fix-new-scenario-script.md) |
| TD-022 | 控制台报告页缺少阈值门禁展示（HTML 报告与 API 已有） | medium | 控制台看不到门禁 PASS/FAIL | `report-insights.js` 增加阈值卡片/表格，失败置顶 |
| TD-023 | 文档与实现漂移：README/PRODUCT_SENSE 称无 CSV/gRPC、v1.1-contract 要求 schema=1、api.md 列出未发布 warning 事件、acceptance 六类原因/体积记录（路由表已在 2026-11-27 修复） | medium | QUALITY_SCORE docs=A 不可信，误导维护者 | 按 [测试报告 §5.10](../reports/2026-11-27-full-test-report.md) 校对；`check-docs.mjs` 增加文档提到的 CLI/路由/字段存在性交叉检查 |
| TD-024 | `scripts/e2e.ps1` 不兼容 Windows PowerShell 5.1（EAP=Stop + 原生 stderr 重定向导致预期失败用例抛错） | low | 本地/CI 用 powershell.exe 时假失败；2026-12-04 品牌图标验证再次在预期阈值失败处复现 | 脚本检测/要求 PowerShell 7，或改用 Start-Process 捕获退出码；文档写明 |
| TD-025 | 容量 SLO 文案失真：仅失败率阈值时仍输出 “SLO P95 0 ms / p95 ≤ 0.0ms” | low | 报告结论易误读 | SLO 子句按实际阈值动态生成，无延迟 SLO 时省略 |
| TD-026 | 场景构建器客户端预检未覆盖 `defaults.timeout_ms` 等默认字段 | low | 客户端显示“预检通过”但服务端拒绝 | 补齐 defaults 级校验，复用服务端 limits |
| TD-027 | 每核 CPU 只有实时快照，无历史序列/报告回看 | low | 运行结束后只能看到报告里最后一帧 `per_core`；host 页峰值仅存在当前标签页 | 需要时在 hostmon 增加每核 ring 或后端聚合峰值，并给报告加每核汇总 |
| TD-028 | Docker 镜像构建与容器运行未纳入 CI/E2E | low | 镜像/compose 回归只能靠手工部署验证，基础镜像标签漂移不会提前暴露 | 增加 buildx 多架构构建 job + healthz 容器冒烟 |
| TD-029 | `ws_base_url` 仅支持单一 ws(s) origin；无场景 defaults、相对 WS path、WS 多目标加权 | low | 混合 HTTP+WS 可分别指定目标，但多 WS 目标需拆成多次运行；脚本级默认值需每次运行传参 | 按需求扩展 `defaults.ws_base_url`、相对 path 与加权 WS 目标 |
| TD-030 | ~~生成端 CPU 指标取自 `/cpu/classes/*`（仅 GC 时更新），1Hz 采样得到 0/1 交替，CPU 维度无法触发 generator_limited~~ | resolved | 改用 OS 进程计数器；`/cpu/classes/*` 仅保留 GC 占比 | 2026-11-30 [计划](completed/2026-11-30-generator-bottleneck.md) |
| TD-031 | ~~无 pprof，压测机 CPU 去向无法函数级归因~~ | resolved | 新增 `--pprof`（默认关闭、仅回环） | 2026-11-30 [计划](completed/2026-11-30-generator-bottleneck.md) |
| TD-032 | ~~错误热路径对每次失败取 collector 全局写锁并重复截断字符串~~ | resolved | 错误聚合改原子计数，消息与样本仅首次加锁 | 2026-11-30 [计划](completed/2026-11-30-generator-bottleneck.md) |
| TD-033 | 生成端退避只覆盖 `local_socket`（含 EMFILE） | low | 其他生成端资源失败（如 DNS 全超时）不触发退避，极端场景仍可能空转 | 观察 pprof/CPU 数据后再扩展分类 |
| TD-034 | 端口预算按 Linux TIME_WAIT=60s 估算，Windows/BSD 未单独建模 | low | Windows 上告警阈值偏严或偏松 | 按 `runtime.GOOS` 分别取 TIME_WAIT 常量 |
| TD-035 | ~~延迟/黑盒靶机复现只有手工命令，无脚本化回归~~ | resolved | `scripts/bottleneck-repro.sh`（blackhole/mockapi 两种靶机、抓 CPU/goroutine/mutex profile、自动摘要） | 2026-11-30 [计划](completed/2026-11-30-load-generator-capacity.md) |
| TD-036 | `mutex_wait_ms` 来源仍未定位：现场 13,334ms/s、即时失败风暴 100 万+ms/s，但可控端口风暴里为 0；已提供 `--pprof-contention`（1/5 锁采样 + 1ms 阻塞采样）用于归因 | medium | 高并发/失败风暴下锁等待极高，但未证明它消耗 CPU（profile 显示 CPU 在 connect 系统调用） | 用 `--pprof-contention` 在真实 5000 VU 运行中抓 mutex profile，确认是否为 transport dial 锁 |
| TD-037 | 端口耗尽风暴没有熔断：shed 只延迟 `local_socket` 迭代，无法阻止“端口表饱和后每次 connect 在内核扫描”的固有成本（实测约 20ms/次失败、约 7ms/次成功 connect） | medium | 极端 churn 下压测机仍会烧满 CPU；当前靠 sysctl 预防 + 10s 退避缓解 | 评估“连续 N 秒端口耗尽时暂停建连一个 drain 窗口”的熔断，必须显式上报 |
| TD-038 | `examples/benchmark.yaml` 无思考时间，目标瞬时失败时会以 VU 上限空转（实测 3000 VU → 16.8 万次/秒、14.8 核） | low | 示例场景做冒烟/容量基线时易把失败放大成 CPU 饱和 | 增加带 think-time 的容量基线场景，或在文档标注无思考时间场景的适用边界 |
| TD-039 | 四工具对比的矩阵/靶机分片脚本位于服务器 /opt/bench，未入仓 CI（报告脚本副本在 docs/reports/assets/three-way-fine） | low | 报告可复现但依赖手工环境；每次需重建 20 个靶机进程、Python venv、JMeter + WebSocket 插件 | 将 harness 纳入 scripts/bench 并增加 100/500 两档 smoke job |
| TD-040 | 压测机为笔记本 i7-12650H（PL1=45W），持续压测下 P 核 3.8→3.2 GHz，同一负载 QPS 漂移 ±20%；所有绝对 QPS 结论需带误差带 | medium | A/B 对比若不在同一功耗状态会得出错误结论（上一轮 173k vs 本轮 148k） | 固定“连续跑 2 跑取稳态”或记录 `/proc/cpuinfo` 频率作为运行元数据；长期改用固定频率服务器 |
| TD-041 | JMeter 用第三方插件（net.luminis.jmeter:jmeter-websocket-samplers 1.2.10）提供 WebSocket 采样器，且插件每线程只缓存 1 条 WS 连接 | low | JMeter 的每 VU 连接数（1）少于 crestload/Locust（3），低并发 CPU 对比会偏向 JMeter；官方 JMeter 无 WebSocket 采样器 | 若要严格对齐连接数，可用 JMeter 分布式/自定义 Java Sampler；报告中已显式标注该差异 |
| TD-042 | JMeter 10000 并发（20 JVM / 10000 平台线程）在 16 线程单机上无法按 45 s 计划收敛：实跑 105.7 s、仅 30% 样本落在预期窗口、采样器最大间隔 11.9 s | low | 10000 档 JMeter 数据不可直接横比；需要分布式 JMeter 才能测该量级 | 报告已标注为“不稳定”；如需该档结论，用多台 slave |
| TD-043 | 本地资源不足触发运行级退避，健康的复用连接也会暂停 | medium | WS 句柄上限 120 时成功 QPS 从 5,520 降到 0，解除上限后达稳态 90% 用时 4s | 若需要在资源耗尽时维持存量会话，按相同故障窗口验证仅对新拨号退避，比较恢复曲线与 CPU。见[基准](../benchmarks.md) |
| TD-044 | WS 成功路径中，reuse=false 的连接未进入 VU 缓存，也没有显式关闭 | medium | 2026-12-03 真实 echo 测试连续三次复现成功请求及 VU.Close 后连接仍未关闭；今晚 reuse=true 场景不匹配此触发条件 | 修复成功的非复用连接释放，并将诊断断言纳入回归，测量 FD 水位；见[有线诊断](../reports/2026-12-03-wired-code-diagnosis.md)。 |
| TD-045 | ~~结束运行时的部分秒被计入最近十个完整秒的 current 均值~~ | resolved | 两轮 LAN 预检的报告收尾均有两个 t=30 样本，128 VU 的 current QPS 比最近十个完整秒低 8.7%；晚场 10,000 VU 轮 current 8,072 vs 完整秒复算 10,348（−22%），见[晚场报告](../reports/2026-12-01-four-tool-10k-campaign.md) | 2026-12-01 修复：新增 `TickFinal` 与 `SeriesPoint.Partial`，current 只平均完整桶；回归用例覆盖部分秒与正常结束。见[计划](../exec-plans/completed/2026-12-01-fix-cancelled-tx-and-current-rate.md)。 |
| TD-046 | ~~父上下文取消时，显式 YAML 事务可在唯一 WS 步骤未完成的情况下被记为成功~~ | resolved | 单 VU 定向复现中请求总数 0、事务成功数 1；晚场正式轮 ws-echo/ws-fixed 成功事务合计比端点请求多 1,835 笔，见[晚场报告](../reports/2026-12-01-four-tool-10k-campaign.md) | 2026-12-01 修复：`EndTransaction` 在父上下文取消时不落账（仍清空打开事务）；回归用例覆盖取消、正常完成、无事务三种情况。见[计划](../exec-plans/completed/2026-12-01-fix-cancelled-tx-and-current-rate.md)。 |
| TD-047 | 显式事务最后一步已完成并记录请求，随后取消会使 EndTransaction 漏计事务 | medium | 单步 YAML WS 定向对照：在请求落账后、事务落账前取消，0e4f1f1 的请求/事务为 1/1，当前为 1/0 | 修订取消处理时区分步骤中断与步骤完成后取消，同时断言两种时序的事务总数、分组与 raw 记录。 |
| TD-048 | TickFinal 将整秒尾桶也标记为 partial | medium | 若最后的定时 Tick 未获调度，两个完整秒分别记录 10 和 2 个成功请求，最终 current 为 10，预期为 6 | 按实际覆盖区间识别收尾桶，覆盖定时 Tick 与引擎完成同时就绪的边界，并保留不足一秒的对照用例。 |
| TD-049 | 晚场报告将 current 偏差 −22% 归于一个部分秒，所列数值无法从同一窗口算出 | low | 9 个点均值为 10,348 时，再加入一个非负点，10 点均值至少为 9,313.2；报告给出 8,072 | 从晚场原始 report.json 列出旧/新算法各自选取的点，同时校验 qps 与 qps_success 字段，再更新报告、计划与 TD-045 的影响说明。 |
| TD-050 | ~~runLoop 在健康采样之后仍用 ticker 的旧时间戳关闭指标桶~~ | resolved | 注入 150ms 健康采样延迟后，三次 Tick 的时间戳滞后 150–151ms，计数区间与 dt 不对齐，可放大逐秒波动 | 2026-12-03 修复：runLoop 与 selftest 在健康采样之后取区间关闭时刻再调用 Tick/TickFinal；回归用例注入单次 150ms 慢采样，断言时间戳滞后 ≤30ms。见[计划](../exec-plans/completed/2026-12-03-qps-jitter-fixes.md)。 |
| TD-051 | ~~`--out jsonl/csv` 的 raw 采样未接线：`control.Deps.Raw` 从未传给 `engine.Config`~~ | resolved | 实际运行输出 0 字节文件；对应测试断言 `len(strings.Split("", "\n")) == 0` 恒为假，功能坏了仍绿灯 | 2026-12-03 修复：`Manager.Start` 传递 Raw；cmd 用例改为断言至少一行可解析的 `engine.RawSample`，control 用例断言 sink 收到样本。见[计划](../exec-plans/completed/2026-12-03-qps-jitter-fixes.md)。 |
| TD-053 | `/runs` 的 total 按 run 目录数统计：无权限/损坏的 run 目录计入 total，但构建摘要时被跳过 | low | 历史页可能出现“共 87 条 / 第 1–15 条”但某页行数不足或为空页；2026-12-04 部署前有 45 个 root:600 目录，修正属主后恢复 | 在 ListRuns 统计时跳过不可读 meta（需要全量扫描）或建立 run 索引；下次出现空页/总数不一致时触发 |
| TD-052 | ~~报告/实时业务图仍绘制 `TickFinal` 的 partial 桶~~ | resolved | 每次运行结束处固定出现一个掉到近 0 的 QPS 点（实测末桶 37 vs 前一秒 5,879），易被误读为抖动 | 2026-12-03 修复：`runBusinessRows` 过滤 `partial === true`；UI 用例覆盖仅剩 partial 桶的边界。见[计划](../exec-plans/completed/2026-12-03-qps-jitter-fixes.md)。 |
