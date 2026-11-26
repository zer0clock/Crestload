// #/runs/{id} - live dashboard fed by SSE (with backfill + polling fallback).

import { api, ApiError, exportUrl } from '../api.js';
import {
  confirmDialog,
  html,
  mount,
  qs,
  setBusy,
  setHTML,
  setText,
  showError,
  showToast,
} from '../dom.js';
import {
  calcFailureRate,
  escapeHTML,
  fmtDateTime,
  fmtDuration,
  fmtHealth,
  fmtInt,
  fmtMs,
  fmtNum,
  fmtPct,
  fmtRate,
  fmtShortHash,
  healthTone,
  statusTone,
  fmtStatus,
  fmtText,
} from '../format.js';
import { isTerminalStatus, LiveRun } from '../live.js';
import { mountRunCharts } from '../views/run-charts.js';
import {
  healthBadge,
  renderErrorsTable,
  renderRequestsTable,
  renderTransactionsTable,
  statusBadge,
} from '../views.js';

const CONNECTION_LABELS = {
  connecting: '连接中…',
  live: '实时连接',
  reconnecting: '重连中',
  disconnected: '连接中断',
  polling: '轮询模式',
  done: '已结束',
  closed: '已关闭',
};

function renderHealthEventsTable(events) {
  const rows = Array.isArray(events) ? events.slice(-100).reverse() : [];
  if (rows.length === 0) return html`<div class="empty-inline">暂无健康事件</div>`;
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr><th>时间</th><th>状态</th><th>原因</th><th>指标</th></tr>
        </thead>
        <tbody>
          ${rows.map(
            (event) => html`
              <tr>
                <td class="nowrap">${fmtDateTime(event.at)}</td>
                <td><span class="badge badge-${healthTone(event.state)}">${fmtHealth(event.state)}</span></td>
                <td>${fmtText(event.reason)}</td>
                <td class="mono small">
                  ${
                    event.metrics && typeof event.metrics === 'object'
                      ? Object.entries(event.metrics)
                          .map(([key, value]) => key + '=' + fmtNum(value, 3))
                          .join('  ')
                      : '—'
                  }
                </td>
              </tr>`,
          )}
        </tbody>
      </table>
    </div>`;
}

function healthSummary(generator) {
  const gen = generator || {};
  const parts = [];
  if (Number.isFinite(gen.cpu)) parts.push('CPU ' + fmtPct(gen.cpu, 1));
  if (Number.isFinite(gen.gc_cpu)) parts.push('GC ' + fmtPct(gen.gc_cpu, 1));
  if (Number.isFinite(gen.sched_p99_ms)) parts.push('调度 P99 ' + fmtMs(gen.sched_p99_ms));
  return parts.join(' · ');
}

export function runPage(container, ctx) {
  const runId = ctx.params.id || '';
  const signal = ctx.signal;
  let destroyed = false;
  let live = null;
  let charts = null;
  let elapsedTimer = null;
  let seriesTimer = null;
  const state = {
    snapshot: null,
    series: new Map(),
    warnings: [],
    connection: { state: 'connecting' },
    tablesCache: {},
    bannerCache: '',
    initialErrorShown: false,
    lastErrorToastAt: 0,
    cleanup: null,
  };

  if (!runId) {
    showError(container, '缺少运行 ID', null);
    return () => {
      destroyed = true;
    };
  }

  boot();

  function teardown() {
    if (live) {
      live.stop();
      live = null;
    }
    if (charts) {
      charts.destroy();
      charts = null;
    }
    if (elapsedTimer) clearInterval(elapsedTimer);
    if (seriesTimer) clearInterval(seriesTimer);
    elapsedTimer = null;
    seriesTimer = null;
    if (state.cleanup) {
      state.cleanup();
      state.cleanup = null;
    }
    document.title = 'gostress · 压测控制台';
  }

  function boot() {
    teardown();
    state.initialErrorShown = false;
    mount(container, renderSkeleton());
    charts = mountRunCharts(qs('#chart-grid', container));
    bindControls();
    live = new LiveRun(runId, {
      onSnapshot(snapshot, meta) {
        if (destroyed) return;
        if (!snapshot || typeof snapshot !== 'object') return;
        state.snapshot = snapshot;
        mergeSeries(snapshot);
        renderSnapshot(snapshot);
      },
      onState(payload) {
        if (destroyed || !payload) return;
        if (payload.status && state.snapshot) {
          state.snapshot.status = payload.status;
          renderSnapshot(state.snapshot);
        }
      },
      onWarning(warning) {
        if (destroyed || !warning) return;
        const message = warning.message || warning.code || '生成端健康警告';
        const already = state.warnings.some((item) => item.message === message);
        if (!already) {
          state.warnings.push({ message, level: warning.level || 'warn', code: warning.code || '' });
          if (state.warnings.length > 10) state.warnings.shift();
        }
        showToast('健康警告：' + message, warning.level === 'critical' ? 'error' : 'warn');
        if (state.snapshot) renderBanners(state.snapshot);
        else renderBanners(null);
      },
      onDone(info) {
        if (destroyed) return;
        const status = info && info.status ? info.status : 'completed';
        const snapshot = info && info.snapshot ? info.snapshot : null;
        if (snapshot) {
          state.snapshot = snapshot;
          mergeSeries(snapshot);
          renderSnapshot(snapshot);
        }
        state.connection = { state: 'done', status };
        updateConnection(state.connection);
        updateActionButtons(state.snapshot);
        if (state.snapshot) renderBanners(state.snapshot);
        showToast('运行已结束：' + fmtStatus(status), status === 'completed' ? 'success' : 'warn');
      },
      onConnection(connection) {
        if (destroyed) return;
        state.connection = connection || { state: 'connecting' };
        updateConnection(state.connection);
        if (state.snapshot) renderBanners(state.snapshot);
      },
      onError(error) {
        if (destroyed) return;
        if (!state.snapshot) {
          if (state.initialErrorShown) return;
          state.initialErrorShown = true;
          if (live) live.stop();
          if (charts) {
            charts.destroy();
            charts = null;
          }
          showError(container, error, () => boot());
          return;
        }
        const now = Date.now();
        if (now - state.lastErrorToastAt > 15000) {
          state.lastErrorToastAt = now;
          showToast('实时数据刷新失败：' + (error && error.message ? error.message : '未知错误'), 'warn');
        }
      },
    });
    live.start();
    elapsedTimer = setInterval(updateElapsed, 1000);
    // SSE snapshots carry no series points, so pull a series backfill in the
    // background (this also covers silent stream stalls).
    seriesTimer = setInterval(() => {
      if (live && !isTerminalStatus(state.snapshot ? state.snapshot.status : '')) live.refresh();
    }, 5000);
    state.cleanup = () => {
      /* timers and live are torn down by teardown() */
    };
    updateElapsed();
  }

  function renderSkeleton() {
    return html`
      <div class="page run-page">
        <div class="page-head">
          <div>
            <a class="back-link" href="#/history">← 历史记录</a>
            <h1 id="run-title">运行看板</h1>
            <div class="run-meta">
              <span class="mono" id="run-id">${runId}</span>
              <span class="meta-sep">·</span>
              <span id="run-script">脚本加载中…</span>
              <span class="meta-sep">·</span>
              <span id="run-started">—</span>
              <span id="conn-indicator" class="conn conn-connecting"><span class="conn-dot"></span><span class="conn-text">连接中…</span></span>
            </div>
          </div>
          <div class="page-head-actions">
            <a id="btn-report" class="btn btn-ghost" href="#" aria-disabled="true" title="运行结束后可查看报告">查看报告</a>
            <a id="btn-export" class="btn btn-ghost" href="#" aria-disabled="true" download title="运行结束后可导出">导出 ZIP</a>
            <button type="button" id="btn-stop" class="btn btn-warn">停止</button>
            <button type="button" id="btn-abort" class="btn btn-danger">中止</button>
          </div>
        </div>

        <div id="run-banners"></div>

        <section class="stat-grid" aria-label="实时指标">
          <article class="stat-card">
            <header class="stat-card-label">STATUS</header>
            <div class="stat-value" id="st-status">—</div>
            <div class="stat-rows">
              <div class="stat-row"><span>已运行</span><b class="mono" id="st-elapsed">—</b></div>
              <div class="stat-row"><span>进度</span><b class="mono" id="st-progress">—</b></div>
              <div class="progress" aria-hidden="true"><div class="progress-bar" id="st-progress-bar"></div></div>
              <div class="stat-row"><span>实时状态</span><b id="st-status-detail">等待首个快照…</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">USERS</header>
            <div class="stat-value" id="st-users-active">—</div>
            <div class="stat-rows">
              <div class="stat-row"><span>目标 VU</span><b class="mono" id="st-users-target">—</b></div>
              <div class="stat-row"><span>已生成</span><b class="mono" id="st-users-spawned">—</b></div>
              <div class="stat-row"><span>已停止</span><b class="mono" id="st-users-stopped">—</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">QPS <span class="stat-card-hint">请求 / 秒</span></header>
            <div class="stat-value" id="st-qps-current">—<small>req/s</small></div>
            <div class="stat-rows">
              <div class="stat-row"><span>平均 QPS</span><b class="mono" id="st-qps-avg">—</b></div>
              <div class="stat-row"><span>请求总量</span><b class="mono" id="st-qps-total">—</b></div>
              <div class="stat-row"><span>成功数</span><b class="mono" id="st-qps-success">—</b></div>
              <div class="stat-row"><span>失败率</span><b class="mono" id="st-qps-failure">—</b></div>
              <div class="stat-row"><span>目标错误 / 生成端</span><b class="mono" id="st-qps-errors">—</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">TPS <span class="stat-card-hint">事务 / 秒</span></header>
            <div class="stat-value" id="st-tps-current">—<small>tx/s</small></div>
            <div class="stat-rows">
              <div class="stat-row"><span>平均 TPS</span><b class="mono" id="st-tps-avg">—</b></div>
              <div class="stat-row"><span>事务总量</span><b class="mono" id="st-tps-total">—</b></div>
              <div class="stat-row"><span>成功数</span><b class="mono" id="st-tps-success">—</b></div>
              <div class="stat-row"><span>失败率</span><b class="mono" id="st-tps-failure">—</b></div>
              <div class="stat-row"><span>目标错误 / 生成端</span><b class="mono" id="st-tps-errors">—</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">请求延迟</header>
            <div class="stat-value" id="st-req-p95">—<small>P95</small></div>
            <div class="stat-rows">
              <div class="stat-row"><span>P99</span><b class="mono" id="st-req-p99">—</b></div>
              <div class="stat-row"><span>P50 / P90</span><b class="mono" id="st-req-p50p90">—</b></div>
              <div class="stat-row"><span>平均 / 最大</span><b class="mono" id="st-req-avgmax">—</b></div>
              <div class="stat-row"><span>样本数</span><b class="mono" id="st-req-count">—</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">事务延迟</header>
            <div class="stat-value" id="st-tx-p95">—<small>P95</small></div>
            <div class="stat-rows">
              <div class="stat-row"><span>P99</span><b class="mono" id="st-tx-p99">—</b></div>
              <div class="stat-row"><span>P50 / P90</span><b class="mono" id="st-tx-p50p90">—</b></div>
              <div class="stat-row"><span>平均 / 最大</span><b class="mono" id="st-tx-avgmax">—</b></div>
              <div class="stat-row"><span>样本数</span><b class="mono" id="st-tx-count">—</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">生成端健康</header>
            <div class="stat-value" id="st-health-state">—</div>
            <div class="stat-rows">
              <div class="stat-row"><span>CPU</span><b class="mono" id="st-gen-cpu">—</b></div>
              <div class="stat-row"><span>GC CPU</span><b class="mono" id="st-gen-gc">—</b></div>
              <div class="stat-row"><span>调度 P99</span><b class="mono" id="st-gen-sched">—</b></div>
              <div class="stat-row"><span>Goroutines</span><b class="mono" id="st-gen-goroutines">—</b></div>
              <div class="stat-row"><span>Heap / RSS</span><b class="mono" id="st-gen-mem">—</b></div>
            </div>
          </article>

          <article class="stat-card">
            <header class="stat-card-label">结果质量</header>
            <div class="stat-value" id="st-quality">—</div>
            <div class="stat-rows">
              <div class="stat-row"><span>预检警告</span><b class="mono" id="st-preflight-count">—</b></div>
              <div class="stat-row"><span>采样点数</span><b class="mono" id="st-series-count">—</b></div>
              <div class="stat-row"><span>脚本哈希</span><b class="mono" id="st-script-hash">—</b></div>
              <div class="stat-row"><span>运行 ID</span><b class="mono small" id="st-run-id-short">—</b></div>
            </div>
          </article>
        </section>

        <section class="card chart-section">
          <header class="card-head">
            <h2>时间序列</h2>
            <span class="card-head-hint">每秒采样 · 断线重连后补齐 series=600 · 鼠标悬停查看数值</span>
          </header>
          <div class="chart-grid" id="chart-grid"></div>
        </section>

        <section class="card">
          <header class="card-head"><h2>请求统计</h2><span class="card-head-hint" id="requests-count"></span></header>
          <div id="requests-table"></div>
        </section>
        <section class="card">
          <header class="card-head"><h2>事务统计</h2><span class="card-head-hint" id="transactions-count"></span></header>
          <div id="transactions-table"></div>
        </section>
        <section class="card">
          <header class="card-head"><h2>错误统计</h2><span class="card-head-hint" id="errors-count"></span></header>
          <div id="errors-table"></div>
        </section>
        <section class="card">
          <header class="card-head"><h2>健康事件</h2><span class="card-head-hint">状态变化与临界记录</span></header>
          <div id="health-events-table"></div>
        </section>
      </div>`;
  }

  function bindControls() {
    const stopButton = qs('#btn-stop', container);
    const abortButton = qs('#btn-abort', container);
    stopButton.addEventListener('click', () => {
      const status = state.snapshot ? state.snapshot.status : '';
      if (isTerminalStatus(status)) {
        showToast('运行已经结束', 'info');
        return;
      }
      confirmDialog({
        title: '停止压测',
        message: '停止会结束正在运行的迭代并等待在途请求完成，运行状态将变为「停止中 → 已完成」。确定停止吗？',
        confirmText: '停止',
        cancelText: '继续压测',
      }).then(async (ok) => {
        if (!ok || destroyed) return;
        setBusy(stopButton, true, '停止中…');
        try {
          await api.stopRun(runId, { signal });
          showToast('已发送停止请求，等待运行结束…', 'warn');
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          setBusy(stopButton, false);
          showToast('停止失败：' + (error.message || '未知错误'), 'error');
        }
      });
    });
    abortButton.addEventListener('click', () => {
      const status = state.snapshot ? state.snapshot.status : '';
      if (isTerminalStatus(status)) {
        showToast('运行已经结束', 'info');
        return;
      }
      confirmDialog({
        title: '中止压测',
        message: '中止会立即中断所有虚拟用户，在途请求的统计可能丢失，运行结果标记为「已中止」。确定中止吗？',
        confirmText: '中止',
        cancelText: '取消',
        danger: true,
      }).then(async (ok) => {
        if (!ok || destroyed) return;
        setBusy(abortButton, true, '中止中…');
        try {
          await api.abortRun(runId, { signal });
          showToast('已发送中止请求', 'warn');
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          setBusy(abortButton, false);
          showToast('中止失败：' + (error.message || '未知错误'), 'error');
        }
      });
    });
    const reportLink = qs('#btn-report', container);
    reportLink.addEventListener('click', (event) => {
      if (reportLink.getAttribute('aria-disabled') === 'true') {
        event.preventDefault();
        showToast('运行结束后才能查看报告', 'info');
      }
    });
    const exportLink = qs('#btn-export', container);
    exportLink.addEventListener('click', (event) => {
      if (exportLink.getAttribute('aria-disabled') === 'true') {
        event.preventDefault();
        showToast('运行结束后才能导出', 'info');
      }
    });
  }

  function mergeSeries(snapshot) {
    const series = snapshot && Array.isArray(snapshot.series) ? snapshot.series : [];
    for (const point of series) {
      if (!point || typeof point.t !== 'number' || !Number.isFinite(point.t)) continue;
      state.series.set(point.t, point);
    }
    if (state.series.size > 14400) {
      const keys = Array.from(state.series.keys()).sort((a, b) => a - b);
      for (const key of keys.slice(0, keys.length - 14400)) state.series.delete(key);
    }
    if (charts) {
      const series = Array.from(state.series.values());
      charts.update(series);
      const seriesCount = qs('#st-series-count', container);
      if (seriesCount) seriesCount.textContent = String(series.length);
    }
  }

  function setStat(id, value) {
    setText(qs('#' + id, container), value);
  }

  function tableOnce(key, signature, render) {
    if (state.tablesCache[key] === signature) return;
    state.tablesCache[key] = signature;
    render();
  }

  function renderSnapshot(snapshot) {
    if (!snapshot) return;
    const status = snapshot.status || '';
    const terminal = isTerminalStatus(status);
    const config = snapshot.config || {};
    const users = snapshot.users || {};
    const qps = snapshot.qps || {};
    const tps = snapshot.tps || {};
    const latency = snapshot.latency || {};
    const requestLatency = latency.request || {};
    const transactionLatency = latency.transaction || {};
    const generator = snapshot.generator || {};
    const quality = snapshot.quality || {};
    const script = snapshot.script || {};

    const titleNode = qs('#run-title', container);
    if (titleNode) {
      titleNode.textContent = snapshot.name ? snapshot.name : '运行看板';
    }
    document.title = (snapshot.name || '运行') + ' · ' + fmtStatus(status) + ' · gostress';
    setStat('run-script', (script.name ? script.name : '未记录脚本') + ' · ' + (script.type === 'starlark' ? 'Starlark' : 'YAML'));
    setStat('run-started', snapshot.started_at ? '开始于 ' + fmtDateTime(snapshot.started_at) : '—');

    setHTML(qs('#st-status', container), statusBadge(status));
    setStat('st-status-detail', terminal ? '运行已结束' : state.connection.state === 'live' ? '实时更新中' : CONNECTION_LABELS[state.connection.state] || '更新中');
    updateElapsed();

    const duration = Number(config.duration_seconds) || 0;
    const elapsed = Number(snapshot.elapsed_seconds) || 0;
    if (duration > 0) {
      const percent = Math.max(0, Math.min(100, (elapsed / duration) * 100));
      setStat('st-progress', fmtPct(percent / 100, 0) + '（' + fmtDuration(elapsed) + ' / ' + fmtDuration(duration) + '）');
      const bar = qs('#st-progress-bar', container);
      if (bar) bar.style.width = percent.toFixed(1) + '%';
    } else {
      setStat('st-progress', '手动停止');
      const bar = qs('#st-progress-bar', container);
      if (bar) bar.style.width = terminal ? '100%' : '0%';
    }

    setStat('st-users-active', fmtInt(users.active));
    setStat('st-users-target', fmtInt(users.target));
    setStat('st-users-spawned', fmtInt(users.spawned));
    setStat('st-users-stopped', fmtInt(users.stopped));

    setHTML(qs('#st-qps-current', container), html`${fmtRate(qps.current)}<small>req/s</small>`);
    setStat('st-qps-avg', fmtRate(qps.avg));
    setStat('st-qps-total', fmtInt(qps.total));
    setStat('st-qps-success', fmtInt(qps.success));
    setStat('st-qps-failure', fmtPct(qps.failure_rate));
    setStat('st-qps-errors', fmtInt(qps.target_errors) + ' / ' + fmtInt(qps.generator_errors));

    setHTML(qs('#st-tps-current', container), html`${fmtRate(tps.current)}<small>tx/s</small>`);
    setStat('st-tps-avg', fmtRate(tps.avg));
    setStat('st-tps-total', fmtInt(tps.total));
    setStat('st-tps-success', fmtInt(tps.success));
    setStat('st-tps-failure', fmtPct(tps.failure_rate));
    setStat('st-tps-errors', fmtInt(tps.target_errors) + ' / ' + fmtInt(tps.generator_errors));

    setHTML(qs('#st-req-p95', container), html`${fmtMs(requestLatency.p95_ms)}<small>P95</small>`);
    setStat('st-req-p99', fmtMs(requestLatency.p99_ms));
    setStat('st-req-p50p90', fmtMs(requestLatency.p50_ms) + ' / ' + fmtMs(requestLatency.p90_ms));
    setStat('st-req-avgmax', fmtMs(requestLatency.avg_ms) + ' / ' + fmtMs(requestLatency.max_ms));
    setStat('st-req-count', fmtInt(requestLatency.count));

    setHTML(qs('#st-tx-p95', container), html`${fmtMs(transactionLatency.p95_ms)}<small>P95</small>`);
    setStat('st-tx-p99', fmtMs(transactionLatency.p99_ms));
    setStat('st-tx-p50p90', fmtMs(transactionLatency.p50_ms) + ' / ' + fmtMs(transactionLatency.p90_ms));
    setStat('st-tx-avgmax', fmtMs(transactionLatency.avg_ms) + ' / ' + fmtMs(transactionLatency.max_ms));
    setStat('st-tx-count', fmtInt(transactionLatency.count));

    setHTML(qs('#st-health-state', container), healthBadge(generator.state));
    setStat('st-gen-cpu', fmtPct(generator.cpu, 1));
    setStat('st-gen-gc', fmtPct(generator.gc_cpu, 1));
    setStat('st-gen-sched', fmtMs(generator.sched_p99_ms));
    setStat('st-gen-goroutines', fmtInt(generator.goroutines));
    setStat(
      'st-gen-mem',
      fmtNum(generator.heap_mb, 1) + ' MB / ' + fmtNum(generator.rss_mb, 1) + ' MB',
    );

    setHTML(
      qs('#st-quality', container),
      quality.generator_limited
        ? html`<span class="badge badge-warn">生成端受限</span>`
        : html`<span class="badge badge-${healthTone(quality.health_state || generator.state)}">${fmtHealth(quality.health_state || generator.state)}</span>`,
    );
    setStat('st-preflight-count', String(Array.isArray(snapshot.preflight) ? snapshot.preflight.length : 0));
    setStat('st-script-hash', fmtShortHash(script.hash));
    setStat('st-run-id-short', fmtShortHash(snapshot.run_id || runId, 12));

    tableOnce('requests', JSON.stringify(snapshot.requests || []), () => {
      const host = qs('#requests-table', container);
      const count = qs('#requests-count', container);
      const rows = Array.isArray(snapshot.requests) ? snapshot.requests : [];
      if (host) mount(host, renderRequestsTable(rows));
      if (count) count.textContent = rows.length + ' 个请求指标';
    });
    tableOnce('transactions', JSON.stringify(snapshot.transactions || []), () => {
      const host = qs('#transactions-table', container);
      const count = qs('#transactions-count', container);
      const rows = Array.isArray(snapshot.transactions) ? snapshot.transactions : [];
      if (host) mount(host, renderTransactionsTable(rows));
      if (count) count.textContent = rows.length + ' 个事务指标';
    });
    tableOnce('errors', JSON.stringify(snapshot.errors || []), () => {
      const host = qs('#errors-table', container);
      const count = qs('#errors-count', container);
      const rows = Array.isArray(snapshot.errors) ? snapshot.errors : [];
      if (host) mount(host, renderErrorsTable(rows));
      if (count) count.textContent = rows.length + ' 类错误';
    });
    tableOnce('health-events', JSON.stringify(generator.events || []), () => {
      const host = qs('#health-events-table', container);
      if (host) mount(host, renderHealthEventsTable(generator.events));
    });

    renderBanners(snapshot);
    updateConnection(state.connection);
    updateActionButtons(snapshot);
  }

  function renderBanners(snapshot) {
    const host = qs('#run-banners', container);
    if (!host) return;
    const banners = [];
    const preflight = snapshot && Array.isArray(snapshot.preflight) ? snapshot.preflight : [];
    for (const warning of preflight) {
      const level = String(warning.level || 'warn').toLowerCase();
      banners.push({
        tone: level === 'error' || level === 'critical' ? 'danger' : level === 'info' ? 'info' : 'warn',
        title: '预检：' + (warning.message || warning.code || '警告'),
        body: warning.code ? '代码 ' + warning.code : '',
      });
    }
    for (const warning of state.warnings) {
      banners.push({
        tone: warning.level === 'critical' ? 'danger' : warning.level === 'info' ? 'info' : 'warn',
        title: '生成端健康警告',
        body: warning.message,
      });
    }
    if (snapshot) {
      const generator = snapshot.generator || {};
      const quality = snapshot.quality || {};
      if (generator.state === 'critical') {
        banners.push({
          tone: 'danger',
          title: '生成端达到临界负载，压测结果可能不可信',
          body: healthSummary(generator) + (generator.events && generator.events.length > 0 ? '；最近事件：' + fmtText(generator.events[generator.events.length - 1].reason) : ''),
        });
      } else if (generator.state === 'warn') {
        banners.push({
          tone: 'warn',
          title: '生成端负载偏高',
          body: healthSummary(generator),
        });
      }
      if (Array.isArray(quality.notes)) {
        for (const note of quality.notes) {
          banners.push({ tone: 'info', title: '质量说明', body: note });
        }
      }
      const status = snapshot.status;
      if (status === 'completed') {
        banners.push({ tone: 'info', title: '运行已完成', body: '可查看报告或导出 ZIP 归档。' });
      } else if (status === 'failed') {
        banners.push({ tone: 'danger', title: '运行失败', body: '请查看错误统计与运行日志。' });
      } else if (status === 'aborted') {
        banners.push({ tone: 'warn', title: '运行已中止', body: '中止前的统计数据仍会保留。' });
      } else if (status === 'interrupted') {
        banners.push({ tone: 'warn', title: '运行被中断', body: '进程退出或收到信号导致运行提前结束。' });
      }
    }
    const connectionState = state.connection.state;
    if (connectionState === 'reconnecting') {
      const delay = state.connection.delay ? Math.round(state.connection.delay / 1000) + 's' : '稍后';
      banners.push({ tone: 'warn', title: '实时连接中断，正在重连', body: '第 ' + (state.connection.attempt || 1) + ' 次重试，' + delay + '后重新连接；重连后会补齐缺失的采样点。' });
    } else if (connectionState === 'polling') {
      banners.push({ tone: 'info', title: '浏览器不支持 SSE，已切换为轮询模式', body: '每 2 秒拉取一次快照。' });
    } else if (connectionState === 'disconnected') {
      banners.push({ tone: 'warn', title: '实时连接中断', body: '正在尝试重新连接。' });
    }
    const markup = banners.length
      ? html`
          ${banners.map(
            (banner) => html`
              <div class="banner banner-${banner.tone}">
                <div class="banner-body">
                  <strong>${banner.title}</strong>
                  ${banner.body ? html`<span>${banner.body}</span>` : ''}
                </div>
              </div>`,
          )}`
      : html`<div></div>`;
    const signature = String(markup);
    if (signature !== state.bannerCache) {
      state.bannerCache = signature;
      host.innerHTML = signature;
    }
  }

  function updateConnection(connection) {
    const host = qs('#conn-indicator', container);
    if (!host) return;
    const stateName = connection && connection.state ? connection.state : 'connecting';
    host.className = 'conn conn-' + stateName;
    const text = host.querySelector('.conn-text');
    let label = CONNECTION_LABELS[stateName] || stateName;
    if (stateName === 'reconnecting' && connection.delay) {
      label = '重连中（' + Math.round(connection.delay / 1000) + 's）';
    }
    if (text) text.textContent = label;
  }

  function updateActionButtons(snapshot) {
    const terminal = snapshot ? isTerminalStatus(snapshot.status) : false;
    const stopButton = qs('#btn-stop', container);
    const abortButton = qs('#btn-abort', container);
    const reportLink = qs('#btn-report', container);
    const exportLink = qs('#btn-export', container);
    if (stopButton) {
      stopButton.disabled = terminal || (snapshot && snapshot.status === 'stopping');
      if (terminal) stopButton.textContent = '已结束';
    }
    if (abortButton) {
      abortButton.disabled = terminal;
      if (terminal) abortButton.textContent = '已结束';
    }
    if (reportLink) {
      reportLink.setAttribute('aria-disabled', terminal ? 'false' : 'true');
      reportLink.href = '#/report/' + encodeURIComponent(runId);
      reportLink.classList.toggle('is-disabled', !terminal);
      reportLink.title = terminal ? '查看完整报告' : '运行结束后可查看报告';
    }
    if (exportLink) {
      exportLink.setAttribute('aria-disabled', terminal ? 'false' : 'true');
      exportLink.href = exportUrl(runId);
      exportLink.classList.toggle('is-disabled', !terminal);
      exportLink.title = terminal ? '导出 ZIP' : '运行结束后可导出';
    }
  }

  function updateElapsed() {
    const host = qs('#st-elapsed', container);
    if (!host) return;
    const snapshot = state.snapshot;
    if (!snapshot) return;
    const status = snapshot.status || '';
    if (!isTerminalStatus(status) && snapshot.started_at) {
      const started = new Date(snapshot.started_at).getTime();
      if (Number.isFinite(started)) {
        const elapsed = Math.max(0, (Date.now() - started) / 1000);
        host.textContent = fmtDuration(elapsed);
        return;
      }
    }
    host.textContent = fmtDuration(snapshot.elapsed_seconds);
  }

  return () => {
    destroyed = true;
    teardown();
  };
}
