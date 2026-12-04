# v1.1 Web UI 设计说明

本文件是前端实现约束，配合 docs/v1.1-contract.md 使用。

## 目标

把当前“顶部导航+卡片堆叠”的后台重做成可观测性控制台。首页、运行页、压测机页、报告页必须有实时折线图；支持深/浅主题；全部资源本地内嵌，无构建步骤、无 CDN、无外部字体。

## 技术约束

- 原生 HTML + CSS + ES Modules，零构建。
- 图表：本地 vendor ECharts 6.1.0（web/static/vendor/echarts/echarts.min.js，由 lead 放置；代码使用 window.echarts）。不要引入 CDN 或其他图表库。
- 图标：js/icons.js 内联 SVG；不要外部图标字体。
- 品牌标记与浏览器 favicon 共用本地 `web/static/images/crestload-icon.png`（Crestload 峰形透明 PNG），随 Go embed 分发；侧栏固定 30×30px，装饰图片使用空 alt，首页链接保留可访问名称。
- 字体：system-ui / Microsoft YaHei / PingFang 等系统栈。
- 不修改 Go 文件、go.mod、docs（截图除外）。
- 旧 API 客户端可重构，但接口路径保持。
- 目标浏览器：现代 Chrome/Edge/Firefox/Safari。

## 视觉方向

“Mission Control / 可观测性控制台”：

- 左侧固定 sidebar：品牌、概览、脚本、压测机、历史；底部版本 + 主题切换。
- 顶栏：面包屑、活动运行胶囊、连接状态、主题/刷新。
- 内容区最大 1600px；按“结论指标 → 趋势图 → 明细表”分层。
- 深色默认：石墨黑背景、轻边框、青绿主色、琥珀/珊瑚告警；浅色为纸白+墨蓝。
- 卡片轻表面、细分割线、较大留白；不要每张卡都加阴影/发光边框。
- 图表：ECharts line/area/gauge；统一网格、tooltip、legend、单位、时间轴；实时更新关闭动画。

设计令牌（CSS 变量）：

| Token | 深色 | 浅色 |
|---|---|---|
| --bg | #070B12 | #F5F7FA |
| --surface | #0F1722 | #FFFFFF |
| --surface-2 | #15202E | #F8FAFC |
| --border | rgba(148,163,184,.14) | #E2E8F0 |
| --text | #E6EFF7 | #0F172A |
| --muted | #8FA3B8 | #64748B |
| --accent | #2DD4BF | #0F766E |
| --accent-2 | #60A5FA | #2563EB |
| --ok | #34D399 | #059669 |
| --warn | #FBBF24 | #B45309 |
| --danger | #FB7185 | #DC2626 |

圆角 14/10px，控件高度 36px，正文 13–14px，数字用 tabular-nums。

## 路由与页面

| 路由 | 内容 |
|---|---|
| #/ | 概览：新建压测（脚本/base_url/ws_base_url/users/spawn/duration/高级 HTTP/variables/seed）；压测机实时迷你图（CPU/内存）与数值卡；最近运行列表 |
| #/scenario | 场景：列表/新建/导入；构建器含事务、接口、连接、场景设置、校验与 JSON 预览；接口组件可拖拽入事务，步骤可拖拽排序 |
| #/scripts | 脚本：左侧列表 + 右侧编辑器（行号、上传、校验错误行号、示例、删除、保存、导出） |
| #/runs/{id} | 运行看板：KPI 条（QPS/TPS/失败率/P95/VU）；业务图（吞吐、延迟、错误、VU）；压测机资源图（CPU、内存、磁盘 IO、网络 IO）+ 磁盘 gauge；明细 tabs（请求/事务/错误/健康） |
| #/host | 压测机：hostname/OS/CPU 型号/核心/内存/uptime/健康；CPU/内存/数据盘 gauge；每核 CPU 面板（使用率/峰值/饱和核心）；CPU/内存/磁盘吞吐/IOPS/网络/进程 heap/goroutine 折线图；磁盘与网卡表；1m/5m/15m |
| #/history | 历史：摘要、服务端状态/搜索筛选、分页（默认 15，30/50/100/自定义）、全选当前页、跨页选择、对比/批量删除/批量导出、状态/质量、报告入口、导出/删除 |
| #/report/{id} | 报告：业务汇总/图表 + 压测机系统曲线/汇总；旧报告无 system 显示提示 |

## 数据流

- Run 页：初始 GET /api/v1/runs/{id}?series=600；SSE snapshot 更新卡片/表格；SSE point 每秒 append 折线图；断线指数退避 + GET 回填；EventSource 不可用时 2s 轮询。
- Host 页：GET /api/v1/host?window=900 初始化；SSE /host/stream 每秒更新；断线回填；1m/5m/15m 只裁剪展示。
- 首页：GET /host?window=60 每 3s 更新迷你图/卡。
- 图表数据上限 900 点；按 t 去重排序；页面隐藏暂停更新。
- 旧数据缺失字段全部判空，显示 “N/A/旧版本无数据”。

## 图表清单

- 首页：CPU、内存迷你面积图（60s）。
- 运行页：QPS/TPS；请求/事务延迟（P50/P95/P99）；错误（target/generator）；VU；系统 CPU；内存使用率；磁盘读/写 MB/s；网络收/发 MB/s。
- 压测机页：CPU、内存、磁盘吞吐、磁盘 IOPS、网络吞吐、进程 heap/goroutine；CPU/内存/数据盘 gauge。
- 报告页：同运行页（静态）。
- 单位：百分比 0–100% 展示（数据是 0..1），内存 GB/MB，IO MB/s，时间 mm:ss / HH:mm:ss。

## 交互与状态

- 主题切换 localStorage；切换后重建 ECharts 实例。
- 加载 skeleton；空状态；错误 toast；404 路由。
- 活动运行胶囊顶栏常驻，点击进入运行页。
- 停止/中止二次确认。
- 表单校验：users/spawn/duration 前端校验 + 后端错误显示。
- 响应式：1440/1024/390 无横向溢出；sidebar 在窄屏折叠为 drawer。
- 无障碍：图表 aria-label + 数值摘要；键盘可操作；颜色不是唯一状态信息。
- 不显示未转义的用户内容；沿用现有 escapeHTML 规范。

## 验收

- 所有 JS 文件 node --check 通过。
- 使用临时 mock API + 本地静态服务器（或 headless Chrome/CDP）验证：首页图表、host 页图表、运行页 SSE/图表、主题切换、1024/390 布局。
- 视觉截图（深/浅）早期保存在 `docs/screenshots/`；早期证据已移除，当前截图见 README 与 `docs/screenshots/2026-12-04-server/`。
- 不修改 Go 文件、go.mod、docs 以外的文件。
