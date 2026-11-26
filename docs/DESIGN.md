# 设计系统

Web UI 是 Mission Control 风格的可观测性控制台。实现入口：web/static/app.css、index.html、
js/chart.js、js/icons.js、js/theme.js。

## 原则

- 信息层级：结论指标 -> 趋势图 -> 明细表；一屏一个主任务。
- 深色默认、浅色可选；同一语义在两种主题下保持可读。
- 卡片是容器，不是装饰；少阴影、少发光、细边框。
- 数字是第一公民：tabular-nums、单位紧随、比较值给出参照。
- 颜色不单独承载状态：图标/文案/形状同时表达 ok/warn/critical。

## Tokens

| Token | 深色 | 浅色 | 用途 |
|---|---|---|---|
| --bg | #070B12 | #F5F7FA | 页面背景 |
| --surface | #0F1722 | #FFFFFF | 卡片 |
| --surface-2 | #15202E | #F8FAFC | 次级表面 |
| --border | rgba(148,163,184,.14) | #E2E8F0 | 分隔 |
| --text | #E6EFF7 | #0F172A | 正文 |
| --muted | #8FA3B8 | #64748B | 次要信息 |
| --accent | #2DD4BF | #0F766E | 主操作/主线 |
| --ok / --warn / --danger | #34D399 / #FBBF24 / #FB7185 | 对应深色 | 状态 |

圆角：卡片 14px、控件 10px、胶囊 999px。字体只使用系统栈，不加载外部字体。

## 组件

- sidebar：品牌、概览、脚本、压测机、历史、版本、主题切换。
- topbar：面包屑、活动运行胶囊、连接状态。
- metric card：标题、主值、单位、辅助比较、可选 sparkline。
- chart card：标题、单位、当前值、legend、空/加载/错误态。
- tabs：运行明细表；sticky 表头。
- 状态：skeleton、empty、error、toast、confirm dialog。
- 图表：ECharts line/area/gauge；实时更新关闭动画；页面隐藏暂停。

## 响应式与无障碍

- 1440/1024/390 无横向滚动；窄屏 sidebar 变 drawer。
- 所有交互可键盘操作；图表有 aria-label 与数值摘要。
- prefers-reduced-motion 下关闭过渡动画。
- 不使用颜色作为唯一状态信息。
