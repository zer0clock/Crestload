// Shared chart cards for the live dashboard and the report page.

import { html } from '../format.js';
import { fmtClock, fmtInt, fmtMs, fmtNum, fmtPct } from '../format.js';
import { CHART_COLORS, createChart } from '../charts.js';

export const RUN_CHART_SPECS = [
  {
    id: 'throughput',
    title: '吞吐趋势',
    hint: '每秒 QPS / TPS（含成功量）',
    height: 200,
    area: false,
    series: [
      { key: 'qps', label: 'QPS', color: CHART_COLORS[0] },
      { key: 'qps_success', label: '成功 QPS', color: CHART_COLORS[1] },
      { key: 'tps', label: 'TPS', color: CHART_COLORS[2] },
      { key: 'tps_success', label: '成功 TPS', color: CHART_COLORS[3] },
    ],
    yFormat: (value) => fmtNum(value, 1),
  },
  {
    id: 'latency',
    title: '延迟 P95',
    hint: '请求 / 事务 P95 延迟',
    height: 200,
    area: false,
    series: [
      { key: 'p95_request_ms', label: '请求 P95', color: CHART_COLORS[0] },
      { key: 'p95_transaction_ms', label: '事务 P95', color: CHART_COLORS[4] },
    ],
    yFormat: (value) => fmtMs(value),
  },
  {
    id: 'errors',
    title: '每秒错误',
    hint: '目标端 / 生成端错误计数',
    height: 180,
    area: false,
    series: [
      { key: 'target_errors', label: '目标端错误', color: CHART_COLORS[3] },
      { key: 'generator_errors', label: '生成端错误', color: CHART_COLORS[4] },
    ],
    yFormat: (value) => fmtInt(value),
  },
  {
    id: 'users',
    title: '虚拟用户',
    hint: '已生成 / 活跃 VU 数量',
    height: 180,
    area: true,
    series: [{ key: 'users', label: '活跃 VU', color: CHART_COLORS[1] }],
    yFormat: (value) => fmtInt(value),
  },
  {
    id: 'cpu',
    title: '生成端负载',
    hint: 'CPU 占用与 GC CPU 占比',
    height: 200,
    area: false,
    series: [
      { key: 'cpu', label: 'CPU', color: CHART_COLORS[2] },
      { key: 'gc_cpu', label: 'GC CPU', color: CHART_COLORS[5] },
    ],
    yFormat: (value) => fmtPct(value, 1),
    yMin: 0,
    yMax: 1,
  },
];

/** Convert Snapshot.series (SeriesPoint[]) to chart rows. */
export function seriesToRows(series) {
  const points = Array.isArray(series) ? series : [];
  return points
    .filter((point) => point && typeof point.t === 'number' && Number.isFinite(point.t))
    .slice()
    .sort((a, b) => a.t - b.t)
    .map((point) => ({ t: point.t, values: point }));
}

/**
 * Render the five standard chart cards into a container.
 * Returns { update(series), destroy() }.
 */
export function mountRunCharts(container) {
  container.innerHTML = String(html`
    ${RUN_CHART_SPECS.map(
      (spec) => html`
        <section class="chart-card" data-chart="${spec.id}">
          <header class="chart-card-head">
            <h3>${spec.title}</h3>
            ${spec.hint ? html`<span class="chart-hint">${spec.hint}</span>` : ''}
          </header>
          <div class="chart-mount" data-chart-mount="${spec.id}"></div>
        </section>`,
    )}`);

  const charts = new Map();
  for (const spec of RUN_CHART_SPECS) {
    const mountEl = container.querySelector('[data-chart-mount="' + spec.id + '"]');
    if (!mountEl) continue;
    const chart = createChart(mountEl, {
      title: spec.title,
      height: spec.height,
      series: spec.series.map((item) => Object.assign({}, item)),
      yFormat: spec.yFormat,
      xFormat: (t) => fmtClock(t),
      yMin: spec.yMin,
      yMax: spec.yMax,
      area: spec.area,
      emptyText: '等待数据…',
    });
    charts.set(spec.id, chart);
  }

  return {
    update(series) {
      const rows = seriesToRows(series);
      for (const chart of charts.values()) chart.setData(rows);
    },
    destroy() {
      for (const chart of charts.values()) chart.destroy();
      charts.clear();
    },
  };
}
