// Shared pure HTML renderers for badges and data tables. Every value coming
// from the API is interpolated through the escaping html template.

import { html } from './format.js';
import {
  calcFailureRate,
  fmtBytes,
  fmtDateTime,
  fmtHealth,
  fmtInt,
  fmtMB,
  fmtMs,
  fmtPct,
  fmtPctShort,
  fmtRate,
  fmtScriptType,
  fmtShortHash,
  fmtSide,
  fmtStatus,
  fmtText,
  healthTone,
  statusTone,
} from './format.js';

export function statusBadge(status) {
  return html`<span class="badge badge-${statusTone(status)}"><span class="badge-dot" aria-hidden="true"></span>${fmtStatus(status)}</span>`;
}

export function healthBadge(state) {
  return html`<span class="badge badge-${healthTone(state)}"><span class="badge-dot" aria-hidden="true"></span>${fmtHealth(state)}</span>`;
}

export function typeBadge(type) {
  const tone = type === 'starlark' ? 'info' : 'muted';
  return html`<span class="badge badge-${tone}">${fmtScriptType(type)}</span>`;
}

export function qualityBadge(item) {
  if (!item) return html`<span class="badge badge-muted">未知</span>`;
  const quality = item.quality || item;
  const state = quality.health_state;
  const limited = quality.generator_limited;
  return html`
    <span class="badge badge-${healthTone(state)}">${fmtHealth(state)}</span>
    ${limited ? html`<span class="badge badge-warn" title="生成端资源受限，结果可能低估目标容量">生成端受限</span>` : ''}`;
}

export function emptyInline(message) {
  return html`<div class="empty-inline">${message}</div>`;
}

export function monoCell(value) {
  return html`<span class="mono">${fmtText(value)}</span>`;
}

/** Per-request statistics table. */
export function renderRequestsTable(requests) {
  const rows = Array.isArray(requests) ? requests : [];
  if (rows.length === 0) return emptyInline('暂无请求统计');
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>请求</th>
            <th class="num">总数</th>
            <th class="num">成功</th>
            <th class="num">目标错误</th>
            <th class="num">生成端错误</th>
            <th class="num">失败率</th>
            <th class="num">QPS</th>
            <th class="num">成功 QPS</th>
            <th class="num">P50</th>
            <th class="num">P95</th>
            <th class="num">P99</th>
            <th class="num">最大</th>
            <th class="num">流量（入 / 出）</th>
          </tr>
        </thead>
        <tbody>
          ${rows.map(
            (row) => html`
              <tr>
                <td class="name-cell">${monoCell(row.name)}</td>
                <td class="num">${fmtInt(row.total)}</td>
                <td class="num">${fmtInt(row.success)}</td>
                <td class="num">${fmtInt(row.target_errors)}</td>
                <td class="num">${fmtInt(row.generator_errors)}</td>
                <td class="num">${fmtPct(calcFailureRate(row))}</td>
                <td class="num">${fmtRate(row.qps)}</td>
                <td class="num">${fmtRate(row.qps_success)}</td>
                <td class="num">${fmtMs(row.p50_ms)}</td>
                <td class="num">${fmtMs(row.p95_ms)}</td>
                <td class="num">${fmtMs(row.p99_ms)}</td>
                <td class="num">${fmtMs(row.max_ms)}</td>
                <td class="num">${fmtBytes(row.bytes_in)} / ${fmtBytes(row.bytes_out)}</td>
              </tr>`,
          )}
        </tbody>
      </table>
    </div>`;
}

/** Per-transaction statistics table. */
export function renderTransactionsTable(transactions) {
  const rows = Array.isArray(transactions) ? transactions : [];
  if (rows.length === 0) return emptyInline('暂无事务统计');
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>事务</th>
            <th class="num">总数</th>
            <th class="num">成功</th>
            <th class="num">目标错误</th>
            <th class="num">生成端错误</th>
            <th class="num">失败率</th>
            <th class="num">TPS</th>
            <th class="num">成功 TPS</th>
            <th class="num">P50</th>
            <th class="num">P95</th>
            <th class="num">P99</th>
            <th class="num">最大</th>
          </tr>
        </thead>
        <tbody>
          ${rows.map(
            (row) => html`
              <tr>
                <td class="name-cell">${monoCell(row.name)}</td>
                <td class="num">${fmtInt(row.total)}</td>
                <td class="num">${fmtInt(row.success)}</td>
                <td class="num">${fmtInt(row.target_errors)}</td>
                <td class="num">${fmtInt(row.generator_errors)}</td>
                <td class="num">${fmtPct(calcFailureRate(row))}</td>
                <td class="num">${fmtRate(row.tps)}</td>
                <td class="num">${fmtRate(row.tps_success)}</td>
                <td class="num">${fmtMs(row.p50_ms)}</td>
                <td class="num">${fmtMs(row.p95_ms)}</td>
                <td class="num">${fmtMs(row.p99_ms)}</td>
                <td class="num">${fmtMs(row.max_ms)}</td>
              </tr>`,
          )}
        </tbody>
      </table>
    </div>`;
}

