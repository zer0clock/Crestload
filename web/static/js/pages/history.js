// #/history - run history table with report, export and delete actions.

import { api } from '../api.js';
import {
  confirmDialog,
  html,
  mount,
  on,
  qs,
  setBusy,
  showError,
  showLoading,
  showToast,
} from '../dom.js';
import { fmtInt, fmtText } from '../format.js';
import { renderHistoryTable } from '../views.js';

export function historyPage(container, ctx) {
  const signal = ctx.signal;
  let destroyed = false;
  const state = { limit: 50, offset: 0, total: 0, loading: false };

  mount(
    container,
    html`
      <div class="page history-page">
        <div class="page-head">
          <div>
            <h1>历史记录</h1>
            <p class="page-sub">所有已结束与正在进行的运行都保存在服务端，可按运行查看完整报告或导出 ZIP。</p>
          </div>
          <div class="page-head-actions">
            <button type="button" class="btn btn-ghost" id="btn-refresh-history">刷新</button>
            <a class="btn btn-primary" href="#/">新建压测</a>
          </div>
        </div>
        <section class="card">
          <header class="card-head">
            <h2>运行记录</h2>
            <span class="card-head-hint" id="history-range"></span>
          </header>
          <div id="history-table"></div>
          <footer class="pagination">
            <span class="muted" id="page-info"></span>
            <div class="page-buttons">
              <button type="button" class="btn btn-ghost btn-sm" id="btn-prev-page">上一页</button>
              <button type="button" class="btn btn-ghost btn-sm" id="btn-next-page">下一页</button>
            </div>
          </footer>
        </section>
      </div>`,
  );

  const tableHost = qs('#history-table', container);
  const rangeHost = qs('#history-range', container);
  const pageInfo = qs('#page-info', container);
  const prevButton = qs('#btn-prev-page', container);
  const nextButton = qs('#btn-next-page', container);
  const refreshButton = qs('#btn-refresh-history', container);

  async function load() {
    if (destroyed || state.loading) return;
    state.loading = true;
    showLoading(tableHost, '加载运行记录…');
    try {
      const payload = await api.runs({ limit: state.limit, offset: state.offset }, { signal });
      if (destroyed || signal.aborted) return;
      const items = payload && Array.isArray(payload.items) ? payload.items : [];
      state.total = payload && typeof payload.total === 'number' ? payload.total : items.length;
      if (items.length === 0 && state.offset > 0) {
        state.offset = Math.max(0, state.offset - state.limit);
        state.loading = false;
        await load();
        return;
      }
      mount(tableHost, renderHistoryTable(items));
      updateFooter(items.length);
    } catch (error) {
      if (destroyed || (error && error.name === 'AbortError')) return;
      showError(tableHost, error, load);
    } finally {
      state.loading = false;
    }
  }

  function updateFooter(count) {
    const hasItems = count > 0;
    const from = hasItems ? state.offset + 1 : 0;
    const to = state.offset + count;
    if (rangeHost) rangeHost.textContent = '共 ' + fmtInt(state.total) + ' 条运行';
    if (pageInfo) {
      pageInfo.textContent = hasItems ? '第 ' + from + ' – ' + to + ' 条，共 ' + state.total + ' 条' : '暂无记录';
    }
    if (prevButton) prevButton.disabled = state.offset <= 0 || !hasItems;
    if (nextButton) nextButton.disabled = !hasItems || state.offset + state.limit >= state.total;
  }

  on(container, 'click', '[data-action="delete-run"]', async (event, target) => {
    const id = target.getAttribute('data-id') || '';
    const name = target.getAttribute('data-name') || id;
    if (!id) return;
    const ok = await confirmDialog({
      title: '删除运行记录',
      message: '确定删除运行「' + name + '」及其报告吗？该操作不可撤销。',
      confirmText: '删除',
      danger: true,
    });
    if (!ok || destroyed) return;
    target.disabled = true;
    try {
      await api.deleteRun(id, { signal });
      showToast('已删除运行记录', 'success');
      await load();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      target.disabled = false;
      showToast('删除失败：' + (error.message || '未知错误'), 'error');
    }
  });

  if (prevButton) {
    prevButton.addEventListener('click', () => {
      if (state.offset <= 0) return;
      state.offset = Math.max(0, state.offset - state.limit);
      load();
    });
  }
  if (nextButton) {
    nextButton.addEventListener('click', () => {
      if (state.offset + state.limit >= state.total) return;
      state.offset += state.limit;
      load();
    });
  }
  if (refreshButton) {
    refreshButton.addEventListener('click', async () => {
      setBusy(refreshButton, true, '刷新中…');
      await load();
      setBusy(refreshButton, false);
    });
  }

  load();

  return () => {
    destroyed = true;
  };
}
