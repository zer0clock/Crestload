# 前端架构

## 约束

- 展示名统一为 Crestload；主题持久化键为 `crestload.theme`，调试入口为 `window.__crestload`。

- 零构建：原生 HTML/CSS/ES modules，go:embed 进单二进制；无 CDN、无外部字体、无运行时构建。
- 图表：ECharts 6.1.0 本地 vendor（web/static/vendor/echarts）；JS 只使用 window.echarts。
- 目标浏览器：现代 Chrome/Edge/Firefox/Safari。

## 文件

- index.html：shell、sidebar、topbar、主题初始化、ECharts 加载。
- app.css：设计令牌、深/浅主题、布局、组件、响应式。
- js/app.js：router、shell 状态、主题、活动运行轮询、连接探测。
- js/router.js：hash 路由；js/pages/* 页面模块。
- js/api.js：REST 封装；js/live.js：RunLive/HostLive SSE + 轮询降级 + 回填。
- js/chart.js：ECharts 封装（LineChart/GaugeChart/ChartGroup，ResizeObserver，dispose）。
- js/chart-data.js：SystemPoint -> 图表数据、断线回填合并。
- js/compare-model.js：历史对比的纯指标差异模型（QPS/TPS/失败率/P95/P99，改善/回归方向）。
- js/pages/compare.js：#/compare/:a/:b 对比页（指标表、汇总徽章、交换方向）。
- js/report-insights.js：报告页洞察卡片与高级表格（有效性/稳态/容量/目标指标/状态码/分组）的纯视图模型与渲染。
- js/config-form.js：运行配置表单解析（阈值、负载模型、headers/variables）与 payload 构建。
- js/scenario-model.js：场景 v2 模型、导入/导出、引用维护；js/scenario-validate.js：客户端校验。
- js/pages/scenario.js：图形化构建器（事务/接口/连接/场景设置、校验、导入导出、HTML5 拖拽编排）。
- js/format.js：数值/字节/时间格式化；js/dom.js：转义与 DOM 工具（含文件下载）。

## 路由与数据流

| 路由 | 数据 |
|---|---|
| #/ | GET /host?window=60 每 3s；脚本/运行列表 |
| #/scenario | 场景列表；#/scenario/new 新建；#/scenario/{id} 图形化构建器：事务/接口/连接/设置；接口可拖拽入事务、步骤可拖拽排序 |
| #/scripts | 脚本列表；#/scripts/new 新建；#/scripts/{id} 源码编辑器；/scripts CRUD、/scripts/validate；脚本导出/导入 |
| #/runs/{id} | GET /runs/{id}?series=600；SSE snapshot + point；停止/中止 |
| #/host | GET /host?window=900；SSE /host/stream；1m/5m/15m；每核 CPU 面板（峰值自打开页面，1 秒刷新） |
| #/history | /runs?limit=&offset=&status=&q= 服务端分页/筛选（默认 15 条，可选 30/50/100 或自定义 1–200）；全选当前页、跨页选择、对比/批量删除/批量导出 |
| #/report/{id} | /runs/{id}/report；旧报告无 system 显示提示 |

## 实时图表规则

- 运行页 point 每秒 append；断线指数退避，重连后 GET series 回填；EventSource 不可用时 2s 轮询。
- 图表数据上限 900 点，按 t 去重排序；页面隐藏暂停重绘。
- 主题切换 dispose + 重建 ECharts；页面卸载时 destroy。

## 测试与覆盖率

- Node 单元测试在 web/test/，jsdom + c8；运行：
  ~~~powershell
  pnpm install --frozen-lockfile
  node web/test/check-coverage.mjs
  ~~~
- 门禁：26 个 web/static/js 文件 lines/branches/functions/statements 全部 100%，
  例外为空；结果同时由 node scripts/harness/check-all.mjs 的 ui 检查执行。
- 浏览器 E2E 验证：首页 2 图、运行页 9 图、压测机页 10 图、报告页 9 图，canvas 非空、
  无 console error、1024/390 无横向溢出；构建器页面 1024/390 无横向溢出。
