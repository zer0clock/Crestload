// #/history — run history with filters, quality summary, report/export/delete.

import { api, exportUrl } from '../api.js';
import {
  confirmDialog,
  html,
  mount,
  qs,
  setBusy,
  showError,
  showLoading,
  showToast,
} from '../dom.js';
import {
  fmtDateTime,
  fmtDuration,
  fmtInt,
  fmtNum,
  fmtPct,
  fmtRelative,
  fmtScriptType,
  fmtText,
} from '../format.js';
import { icon } from '../icons.js';
import { statusBadge } from '../views.js';

const PAGE_SIZE = 50;

const STATUS_FILTERS = [
  { value: '', label: '全部状态' },
  { value: 'completed', label: '已完成' },
  { value: 'aborted', label: '已中止' },
  { value: 'failed', label: '失败' },
  { value: 'interrupted', label: '已中断' },
  { value: 'running', label: '运行中' },
];

export function historyPage(container, ctx) {
  const signal = ctx.signal;
  let destroyed = false;
  let runs = [];
  let total = 0;
  let loading = false;
  let statusFilter = '';
  let search = '';
  let selectedRunIds = [];

  mount(
    container,
    html`
      <div class="page page-history">
        <div class="page-head">
          <div>
            <h1>历史</h1>
            <p class="page-sub">所有运行记录、质量结论与报告入口。数据保存在本机数据目录。</p>
          </div>
          <div class="page-head-actions">
            <a class="btn btn-primary" href="#/">${icon('plus', 16)} 新建压测</a>
            <button type="button" class="btn btn-ghost" id="btn-history-refresh">${icon('refresh', 16)} 刷新</button>
          </div>
        </div>
        <div class="history-summary" id="history-summary"></div>
        <section class="card">
          <div class="filter-bar">
            <div class="filter-field">
              <label for="filter-status">状态</label>
              <select id="filter-status">
                ${STATUS_FILTERS.map((item) => html`<option value="${item.value}">${item.label}</option>`)}
              </select>
            </div>
            <div class="filter-field">
              <label for="filter-search">搜索</label>
              <input type="search" id="filter-search" placeholder="运行名称 / 脚本名…" autocomplete="off">
            </div>
            <span class="muted" id="history-count"></span>
            <button type="button" class="btn btn-ghost btn-sm" id="btn-compare-runs" disabled>${icon('compare', 14)} 对比选中 <span id="history-selection-count">0</span></button>
          </div>
        </section>
        <section class="card" id="history-table-card">
          <div id="history-table">${loadingMarkup()}</div>
          <div class="load-more" id="history-load-more"></div>
        </section>
      </div>`,
  );

  bindControls();
  load(true);

  function loadingMarkup() {
    return html`<div class="state-box" role="status"><div class="spinner" aria-hidden="true"></div><p class="state-title">正在读取历史记录…</p></div>`;
  }

  function bindControls() {
    const refresh = qs('#btn-history-refresh', container);
    if (refresh) {
      refresh.addEventListener('click', async () => {
        setBusy(refresh, true, '刷新中…');
        await load(true);
        setBusy(refresh, false);
      });
    }
    const status = qs('#filter-status', container);
    if (status) {
      status.addEventListener('change', () => {
        statusFilter = status.value;
        renderTable();
      });
    }
    const searchInput = qs('#filter-search', container);
    if (searchInput) {
      searchInput.addEventListener('input', () => {
        search = searchInput.value.trim().toLowerCase();
        renderTable();
      });
    }
    const compareButton = qs('#btn-compare-runs', container);
    if (compareButton) {
      compareButton.addEventListener('click', () => {
        if (selectedRunIds.length !== 2) return;
        ctx.navigate('/compare/' + encodeURIComponent(selectedRunIds[0]) + '/' + encodeURIComponent(selectedRunIds[1]));
      });
    }
  }

  function toggleSelected(id, checked) {
    if (!id) return;
    if (!checked) {
      selectedRunIds = selectedRunIds.filter((item) => item !== id);
    } else if (!selectedRunIds.includes(id)) {
      selectedRunIds.push(id);
      if (selectedRunIds.length > 2) selectedRunIds = selectedRunIds.slice(-2);
    }
    updateCompareState();
  }

  function updateCompareState() {
    const button = qs('#btn-compare-runs', container);
    const count = qs('#history-selection-count', container);
    if (count) count.textContent = String(selectedRunIds.length);
    if (button) button.disabled = selectedRunIds.length !== 2;
  }

  async function load(reset) {
    if (loading) return;
    loading = true;
    try {
      const payload = await api.runs({ limit: PAGE_SIZE, offset: reset ? 0 : runs.length }, { signal });
      if (destroyed || signal.aborted) return;
      const items = payload && Array.isArray(payload.items) ? payload.items : [];
      runs = reset ? items : runs.concat(items);
      total = payload && Number.isFinite(payload.total) ? payload.total : runs.length;
      renderSummary();
      renderTable();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(qs('#history-table', container), error, () => load(true));
    } finally {
      loading = false;
    }
  }

  function filteredRuns() {
    return runs.filter((row) => {
      if (statusFilter && row.status !== statusFilter) return false;
      if (search) {
        const haystack = (String(row.name || '') + ' ' + String(row.script_name || '') + ' ' + String(row.run_id || '')).toLowerCase();
        if (!haystack.includes(search)) return false;
      }
      return true;
    });
  }

  function renderSummary() {
    const node = qs('#history-summary', container);
    if (!node) return;
    const completed = runs.filter((row) => row.status === 'completed').length;
    const qpsValues = runs.map((row) => Number(row.qps)).filter((value) => Number.isFinite(value) && value > 0);
    const avgQps = qpsValues.length ? qpsValues.reduce((sum, value) => sum + value, 0) / qpsValues.length : 0;
    const latest = runs.length ? runs[0] : null;
    const limited = runs.filter((row) => row.generator_limited).length;
    node.innerHTML = String(
      html`
        <div class="summary-card"><div class="summary-label">运行总数</div><div class="summary-value">${fmtInt(total)}</div></div>
        <div class="summary-card"><div class="summary-label">已完成</div><div class="summary-value">${fmtInt(completed)}</div></div>
        <div class="summary-card"><div class="summary-label">平均 QPS</div><div class="summary-value">${fmtNum(avgQps, 1)}</div></div>
        <div class="summary-card"><div class="summary-label">最近一次</div><div class="summary-value" style="font-size:13px">${latest ? fmtRelative(latest.started_at) : '—'}</div><div class="summary-label">${limited > 0 ? limited + ' 次生成端受限' : '质量正常'}</div></div>`,
    );
  }

  function renderTable() {
    const node = qs('#history-table', container);
    const countNode = qs('#history-count', container);
    if (!node) return;
    const rows = filteredRuns();
    if (countNode) countNode.textContent = '共 ' + fmtInt(total) + ' 条 · 当前显示 ' + fmtInt(rows.length) + ' 条';
    if (rows.length === 0) {
      node.innerHTML = String(
        html`<div class="state-box state-empty">
          <p class="state-title">${runs.length === 0 ? '还没有运行记录' : '没有匹配的运行记录'}</p>
          <p class="state-detail">${runs.length === 0 ? '从「概览」启动一次压测后，结果会出现在这里。' : '尝试调整状态或搜索条件。'}</p>
          ${runs.length === 0 ? html`<p><a class="btn btn-primary btn-sm" href="#/">新建压测</a></p>` : ''}
        </div>`,
      );
      renderLoadMore(rows);
      return;
    }
    node.innerHTML = String(
      html`
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th class="select-col"><span aria-hidden="true">选择</span></th>
                <th>开始时间</th>
                <th>运行 / 脚本</th>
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
                const id = row.run_id || '';
                const title = row.name || row.script_name || id || '未命名运行';
                return html`
                  <tr>
                    <td class="select-col"><input type="checkbox" class="row-check" data-compare-run="${id}" aria-label="选择 ${title}" ${selectedRunIds.includes(id) ? 'checked' : ''}></td>
                    <td class="nowrap" title="${fmtDateTime(row.started_at)}">${fmtDateTime(row.started_at)}<span class="row-sub">${fmtRelative(row.started_at)}</span></td>
                    <td class="name-cell">
                      <a class="table-link" href="#/report/${encodeURIComponent(id)}">${title}</a>
                      <span class="row-sub">${fmtText(row.script_name, '未记录脚本')} · ${fmtScriptType(row.script_type)}</span>
                    </td>
                    <td>${statusBadge(row.status)}</td>
                    <td class="num">${fmtInt(row.users)}</td>
                    <td class="num">${fmtDuration(row.duration_seconds)}</td>
                    <td class="num">${fmtNum(row.qps, 1)}</td>
                    <td class="num">${fmtNum(row.tps, 1)}</td>
                    <td class="num">${fmtPct(row.failure_rate)}</td>
                    <td>${qualityBadge(row)}</td>
                    <td class="actions-cell">
                      <a class="btn btn-ghost btn-sm" href="#/report/${encodeURIComponent(id)}">报告</a>
                      <a class="btn btn-ghost btn-sm" href="${exportUrl(id)}" download>导出</a>
                      <button type="button" class="btn btn-danger-ghost btn-sm" data-delete-run="${id}" data-run-name="${title}">删除</button>
                    </td>
                  </tr>`;
              })}
            </tbody>
          </table>
        </div>`,
    );
    node.querySelectorAll('[data-compare-run]').forEach((checkbox) => {
      checkbox.addEventListener('change', () => toggleSelected(checkbox.getAttribute('data-compare-run') || '', checkbox.checked));
    });
    updateCompareState();
    node.querySelectorAll('[data-delete-run]').forEach((button) => {
      button.addEventListener('click', () => deleteRun(button.getAttribute('data-delete-run'), button.getAttribute('data-run-name') || ''));
    });
    renderLoadMore(rows);
  }

  function qualityBadge(row) {
    if (row.generator_limited) return html`<span class="badge badge-warn">生成端受限</span>`;
    const state = row.health_state;
    const tone = state === 'critical' ? 'danger' : state === 'warn' ? 'warn' : state === 'ok' ? 'ok' : 'muted';
    const label = state === 'critical' ? '临界' : state === 'warn' ? '警告' : state === 'ok' ? '健康' : '未知';
    return html`<span class="badge badge-${tone}">${label}</span>`;
  }

  function renderLoadMore(rows) {
    const node = qs('#history-load-more', container);
    if (!node) return;
    if (runs.length >= total || runs.length === 0) {
      node.innerHTML = '';
      return;
    }
    node.innerHTML = String(html`<button type="button" class="btn btn-ghost" id="btn-load-more">加载更多（${fmtInt(total - runs.length)} 条）</button>`);
    const button = qs('#btn-load-more', container);
    if (button) {
      button.addEventListener('click', async () => {
        setBusy(button, true, '加载中…');
        await load(false);
      });
    }
  }

  async function deleteRun(id, name) {
    const ok = await confirmDialog({
      title: '删除运行记录',
      message: '确定删除运行「' + (name || id) + '」吗？报告与数据文件将被移除，且不可恢复。',
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.deleteRun(id, { signal });
      if (destroyed) return;
      showToast('运行记录已删除', 'success');
      runs = runs.filter((row) => row.run_id !== id);
      total = Math.max(0, total - 1);
      renderSummary();
      renderTable();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showToast('删除失败：' + error.message, 'error');
    }
  }

  return () => {
    destroyed = true;
  };
}
