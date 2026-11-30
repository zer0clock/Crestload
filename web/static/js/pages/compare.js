// #/compare/:a/:b — client-side metric diff between two persisted runs.

import { api } from '../api.js';
import { html, mount, qs, showError, showLoading } from '../dom.js';
import { fmtDateTime, fmtInt, fmtMs, fmtNum, fmtPct, fmtText } from '../format.js';
import { icon } from '../icons.js';
import { buildCompareRows, compareSummary } from '../compare-model.js';

function formatValue(row, value) {
  if (row.percent) return fmtPct(value);
  if (row.ms) return fmtMs(value);
  return fmtNum(value, 1);
}

function formatDelta(row) {
  if (row.delta === 0) return '—';
  if (Number.isNaN(row.deltaPct)) return '—';
  const sign = row.deltaPct > 0 ? '+' : '';
  return sign + fmtNum(row.deltaPct, 1) + '%';
}

export function comparePage(container, ctx) {
  const signal = ctx.signal;
  const baseId = ctx.params && ctx.params.a ? ctx.params.a : '';
  const candidateId = ctx.params && ctx.params.b ? ctx.params.b : '';
  let destroyed = false;

  if (!baseId || !candidateId) {
    mount(
      container,
      html`
        <div class="page page-compare">
          <div class="state-box state-empty">
            <p class="state-title">请选择两个运行进行对比</p>
            <p class="state-detail">从历史页勾选两个运行，或直接访问 #/compare/基准运行ID/候选运行ID。</p>
            <p><a class="btn btn-primary btn-sm" href="#/history">返回历史</a></p>
          </div>
        </div>`,
    );
    return () => {
      destroyed = true;
    };
  }

  showLoading(container, '正在对比两个运行…', 'GET /api/v1/runs/{id}/report × 2');
  load();

  async function load() {
    try {
      const reports = await Promise.all([api.report(baseId, { signal }), api.report(candidateId, { signal })]);
      if (destroyed || signal.aborted) return;
      const base = reports[0];
      const candidate = reports[1];
      if (!base || !base.run_id || !candidate || !candidate.run_id) {
        showError(container, new Error('对比的运行不存在或已被删除'), () => ctx.navigate('/history'));
        return;
      }
      render(base, candidate);
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(container, error, load);
    }
  }

  function render(base, candidate) {
    const rows = buildCompareRows(base, candidate);
    const summary = compareSummary(rows);
    const baseName = base.name || base.run_id;
    const candidateName = candidate.name || candidate.run_id;
    mount(
      container,
      html`
        <div class="page page-compare">
          <div class="page-head">
            <div>
              <h1>运行对比</h1>
              <p class="page-sub">候选运行相对基准运行的变化；绿色=改善，红色=回归（延迟/失败率越低越好）。</p>
            </div>
            <div class="page-head-actions">
              <a class="btn btn-ghost" href="#/report/${encodeURIComponent(candidate.run_id)}">${icon('file', 15)} 候选报告</a>
              <a class="btn btn-ghost" href="#/history">${icon('history', 15)} 历史</a>
              <button type="button" class="btn btn-ghost" id="btn-swap-compare">${icon('refresh', 15)} 交换方向</button>
            </div>
          </div>
          <div class="compare-summary">
            <span class="badge badge-ok">改善 ${fmtInt(summary.better)}</span>
            <span class="badge badge-danger">回归 ${fmtInt(summary.worse)}</span>
            <span class="badge badge-muted">持平 ${fmtInt(summary.same)}</span>
          </div>
          <section class="card">
            <header class="card-head">
              <div>
                <h2>指标差异</h2>
                <span class="card-head-hint">基准 ${fmtText(baseName)}（${fmtDateTime(base.started_at)}）→ 候选 ${fmtText(candidateName)}（${fmtDateTime(candidate.started_at)}）</span>
              </div>
            </header>
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr><th>指标</th><th class="num">基准</th><th class="num">候选</th><th class="num">变化</th><th>结论</th></tr>
                </thead>
                <tbody>
                  ${rows.map(
                    (row) => html`
                    <tr>
                      <td>${row.label}</td>
                      <td class="num">${formatValue(row, row.base)}</td>
                      <td class="num">${formatValue(row, row.candidate)}</td>
                      <td class="num">${formatDelta(row)}</td>
                      <td><span class="compare-${row.direction}">${row.direction === 'better' ? '改善' : row.direction === 'worse' ? '回归' : '持平'}</span></td>
                    </tr>`,
                  )}
                </tbody>
              </table>
            </div>
          </section>
          <section class="card">
            <header class="card-head"><div><h2>运行标识</h2><span class="card-head-hint">基准与候选</span></div></header>
            <div class="compare-runs">
              <div><span class="muted">基准</span> <code>${fmtText(base.run_id)}</code> · ${fmtText(base.status)}</div>
              <div><span class="muted">候选</span> <code>${fmtText(candidate.run_id)}</code> · ${fmtText(candidate.status)}</div>
            </div>
          </section>
        </div>`,
    );
    const swap = qs('#btn-swap-compare', container);
    if (swap) {
      swap.addEventListener('click', () => {
        ctx.navigate('/compare/' + encodeURIComponent(candidate.run_id) + '/' + encodeURIComponent(base.run_id));
      });
    }
  }

  return () => {
    destroyed = true;
  };
}
