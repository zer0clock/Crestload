// Shared pure HTML renderers (badges + data tables). Every value that comes
// from the API is interpolated through the escaping html template.

import { html } from './format.js';
import {
  calcFailureRate,
  fmtBytes,
  fmtDateTime,
  fmtDuration,
  fmtHealth,
  fmtInt,
  fmtMs,
  fmtNum,
  fmtPct,
  fmtRate,
  fmtRelative,
  fmtScriptType,
  fmtShortHash,
  fmtSide,
  fmtStatus,
  fmtText,
  healthTone,
  statusTone,
} from './format.js';
import { exportUrl } from './api.js';

export function statusBadge(status) {
  return html`<span class="badge badge-${statusTone(status)}">${fmtStatus(status)}</span>`;
}

export function healthBadge(state) {
  return html`<span class="badge badge-${healthTone(state)}">${fmtHealth(state)}</span>`;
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
  return html`<div class="empty-inline">${message}`;
}

function requestNameCell(row) {
  return html`<td class="name-cell"><span class="mono">${fmtText(row.name)}</span></td>`;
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
                ${requestNameCell(row)}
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
                <td class="name-cell"><span class="mono">${fmtText(row.name)}</span></td>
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

/** Aggregated errors table (class/side/count/message/sample). */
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
                <td><span class="mono">${fmtText(row.class)}</span></td>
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

/** Script management table. */
export function renderScriptsTable(scripts) {
  const rows = Array.isArray(scripts) ? scripts : [];
  if (rows.length === 0) {
    return emptyInline('还没有脚本，点击右上角「新建脚本」或载入内置示例。');
  }
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>名称</th>
            <th>类型</th>
            <th class="num">大小</th>
            <th>更新时间</th>
            <th>哈希</th>
            <th class="actions-col">操作</th>
          </tr>
        </thead>
        <tbody>
          ${rows.map(
            (row) => html`
              <tr>
                <td class="name-cell">
                  <a class="table-link" href="#/scripts/${encodeURIComponent(row.id)}">${fmtText(row.name)}</a>
                  <span class="row-sub mono">${fmtShortHash(row.id, 10)}</span>
                </td>
                <td>${typeBadge(row.type)}</td>
                <td class="num">${fmtBytes(row.size)}</td>
                <td class="nowrap" title="${fmtDateTime(row.updated_at)}">${fmtRelative(row.updated_at)}</td>
                <td><span class="mono muted" title="${fmtText(row.hash)}">${fmtShortHash(row.hash)}</span></td>
                <td class="actions-cell">
                  <a class="btn btn-ghost btn-sm" href="#/scripts/${encodeURIComponent(row.id)}">编辑</a>
                  <button type="button" class="btn btn-danger-ghost btn-sm" data-action="delete-script" data-id="${row.id}" data-name="${row.name}">删除</button>
                </td>
              </tr>`,
          )}
        </tbody>
      </table>
    </div>`;
}

/** History run table. */
export function renderHistoryTable(runs) {
  const rows = Array.isArray(runs) ? runs : [];
  if (rows.length === 0) {
    return html`
      <div class="state-box state-empty">
        <p class="state-title">还没有运行记录</p>
        <p class="state-detail">从「压测配置」启动一次压测后，结果会出现在这里。</p>
        <p><a class="btn btn-primary btn-sm" href="#/">新建压测</a></p>
      </div>`;
  }
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>开始时间</th>
            <th>运行 / 场景</th>
            <th>状态</th>
            <th class="num">VU</th>
            <th class="num">时长</th>
            <th class="num">QPS</th>
            <th class="num">TPS</th>
            <th class="num">失败率</th>
            <th>质量</th>
            <th class="actions-col">操作</th>
          </tr>
        </thead>
        <tbody>
          ${rows.map((row) => {
            const title = row.name || row.script_name || row.run_id || '未命名运行';
            const id = row.run_id || '';
            return html`
              <tr>
                <td class="nowrap" title="${fmtDateTime(row.started_at)}">
                  ${fmtDateTime(row.started_at)}
                  <span class="row-sub">${fmtRelative(row.started_at)}</span>
                </td>
                <td class="name-cell">
                  <a class="table-link" href="#/report/${encodeURIComponent(id)}">${title}</a>
                  <span class="row-sub">${fmtText(row.script_name, '未记录脚本')} · ${fmtScriptType(row.script_type)}</span>
                </td>
                <td>${statusBadge(row.status)}</td>
                <td class="num">${fmtInt(row.users)}</td>
                <td class="num">${fmtDuration(row.duration_seconds)}</td>
                <td class="num">${fmtRate(row.qps)}</td>
                <td class="num">${fmtRate(row.tps)}</td>
                <td class="num">${fmtPct(row.failure_rate)}</td>
                <td>${qualityBadge(row)}</td>
                <td class="actions-cell">
                  <a class="btn btn-ghost btn-sm" href="#/report/${encodeURIComponent(id)}">报告</a>
                  <a class="btn btn-ghost btn-sm" href="${exportUrl(id)}" download>导出</a>
                  <button type="button" class="btn btn-danger-ghost btn-sm" data-action="delete-run" data-id="${id}" data-name="${title}">删除</button>
                </td>
              </tr>`;
          })}
        </tbody>
      </table>
    </div>`;
}

/** Simple key/value definition list (safe for API data). */
export function renderDefinitionList(pairs, options = {}) {
  const items = (Array.isArray(pairs) ? pairs : []).filter((pair) => pair);
  if (items.length === 0) return emptyInline(options.emptyText || '暂无数据');
  return html`
    <dl class="kv-list">
      ${items.map(
        (pair) => html`
          <div class="kv-row">
            <dt>${pair.label}</dt>
            <dd class="${pair.mono ? 'mono' : ''}">${pair.value}</dd>
          </div>`,
      )}
    </dl>`;
}
