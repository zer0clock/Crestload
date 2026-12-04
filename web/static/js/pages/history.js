// #/history — run history with server-side filters, pagination, selection and
// batch delete/export.

import { api, exportManyUrl, exportUrl } from '../api.js';
import {
  confirmDialog,
  downloadUrl,
  html,
  mount,
  qs,
  setBusy,
  showError,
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

const PAGE_SIZE_OPTIONS = [15, 30, 50, 100];
const DEFAULT_PAGE_SIZE = 15;
const MAX_PAGE_SIZE = 200;
const MAX_BULK_EXPORT = 100;
const SEARCH_DELAY_MS = 250;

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
  let page = 1;
  let pageSize = DEFAULT_PAGE_SIZE;
  let statusFilter = '';
  let search = '';
  let committedSearch = '';
  const selected = new Set();
  let loadController = null;
  let searchTimer = null;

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
            <span class="history-selection">已选 <b id="history-selection-count">0</b> 条</span>
            <button type="button" class="btn btn-ghost btn-sm" id="btn-compare-runs" disabled>${icon('compare', 14)} 对比选中</button>
            <button type="button" class="btn btn-ghost btn-sm" id="btn-bulk-export" disabled>${icon('download', 14)} 批量导出</button>
            <button type="button" class="btn btn-danger-ghost btn-sm" id="btn-bulk-delete" disabled>${icon('trash', 14)} 批量删除</button>
            <button type="button" class="btn btn-ghost btn-sm" id="btn-clear-selection" disabled>清空选择</button>
          </div>
        </section>
        <section class="card" id="history-table-card">
          <div id="history-table">${loadingMarkup()}</div>
          <div class="history-pager" id="history-pager">
            <span class="pager-range" id="history-range">共 0 条</span>
            <div class="pager-controls">
              <button type="button" class="btn btn-ghost btn-sm" id="history-first" disabled>首页</button>
              <button type="button" class="btn btn-ghost btn-sm" id="history-prev" disabled>上一页</button>
              <span class="pager-pages" id="history-pages"></span>
              <button type="button" class="btn btn-ghost btn-sm" id="history-next" disabled>下一页</button>
              <button type="button" class="btn btn-ghost btn-sm" id="history-last" disabled>末页</button>
            </div>
            <span class="pager-size">
              <label for="history-page-size">每页</label>
              <select id="history-page-size">
                ${PAGE_SIZE_OPTIONS.map((size) => html`<option value="${size}">${size}</option>`)}
                <option value="custom">自定义</option>
              </select>
              <span>条</span>
              <input type="number" id="history-page-size-custom" class="pager-size-input" min="1" max="${MAX_PAGE_SIZE}" step="1" inputmode="numeric" aria-label="每页条数" hidden>
            </span>
          </div>
        </section>
      </div>`,
  );

  bindControls();
  syncPageSizeSelect();
  syncSelectionUI();
  renderPager();
  load();

  function loadingMarkup() {
    return html`<div class="state-box" role="status"><div class="spinner" aria-hidden="true"></div><p class="state-title">正在读取历史记录…</p></div>`;
  }

  function bindControls() {
    qs('#btn-history-refresh', container).addEventListener('click', async () => {
      const button = qs('#btn-history-refresh', container);
      setBusy(button, true, '刷新中…');
      await load();
      setBusy(button, false);
    });

    qs('#filter-status', container).addEventListener('change', (event) => {
      statusFilter = event.target.value;
      page = 1;
      load();
    });

    qs('#filter-search', container).addEventListener('input', (event) => {
      search = event.target.value;
      if (searchTimer) clearTimeout(searchTimer);
      searchTimer = setTimeout(() => {
        searchTimer = null;
        const next = search.trim();
        if (next === committedSearch) return;
        committedSearch = next;
        page = 1;
        load();
      }, SEARCH_DELAY_MS);
    });

    qs('#btn-compare-runs', container).addEventListener('click', () => {
      if (selected.size !== 2) return;
      const ids = Array.from(selected);
      ctx.navigate('/compare/' + encodeURIComponent(ids[0]) + '/' + encodeURIComponent(ids[1]));
    });

    qs('#btn-clear-selection', container).addEventListener('click', clearSelection);
    qs('#btn-bulk-export', container).addEventListener('click', bulkExport);
    qs('#btn-bulk-delete', container).addEventListener('click', bulkDelete);

    qs('#history-first', container).addEventListener('click', () => goToPage(1));
    qs('#history-prev', container).addEventListener('click', () => goToPage(page - 1));
    qs('#history-next', container).addEventListener('click', () => goToPage(page + 1));
    qs('#history-last', container).addEventListener('click', () => goToPage(totalPages()));

    qs('#history-page-size', container).addEventListener('change', (event) => {
      const value = event.target.value;
      if (value === 'custom') {
        const input = qs('#history-page-size-custom', container);
        input.hidden = false;
        input.value = String(pageSize);
        input.focus();
        return;
      }
      qs('#history-page-size-custom', container).hidden = true;
      const next = Number(value);
      if (Number.isFinite(next) && next >= 1) applyPageSize(next);
    });

    qs('#history-page-size-custom', container).addEventListener('change', (event) => {
      const input = event.target;
      const parsed = Number(String(input.value).trim());
      if (!String(input.value).trim() || !Number.isFinite(parsed) || parsed < 1) {
        input.value = String(pageSize);
        return;
      }
      applyPageSize(parsed);
      input.value = String(pageSize);
    });
  }

  function currentPageIds() {
    return runs.map((row) => row.run_id).filter((id) => Boolean(id));
  }

  function syncSelectionUI() {
    qs('#history-selection-count', container).textContent = String(selected.size);
    qs('#btn-compare-runs', container).disabled = selected.size !== 2;
    qs('#btn-bulk-export', container).disabled = selected.size === 0;
    qs('#btn-bulk-delete', container).disabled = selected.size === 0;
    qs('#btn-clear-selection', container).disabled = selected.size === 0;
    const selectAll = qs('#history-select-all', container);
    if (!selectAll) return;
    const ids = currentPageIds();
    const selectedOnPage = ids.filter((id) => selected.has(id)).length;
    selectAll.checked = ids.length > 0 && selectedOnPage === ids.length;
    selectAll.indeterminate = selectedOnPage > 0 && selectedOnPage < ids.length;
    selectAll.disabled = ids.length === 0;
  }

  function updateRowCheckboxes() {
    container.querySelectorAll('[data-compare-run]').forEach((box) => {
      const id = box.getAttribute('data-compare-run') || '';
      if (id) box.checked = selected.has(id);
    });
  }

  function toggleSelected(id, checked) {
    if (!id) return;
    if (checked) selected.add(id);
    else selected.delete(id);
    syncSelectionUI();
  }

  function toggleSelectAll(checked) {
    const ids = currentPageIds();
    for (const id of ids) {
      if (checked) selected.add(id);
      else selected.delete(id);
    }
    updateRowCheckboxes();
    syncSelectionUI();
  }

  function clearSelection() {
    selected.clear();
    updateRowCheckboxes();
    syncSelectionUI();
  }

  function totalPages() {
    return Math.max(1, Math.ceil(total / pageSize));
  }

  function goToPage(target) {
    const last = totalPages();
    page = Math.min(Math.max(1, target), last);
    load();
  }

  function clampPage() {
    const last = totalPages();
    if (page > last) page = last;
  }

  function applyPageSize(value) {
    const next = Math.min(MAX_PAGE_SIZE, Math.max(1, Math.round(value)));
    qs('#history-page-size-custom', container).value = String(next);
    syncPageSizeSelect(next);
    if (next === pageSize) return;
    pageSize = next;
    page = 1;
    load();
  }

  function syncPageSizeSelect(size = pageSize) {
    const select = qs('#history-page-size', container);
    const input = qs('#history-page-size-custom', container);
    const preset = PAGE_SIZE_OPTIONS.includes(size);
    select.value = preset ? String(size) : 'custom';
    if (preset) {
      input.hidden = true;
    } else {
      input.hidden = false;
      input.value = String(size);
    }
  }

  async function load() {
    if (destroyed || signal.aborted) return;
    if (loadController) loadController.abort();
    const controller = new AbortController();
    loadController = controller;
    const abortForward = () => controller.abort();
    signal.addEventListener('abort', abortForward, { once: true });
    try {
      const payload = await api.runs(
        {
          limit: pageSize,
          offset: (page - 1) * pageSize,
          status: statusFilter,
          q: committedSearch,
        },
        { signal: controller.signal },
      );
      if (destroyed || signal.aborted || loadController !== controller) return;
      const items = payload && Array.isArray(payload.items) ? payload.items : [];
      runs = items;
      total = payload && Number.isFinite(payload.total) ? payload.total : runs.length;
      if (runs.length === 0 && total > 0 && page > totalPages()) {
        page = totalPages();
        await load();
        return;
      }
      renderSummary();
      renderTable();
      renderPager();
      syncSelectionUI();
    } catch (error) {
      if (destroyed || signal.aborted || loadController !== controller) return;
      if (error && error.name === 'AbortError') return;
      showError(qs('#history-table', container), error, () => load());
    } finally {
      signal.removeEventListener('abort', abortForward);
      if (loadController === controller) loadController = null;
    }
  }

  function renderSummary() {
    const node = qs('#history-summary', container);
    const completed = runs.filter((row) => row.status === 'completed').length;
    const qpsValues = runs.map((row) => Number(row.qps)).filter((value) => Number.isFinite(value) && value > 0);
    const avgQps = qpsValues.length ? qpsValues.reduce((sum, value) => sum + value, 0) / qpsValues.length : 0;
    const latest = runs.length ? runs[0] : null;
    const limited = runs.filter((row) => row.generator_limited).length;
    node.innerHTML = String(
      html`
        <div class="summary-card"><div class="summary-label">运行总数</div><div class="summary-value">${fmtInt(total)}</div></div>
        <div class="summary-card"><div class="summary-label">本页完成</div><div class="summary-value">${fmtInt(completed)}</div></div>
        <div class="summary-card"><div class="summary-label">本页平均 QPS</div><div class="summary-value">${fmtNum(avgQps, 1)}</div></div>
        <div class="summary-card"><div class="summary-label">本页最近</div><div class="summary-value" style="font-size:13px">${latest ? fmtRelative(latest.started_at) : '—'}</div><div class="summary-label">${limited > 0 ? limited + ' 次生成端受限' : '质量正常'}</div></div>`,
    );
  }

  function renderTable() {
    const node = qs('#history-table', container);
    const countNode = qs('#history-count', container);
    countNode.textContent = '共 ' + fmtInt(total) + ' 条 · 本页 ' + fmtInt(runs.length) + ' 条';
    if (runs.length === 0) {
      const filtered = Boolean(statusFilter || committedSearch);
      node.innerHTML = String(
        html`<div class="state-box state-empty">
          <p class="state-title">${filtered ? '没有匹配的运行记录' : '还没有运行记录'}</p>
          <p class="state-detail">${filtered ? '尝试调整状态或搜索条件。' : '从「概览」启动一次压测后，结果会出现在这里。'}</p>
          ${filtered ? '' : html`<p><a class="btn btn-primary btn-sm" href="#/">新建压测</a></p>`}
        </div>`,
      );
      return;
    }
    node.innerHTML = String(
      html`
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th class="select-col"><input type="checkbox" class="row-check" id="history-select-all" aria-label="全选当前页"></th>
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
              ${runs.map((row) => {
                const id = row.run_id || '';
                const title = row.name || row.script_name || id || '未命名运行';
                return html`
                  <tr>
                    <td class="select-col"><input type="checkbox" class="row-check" data-compare-run="${id}" aria-label="选择 ${title}" ${selected.has(id) ? 'checked' : ''} ${id ? '' : 'disabled'}></td>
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
    node.querySelector('[id="history-select-all"]').addEventListener('change', (event) => {
      toggleSelectAll(event.target.checked);
    });
    node.querySelectorAll('[data-compare-run]').forEach((checkbox) => {
      checkbox.addEventListener('change', () => {
        toggleSelected(checkbox.getAttribute('data-compare-run') || '', checkbox.checked);
      });
    });
    node.querySelectorAll('[data-delete-run]').forEach((button) => {
      button.addEventListener('click', () => {
        deleteRun(button.getAttribute('data-delete-run'), button.getAttribute('data-run-name') || '');
      });
    });
  }

  function qualityBadge(row) {
    if (row.generator_limited) return html`<span class="badge badge-warn">生成端受限</span>`;
    const state = row.health_state;
    const tone = state === 'critical' ? 'danger' : state === 'warn' ? 'warn' : state === 'ok' ? 'ok' : 'muted';
    const label = state === 'critical' ? '临界' : state === 'warn' ? '警告' : state === 'ok' ? '健康' : '未知';
    return html`<span class="badge badge-${tone}">${label}</span>`;
  }

  function renderPager() {
    const last = totalPages();
    const start = total === 0 ? 0 : (page - 1) * pageSize + 1;
    const end = Math.min(total, page * pageSize);
    qs('#history-range', container).textContent =
      total === 0 ? '共 0 条' : '第 ' + fmtInt(start) + '–' + fmtInt(end) + ' 条 / 共 ' + fmtInt(total) + ' 条';
    qs('#history-pages', container).innerHTML = String(html`第 <b>${fmtInt(page)}</b> / ${fmtInt(last)} 页`);
    qs('#history-first', container).disabled = page <= 1;
    qs('#history-prev', container).disabled = page <= 1;
    qs('#history-next', container).disabled = page >= last;
    qs('#history-last', container).disabled = page >= last;
  }

  function bulkExport() {
    const ids = Array.from(selected);
    if (ids.length === 0) return;
    if (ids.length > MAX_BULK_EXPORT) {
      showToast('单次最多导出 ' + MAX_BULK_EXPORT + ' 条运行记录', 'warn');
      return;
    }
    downloadUrl(exportManyUrl(ids));
    showToast('已开始导出 ' + ids.length + ' 条运行记录', 'success');
  }

  async function bulkDelete() {
    const ids = Array.from(selected);
    if (ids.length === 0) return;
    const ok = await confirmDialog({
      title: '批量删除运行记录',
      message: '确定删除选中的 ' + ids.length + ' 条运行记录吗？报告与数据文件将被移除，且不可恢复。',
      confirmText: '删除 ' + ids.length + ' 条',
      danger: true,
    });
    if (!ok || destroyed) return;
    const button = qs('#btn-bulk-delete', container);
    setBusy(button, true, '删除中…');
    let removed = 0;
    let failed = 0;
    try {
      for (const id of ids) {
        try {
          await api.deleteRun(id, { signal });
          selected.delete(id);
          removed += 1;
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          failed += 1;
        }
      }
      if (destroyed) return;
      total = Math.max(0, total - removed);
      clampPage();
      showToast(
        failed === 0 ? '已删除 ' + removed + ' 条运行记录' : '已删除 ' + removed + ' 条，' + failed + ' 条删除失败',
        failed === 0 ? 'success' : 'error',
      );
      await load();
    } finally {
      if (!destroyed) setBusy(button, false);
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
      selected.delete(id);
      total = Math.max(0, total - 1);
      clampPage();
      showToast('运行记录已删除', 'success');
      await load();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showToast('删除失败：' + error.message, 'error');
    }
  }

  return () => {
    destroyed = true;
    if (searchTimer) clearTimeout(searchTimer);
    if (loadController) loadController.abort();
  };
}