/** Aggregated errors table. */
export function renderErrorsTable(errors) {
  const rows = Array.isArray(errors) ? errors : [];
  if (rows.length === 0) return emptyInline('没有记录到错误');
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>类别</th>
            <th>侧</th>
            <th class="num">次数</th>
            <th>首次</th>
            <th>最近</th>
            <th>消息</th>
            <th>示例</th>
          </tr>
        </thead>
        <tbody>
          ${rows.map(
            (row) => html`
              <tr>
                <td>${monoCell(row.class)}</td>
                <td>${fmtSide(row.side)}</td>
                <td class="num">${fmtInt(row.count)}</td>
                <td class="nowrap">${fmtDateTime(row.first_seen)}</td>
                <td class="nowrap">${fmtDateTime(row.last_seen)}</td>
                <td class="error-message">${fmtText(row.message)}</td>
                <td>
                  ${
                    row.sample
                      ? html`<details class="sample-details"><summary>查看</summary><pre class="code-inline">${row.sample}</pre></details>`
                      : html`<span class="muted">—</span>`
                  }
                </td>
              </tr>`,
          )}
        </tbody>
      </table>
    </div>`;
}

/** Generator + host health tab for a run. */
export function renderHealthTab(snapshot) {
  const generator = (snapshot && snapshot.generator) || {};
  const system = generator.system || null;
  const quality = (snapshot && snapshot.quality) || {};
  const events = Array.isArray(generator.events) ? generator.events : [];
  const notes = Array.isArray(quality.notes) ? quality.notes : [];
  const warnings = system && Array.isArray(system.warnings) ? system.warnings : [];

  return html`
    <div class="health-grid">
      <section class="health-block">
        <h3>生成端健康</h3>
        <dl class="kv-list">
          <div class="kv-row"><dt>状态</dt><dd>${healthBadge(generator.state)}</dd></div>
          <div class="kv-row"><dt>进程 CPU</dt><dd class="mono">${fmtPctShort(generator.cpu)}</dd></div>
          <div class="kv-row"><dt>GC CPU</dt><dd class="mono">${fmtPctShort(generator.gc_cpu)}</dd></div>
          <div class="kv-row"><dt>调度 P99</dt><dd class="mono">${fmtMs(generator.sched_p99_ms)}</dd></div>
          <div class="kv-row"><dt>Goroutine</dt><dd class="mono">${fmtInt(generator.goroutines)}</dd></div>
          <div class="kv-row"><dt>Heap</dt><dd class="mono">${fmtMB(generator.heap_mb)}</dd></div>
          <div class="kv-row"><dt>RSS</dt><dd class="mono">${fmtMB(generator.rss_mb)}</dd></div>
        </dl>
      </section>
      <section class="health-block">
        <h3>压测机健康</h3>
        ${
          system
            ? html`
              <dl class="kv-list">
                <div class="kv-row"><dt>状态</dt><dd>${healthBadge(system.health)}</dd></div>
                <div class="kv-row"><dt>CPU</dt><dd class="mono">${fmtPctShort(system.cpu && system.cpu.total)}</dd></div>
                <div class="kv-row"><dt>内存</dt><dd class="mono">${fmtPctShort(system.memory && system.memory.used_percent)}</dd></div>
                <div class="kv-row"><dt>数据盘</dt><dd class="mono">${fmtPctShort(system.data_disk && system.data_disk.used_percent)}</dd></div>
                <div class="kv-row"><dt>进程 RSS</dt><dd class="mono">${fmtMB(system.process && system.process.rss_mb)}</dd></div>
                <div class="kv-row"><dt>进程 Heap</dt><dd class="mono">${fmtMB(system.process && system.process.heap_mb)}</dd></div>
                <div class="kv-row"><dt>Goroutine</dt><dd class="mono">${fmtInt(system.process && system.process.goroutines)}</dd></div>
              </dl>`
            : html`<p class="empty-inline">旧版本无压测机数据</p>`
        }
      </section>
      <section class="health-block health-block-wide">
        <h3>质量结论</h3>
        <div class="quality-line">
          ${healthBadge(quality.health_state)}
          ${quality.generator_limited ? html`<span class="badge badge-warn">生成端受限</span>` : ''}
        </div>
        ${notes.length ? html`<ul class="note-list">${notes.map((note) => html`<li>${note}</li>`)}</ul>` : html`<p class="muted">无质量提示</p>`}
        ${warnings.length ? html`<ul class="note-list note-list-warn">${warnings.map((warning) => html`<li>${warning}</li>`)}</ul>` : ''}
      </section>
      <section class="health-block health-block-wide">
        <h3>健康事件</h3>
        ${
          events.length === 0
            ? emptyInline('暂无健康事件')
            : html`
              <div class="table-wrap">
                <table class="data-table">
                  <thead><tr><th>时间</th><th>状态</th><th>原因</th><th>指标</th></tr></thead>
                  <tbody>
                    ${events.map(
                      (event) => html`
                        <tr>
                          <td class="nowrap">${fmtDateTime(event.at)}</td>
                          <td>${healthBadge(event.state)}</td>
                          <td class="name-cell">${fmtText(event.reason)}</td>
                          <td class="mono">${formatEventMetrics(event.metrics)}</td>
                        </tr>`,
                    )}
                  </tbody>
                </table>
              </div>`
        }
      </section>
    </div>`;
}

function formatEventMetrics(metrics) {
  if (!metrics || typeof metrics !== 'object') return '—';
  return Object.entries(metrics)
    .map(([key, value]) => key + '=' + (Number.isFinite(Number(value)) ? Number(value).toFixed(2) : String(value)))
    .join(' · ');
}

/** Simple key/value definition list (safe for API data). */
export function renderDefinitionList(pairs, options = {}) {
  const items = (Array.isArray(pairs) ? pairs : []).filter((pair) => pair);
  if (items.length === 0) return emptyInline(options.emptyText || '暂无数据');
  return html`
    <dl class="kv-list ${options.compact ? 'compact' : ''}">
      ${items.map(
        (pair) => html`
          <div class="kv-row">
            <dt>${pair.label}</dt>
            <dd class="${pair.mono ? 'mono' : ''}">${pair.value}</dd>
          </div>`,
      )}
    </dl>`;
}

export { fmtShortHash };
