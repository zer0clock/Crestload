// Pure view models + markup for the report page's insight cards and advanced tables.
// Keeping the view models DOM-free makes the formatting rules unit-testable.

import { html } from './dom.js';
import { fmtInt, fmtMs, fmtNum, fmtPct } from './format.js';

/** Build the extra KPI cards shown next to the core KPIs. */
export function insightCards(report) {
  const data = report || {};
  const cards = [];
  const validity = data.validity;
  if (validity && typeof validity === 'object') {
    const reasons = Array.isArray(validity.reasons) ? validity.reasons.filter(Boolean) : [];
    const ok = validity.ok !== false;
    cards.push({
      key: 'validity',
      label: '结果有效性',
      value: ok ? '可用于容量结论' : '结论受限',
      sub: reasons.length > 0 ? reasons[0] : ok ? '未发现生成端限制' : '',
      tone: ok ? 'ok' : 'warn',
    });
  }
  const steady = data.steady;
  if (steady && Number(steady.points) > 0) {
    cards.push({
      key: 'steady',
      label: '稳态 QPS',
      value: fmtNum(steady.qps, 1),
      unit: 'req/s',
      sub: 'P95 ' + fmtMs(steady.p95_request_ms) + ' · 自 ' + fmtInt(steady.from_seconds) + 's 起 ' + fmtInt(steady.points) + ' 点',
      tone: (Number(steady.target_errors) || 0) > 0 ? 'warn' : 'ok',
    });
  }
  const capacity = data.capacity;
  if (capacity && Number(capacity.qps) > 0) {
    cards.push({
      key: 'capacity',
      label: '容量估算',
      value: fmtNum(capacity.qps, 1),
      unit: 'req/s',
      sub: '并发 ' + fmtInt(capacity.users) + ' · 持续 ' + fmtInt(capacity.sustained_seconds) + 's · SLO P95 ' + fmtMs(capacity.slo && capacity.slo.p95_ms),
      tone: 'ok',
    });
  } else if (capacity && capacity.reason) {
    cards.push({
      key: 'capacity',
      label: '容量估算',
      value: '未达标',
      sub: capacity.reason,
      tone: 'muted',
    });
  }
  const target = data.target_metrics;
  if (target && Array.isArray(target.summary) && target.summary.length > 0) {
    cards.push({
      key: 'target',
      label: '目标侧指标',
      value: String(target.summary.length) + ' 项',
      sub: '采样 ' + fmtInt((target.samples || []).length) + ' 次' + ((Number(target.errors) || 0) > 0 ? ' · ' + fmtInt(target.errors) + ' 次失败' : ''),
      tone: (Number(target.errors) || 0) > 0 ? 'warn' : 'ok',
    });
  }
  return cards;
}

/** Rows for the status-code distribution table. */
export function statusCodeRows(report) {
  const items = report && Array.isArray(report.status_codes) ? report.status_codes : [];
  return items
    .map((item) => ({ code: Number(item.code) || 0, count: Number(item.count) || 0 }))
    .sort((a, b) => a.code - b.code);
}

/** Rows for the metric-group table. */
export function groupRows(report) {
  const items = report && Array.isArray(report.groups) ? report.groups : [];
  return items.map((item) => ({
    name: String(item.name || ''),
    requests: Number(item.requests) || 0,
    qps: Number(item.qps) || 0,
    p95: Number(item.p95_ms) || 0,
    failureRate: Number(item.failure_rate) || 0,
    transactions: Number(item.transactions) || 0,
    tps: Number(item.tps) || 0,
  }));
}

/** Rows for the target-side Prometheus summary table. */
export function targetMetricRows(report) {
  const target = report && report.target_metrics;
  const summary = target && Array.isArray(target.summary) ? target.summary : [];
  return summary.map((stat) => ({
    name: String(stat.name || ''),
    min: Number(stat.min) || 0,
    mean: Number(stat.mean) || 0,
    max: Number(stat.max) || 0,
    last: Number(stat.last) || 0,
    samples: Number(stat.samples) || 0,
  }));
}

/** Render the insight KPI cards markup (empty string when no cards). */
export function renderInsightCards(report) {
  const cards = insightCards(report);
  if (cards.length === 0) return '';
  return html`
    <div class="kpi-grid report-insight-grid" id="report-insights">
      ${cards.map(
        (card) => html`
          <article class="kpi-card kpi-tone-${card.tone}">
            <div class="kpi-label"><span>${card.label}</span></div>
            <div class="kpi-value"><span>${card.value}</span>${card.unit ? html`<span class="kpi-unit">${card.unit}</span>` : ''}</div>
            <div class="kpi-sub">${card.sub || ''}</div>
          </article>`,
      )}
    </div>`;
}

/** Render the advanced tables markup (empty string when no data). */
export function renderAdvancedTables(report) {
  const statuses = statusCodeRows(report);
  const groups = groupRows(report);
  const targets = targetMetricRows(report);
  if (statuses.length === 0 && groups.length === 0 && targets.length === 0) return '';
  const sections = [];
  if (groups.length > 0) {
    sections.push(html`
      <section class="card advanced-card">
        <header class="card-head"><div><h2>指标分组</h2><span class="card-head-hint">按 scenario group 聚合</span></div></header>
        <table class="data-table">
          <thead><tr><th>分组</th><th>请求</th><th>QPS</th><th>P95</th><th>失败率</th><th>事务</th><th>TPS</th></tr></thead>
          <tbody>
            ${groups.map(
              (row) => html`
              <tr>
                <td>${row.name}</td>
                <td class="num">${fmtInt(row.requests)}</td>
                <td class="num">${fmtNum(row.qps, 1)}</td>
                <td class="num">${fmtMs(row.p95)}</td>
                <td class="num">${fmtPct(row.failureRate)}</td>
                <td class="num">${fmtInt(row.transactions)}</td>
                <td class="num">${fmtNum(row.tps, 1)}</td>
              </tr>`,
            )}
          </tbody>
        </table>
      </section>`);
  }
  if (statuses.length > 0) {
    const total = statuses.reduce((sum, row) => sum + row.count, 0);
    sections.push(html`
      <section class="card advanced-card">
        <header class="card-head"><div><h2>状态码分布</h2><span class="card-head-hint">全部响应</span></div></header>
        <table class="data-table">
          <thead><tr><th>状态码</th><th>次数</th><th>占比</th></tr></thead>
          <tbody>
            ${statuses.map(
              (row) => html`
              <tr>
                <td>${row.code}</td>
                <td class="num">${fmtInt(row.count)}</td>
                <td class="num">${total > 0 ? (row.count / total * 100).toFixed(2) + '%' : '—'}</td>
              </tr>`,
            )}
          </tbody>
        </table>
      </section>`);
  }
  if (targets.length > 0) {
    sections.push(html`
      <section class="card advanced-card">
        <header class="card-head"><div><h2>目标侧指标</h2><span class="card-head-hint">Prometheus 采样</span></div></header>
        <table class="data-table">
          <thead><tr><th>指标</th><th>min</th><th>mean</th><th>max</th><th>last</th><th>samples</th></tr></thead>
          <tbody>
            ${targets.map(
              (row) => html`
              <tr>
                <td>${row.name}</td>
                <td class="num">${fmtNum(row.min, 2)}</td>
                <td class="num">${fmtNum(row.mean, 2)}</td>
                <td class="num">${fmtNum(row.max, 2)}</td>
                <td class="num">${fmtNum(row.last, 2)}</td>
                <td class="num">${fmtInt(row.samples)}</td>
              </tr>`,
            )}
          </tbody>
        </table>
      </section>`);
  }
  return html`${sections}`;
}
