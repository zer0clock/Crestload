// #/runs/{id} — live run dashboard: KPI strip, business charts, generator
// host charts, tabbed detail tables and stop/abort controls.

import { api, exportUrl } from '../api.js';
import {
  RUN_BUSINESS_CHARTS,
  RUN_SYSTEM_CHARTS,
  lastSystemPoint,
  liveSystemSnapshot,
  runBaseMs,
  runBusinessRows,
  runSystemRows,
  syncChartRows,
  withTargetUsers,
} from '../chart-data.js';
import { ChartGroup, GaugeChart, LineChart } from '../chart.js';
import {
  confirmDialog,
  escapeHTML,
  html,
  mount,
  qs,
  qsa,
  setBusy,
  showError,
  showLoading,
  showToast,
} from '../dom.js';
import {
  fmtDateTime,
  fmtDuration,
  fmtInt,
  fmtMB,
  fmtMount,
  fmtMs,
  fmtNum,
  fmtPct,
  fmtPctShort,
  fmtRate,
  fmtScriptType,
  fmtStatus,
  fmtText,
  healthTone,
  statusTone,
} from '../format.js';
import { icon } from '../icons.js';
import { isTerminalStatus, RunLive } from '../live.js';
import {
  healthBadge,
  renderErrorsTable,
  renderHealthTab,
  renderRequestsTable,
  renderTransactionsTable,
  statusBadge,
} from '../views.js';

const TABS = [
  { id: 'requests', label: '请求' },
  { id: 'transactions', label: '事务' },
  { id: 'errors', label: '错误' },
  { id: 'health', label: '健康' },
];

export function runPage(container, ctx) {
  const signal = ctx.signal;
  const runId = ctx.params && ctx.params.id ? ctx.params.id : '';
  let destroyed = false;
  let snapshot = null;
  let charts = null;
  let chartMap = new Map();
  let gauge = null;
  let live = null;
  let activeTab = 'requests';
  let rendered = false;
  let chartBaseMs = 0;

  showLoading(container, '正在读取运行快照…', 'GET /api/v1/runs/' + runId + '?series=600');
  load();

  async function load() {
    try {
      const snap = await api.run(runId, 600, { signal });
      if (destroyed || signal.aborted) return;
      if (!snap || !snap.run_id) {
        showError(container, new Error('运行不存在或已被删除'), () => ctx.navigate('/history'));
        return;
      }
      snapshot = snap;
      renderPage(snap);
      startLive();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(container, error, load);
    }
  }

  function startLive() {
    live = new RunLive(
      runId,
      {
        onSnapshot: (snap, meta) => {
          if (destroyed || !snap) return;
          applySnapshot(snap, meta);
        },
        onPoint: (point) => {
          if (destroyed || !point) return;
          applyPoint(point);
        },
        onConnection: (state) => setConn(state),
        onDone: () => {
          setConn({ state: 'done' });
          window.dispatchEvent(new CustomEvent('app:active-run-changed'));
        },
        onError: () => setConn({ state: 'reconnecting' }),
        onWarning: (warning) => {
          if (warning && warning.message) showToast(warning.message, 'warn');
        },
      },
      { backfillSeries: 600 },
    );
    live.start();
  }

  function applySnapshot(snap, meta) {
    const previousStatus = snapshot ? snapshot.status : '';
    snapshot = snap;
    if (!rendered) {
      renderPage(snap);
      return;
    }
    if (previousStatus !== snap.status) updateHeader(snap);
    updateKpis(snap);
    updateHeaderMeta(snap);
    updateBanners(snap);
    updateTabs(snap);
    updateSystemSummary(snap);
    updateChartsFromSnapshot(snap);
    if (isTerminalStatus(snap.status)) setConn({ state: 'done', status: snap.status });
    if (meta && meta.backfill) setConn({ state: 'live' });
  }

  function applyPoint(point) {
    if (!snapshot) return;
    const config = snapshot.config || {};
    const bizRow = runBusinessRows([point], chartBaseMs)[0];
    if (bizRow) {
      bizRow.target_users = Number(config.users) || 0;
      for (const descriptor of RUN_BUSINESS_CHARTS) {
        const chart = chartMap.get('biz-' + descriptor.id);
        if (chart) chart.appendRow(bizRow);
      }
    }
    if (point.system) {
      const sysRow = runSystemRows([{ t: point.t, system: point.system }], chartBaseMs)[0];
      if (sysRow) {
        for (const descriptor of RUN_SYSTEM_CHARTS) {
          const chart = chartMap.get('sys-' + descriptor.id);
          if (chart) chart.appendRow(sysRow);
        }
      }
      if (gauge) gauge.setValue(Number(point.system.data_disk_used_percent) * 100);
      const processNode = qs('#run-process', container);
      if (processNode && snapshot.generator && snapshot.generator.system) {
        renderProcess(snapshot.generator.system);
      }
    }
  }

  function renderPage(snap) {
    rendered = true;
    const config = snap.config || {};
    const baseMs = runBaseMs(snap);
    chartBaseMs = baseMs;
    mount(
      container,
      html`
        <div class="page page-run">
          <div class="run-head">
            <div class="run-title-row">
              <h1 class="run-title" id="run-title">${fmtText(snap.name, snap.run_id)}</h1>
              <span id="run-status">${statusBadge(snap.status)}</span>
              <span class="conn conn-connecting" id="run-conn">连接中</span>
              <div class="run-actions" id="run-actions"></div>
            </div>
            <div class="run-meta" id="run-meta"></div>
          </div>

          <div id="run-banners"></div>

          <div class="kpi-grid" id="run-kpis">${kpiMarkup(snap)}</div>

          <section class="card">
            <div class="section-title">
              <h2>业务实时</h2>
              <span class="section-hint">1 秒采样 · 时间轴为运行时长</span>
            </div>
            <div class="chart-grid" id="business-charts">
              ${RUN_BUSINESS_CHARTS.map(
                (descriptor) => html`
                  <article class="chart-card">
                    <header class="chart-card-head">
                      <span class="chart-card-title">${descriptor.title}</span>
                      <span class="chart-card-hint">${descriptor.hint}</span>
                    </header>
                    <div class="chart-legend" data-legend="biz-${descriptor.id}"></div>
                    <div class="chart-canvas" data-chart="biz-${descriptor.id}" role="img" aria-label="${descriptor.title}实时趋势图"></div>
                  </article>`,
              )}
            </div>
          </section>

          <section class="card">
            <div class="section-title">
              <h2>压测机实时</h2>
              <span class="section-hint">整机指标包含同机被测服务；进程指标仅 gostress 自身</span>
            </div>
            <div id="system-notice"></div>
            <div class="chart-grid" id="system-charts">
              ${RUN_SYSTEM_CHARTS.map(
                (descriptor) => html`
                  <article class="chart-card">
                    <header class="chart-card-head">
                      <span class="chart-card-title">${descriptor.title}</span>
                      <span class="chart-card-hint">${descriptor.hint}</span>
                    </header>
                    <div class="chart-legend" data-legend="sys-${descriptor.id}"></div>
                    <div class="chart-canvas" data-chart="sys-${descriptor.id}" role="img" aria-label="${descriptor.title}实时趋势图"></div>
                  </article>`,
              )}
              <article class="chart-card">
                <header class="chart-card-head">
                  <span class="chart-card-title">数据盘使用率</span>
                  <span class="chart-card-hint">DataDir 所在卷</span>
                </header>
                <div class="gauge-canvas" data-gauge="run-disk" role="img" aria-label="数据盘使用率仪表盘"></div>
                <div class="gauge-meta" id="run-gauge-meta"></div>
              </article>
              <article class="chart-card">
                <header class="chart-card-head">
                  <span class="chart-card-title">进程资源</span>
                  <span class="chart-card-hint">RSS / Heap / Goroutine</span>
                </header>
                <div class="process-grid" id="run-process"></div>
              </article>
            </div>
          </section>

          <section class="card tabs-card">
            <div class="tabs" role="tablist" id="run-tabs"></div>
            <div id="run-tab-panel" role="tabpanel"></div>
          </section>
        </div>`,
    );

    createCharts(snap, baseMs);
    updateHeader(snap);
    updateKpis(snap);
    updateHeaderMeta(snap);
    updateBanners(snap);
    updateTabs(snap);
    updateSystemSummary(snap);
    updateChartsFromSnapshot(snap, true);
    bindActions(snap);
    bindTabs();
  }

  function kpiMarkup(snap) {
    const qps = snap.qps || {};
    const tps = snap.tps || {};
    const latency = snap.latency || {};
    const users = snap.users || {};
    return html`
      ${kpiCard('qps', 'QPS', fmtNum(qps.current, 1), 'req/s', '平均 ' + fmtNum(qps.avg, 1))}
      ${kpiCard('tps', 'TPS', fmtNum(tps.current, 1), 'txn/s', '平均 ' + fmtNum(tps.avg, 1))}
      ${kpiCard('failure', '失败率', fmtPct(qps.failure_rate), '', '目标错误 ' + fmtInt(qps.target_errors) + ' · 生成端 ' + fmtInt(qps.generator_errors), failureTone(qps.failure_rate))}
      ${kpiCard('p95', 'P95 请求延迟', fmtMs(latency.request && latency.request.p95_ms), '', 'P99 ' + fmtMs(latency.request && latency.request.p99_ms))}
      ${kpiCard('vu', '并发用户', fmtInt(isTerminalStatus(snap.status) ? users.target || config.users || 0 : users.active), '/ ' + fmtInt(users.target), '已生成 ' + fmtInt(users.spawned) + ' · 已停止 ' + fmtInt(users.stopped))}
      ${kpiCard('elapsed', '运行时长', fmtDuration(snap.elapsed_seconds), '', elapsedHint(snap))}`;
  }

  function kpiCard(key, label, value, unit, sub, tone) {
    return html`
      <article class="kpi-card ${tone ? 'kpi-tone-' + tone : ''}">
        <div class="kpi-label"><span>${label}</span></div>
        <div class="kpi-value"><span id="kpi-${key}">${value}</span>${unit ? html`<span class="kpi-unit">${unit}</span>` : ''}</div>
        <div class="kpi-sub" id="kpi-${key}-sub">${sub || ''}</div>
      </article>`;
  }

  function failureTone(failureRate) {
    const value = Number(failureRate) || 0;
    if (value >= 0.05) return 'danger';
    if (value >= 0.01) return 'warn';
    return 'ok';
  }

  function elapsedHint(snap) {
    const config = snap.config || {};
    const target = Number(config.duration_seconds) || 0;
    if (target > 0) return '目标 ' + fmtDuration(target);
    return '手动停止';
  }

  function createCharts(snap, baseMs) {
    if (charts) charts.destroy();
    charts = new ChartGroup();
    chartMap = new Map();
    for (const descriptor of RUN_BUSINESS_CHARTS) {
      const hostEl = qs('[data-chart="biz-' + descriptor.id + '"]', container);
      if (!hostEl) continue;
      const legendEl = qs('[data-legend="biz-' + descriptor.id + '"]', container);
      const chart = new LineChart(hostEl, {
        unit: descriptor.unit,
        xMode: 'clock',
        xBaseMs: baseMs,
        series: descriptor.series,
        legendEl,
        maxPoints: 900,
        yMax: descriptor.unit === 'pct' ? 100 : undefined,
        ariaLabel: descriptor.title,
      });
      charts.add(chart);
      chartMap.set('biz-' + descriptor.id, chart);
    }
    for (const descriptor of RUN_SYSTEM_CHARTS) {
      const hostEl = qs('[data-chart="sys-' + descriptor.id + '"]', container);
      if (!hostEl) continue;
      const legendEl = qs('[data-legend="sys-' + descriptor.id + '"]', container);
      const chart = new LineChart(hostEl, {
        unit: descriptor.unit,
        xMode: 'clock',
        xBaseMs: baseMs,
        series: descriptor.series,
        legendEl,
        maxPoints: 900,
        yMax: descriptor.unit === 'pct' ? 100 : undefined,
        ariaLabel: descriptor.title,
      });
      charts.add(chart);
      chartMap.set('sys-' + descriptor.id, chart);
    }
    const gaugeHost = qs('[data-gauge="run-disk"]', container);
    if (gaugeHost) {
      gauge = new GaugeChart(gaugeHost, { warnAt: 90, dangerAt: 95 });
      charts.add(gauge);
    }
  }

  function updateHeader(snap) {
    const statusNode = qs('#run-status', container);
    if (statusNode) statusNode.innerHTML = String(statusBadge(snap.status));
    const actions = qs('#run-actions', container);
    if (actions) actions.innerHTML = String(renderActions(snap));
    bindActions(snap);
  }

  function renderActions(snap) {
    const active = snap.status === 'starting' || snap.status === 'running' || snap.status === 'stopping';
    const stopping = snap.status === 'stopping';
    return html`
      <a class="btn btn-ghost btn-sm" href="#/report/${encodeURIComponent(snap.run_id)}">${icon('file', 15)} 报告</a>
      <a class="btn btn-ghost btn-sm" href="${exportUrl(snap.run_id)}" download>${icon('download', 15)} 导出</a>
      ${
        active
          ? html`
            <button type="button" class="btn btn-ghost btn-sm" id="btn-stop" ${stopping ? 'disabled' : ''}>${icon('stop', 15)} ${stopping ? '停止中…' : '停止'}</button>
            <button type="button" class="btn btn-danger-ghost btn-sm" id="btn-abort">${icon('abort', 15)} 中止</button>`
          : html`<a class="btn btn-ghost btn-sm" href="#/history">返回历史</a>`
      }`;
  }

  function bindActions(snap) {
    const stop = qs('#btn-stop', container);
    if (stop && !stop.dataset.bound) {
      stop.dataset.bound = '1';
      stop.addEventListener('click', async () => {
        const ok = await confirmDialog({
          title: '停止压测',
          message: '停止后将不再启动新的 VU，等待在途请求结束后生成报告。确定停止吗？',
          confirmText: '停止',
        });
        if (!ok) return;
        setBusy(stop, true, '停止中…');
        try {
          await api.stopRun(snap.run_id);
          showToast('已发送停止指令', 'success');
        } catch (error) {
          showToast('停止失败：' + (error.message || '未知错误'), 'error');
          setBusy(stop, false);
        }
      });
    }
    const abort = qs('#btn-abort', container);
    if (abort && !abort.dataset.bound) {
      abort.dataset.bound = '1';
      abort.addEventListener('click', async () => {
        const ok = await confirmDialog({
          title: '中止压测',
          message: '中止会立即取消在途请求并结束本次运行，已采集的数据仍会保留。确定中止吗？',
          confirmText: '中止',
          danger: true,
        });
        if (!ok) return;
        setBusy(abort, true, '中止中…');
        try {
          await api.abortRun(snap.run_id);
          showToast('已发送中止指令', 'warn');
        } catch (error) {
          showToast('中止失败：' + (error.message || '未知错误'), 'error');
          setBusy(abort, false);
        }
      });
    }
  }

  function updateHeaderMeta(snap) {
    const node = qs('#run-meta', container);
    if (!node) return;
    const config = snap.config || {};
    const script = snap.script || {};
    const meta = [
      ['terminal', script.name || snap.run_id, script.type ? fmtScriptType(script.type) : ''],
      ['clock', '开始 ' + fmtDateTime(snap.started_at), snap.finished_at ? '结束 ' + fmtDateTime(snap.finished_at) : ''],
      ['cpu', 'VU ' + fmtInt(config.users) + ' · 启动速率 ' + fmtNum(config.spawn_rate, 1) + '/s', ''],
      ['network', fmtText(config.base_url, '脚本默认 base_url'), ''],
    ];
    node.innerHTML = String(
      html`${meta.map(
        ([iconName, primary, secondary], index) => html`
          ${index > 0 ? html`<span class="meta-sep">·</span>` : ''}
          <span class="meta-item">${icon(iconName, 13)} ${primary}${secondary ? html` <span class="muted">（${secondary}）</span>` : ''}</span>`,
      )}`,
    );
  }

  function updateKpis(snap) {
    const qps = snap.qps || {};
    const tps = snap.tps || {};
    const latency = snap.latency || {};
    const users = snap.users || {};
    patchText('#kpi-qps', fmtNum(qps.current, 1));
    patchText('#kpi-qps-sub', '平均 ' + fmtNum(qps.avg, 1));
    patchText('#kpi-tps', fmtNum(tps.current, 1));
    patchText('#kpi-tps-sub', '平均 ' + fmtNum(tps.avg, 1));
    patchText('#kpi-failure', fmtPct(qps.failure_rate));
    patchText('#kpi-failure-sub', '目标错误 ' + fmtInt(qps.target_errors) + ' · 生成端 ' + fmtInt(qps.generator_errors));
    patchText('#kpi-p95', fmtMs(latency.request && latency.request.p95_ms));
    patchText('#kpi-p95-sub', 'P99 ' + fmtMs(latency.request && latency.request.p99_ms));
    const config = snap.config || {};
    const vuValue = isTerminalStatus(snap.status) ? users.target || config.users || 0 : users.active;
    patchText('#kpi-vu', fmtInt(vuValue));
    patchText('#kpi-vu-sub', '目标 ' + fmtInt(users.target) + ' · 已停止 ' + fmtInt(users.stopped));
    patchText('#kpi-elapsed', fmtDuration(snap.elapsed_seconds));
    patchText('#kpi-elapsed-sub', elapsedHint(snap));
    const failureCard = qs('#kpi-failure', container);
    if (failureCard) {
      const card = failureCard.closest('.kpi-card');
      if (card) {
        card.classList.remove('kpi-tone-ok', 'kpi-tone-warn', 'kpi-tone-danger');
        card.classList.add('kpi-tone-' + failureTone(qps.failure_rate));
      }
    }
  }

  function updateBanners(snap) {
    const node = qs('#run-banners', container);
    if (!node) return;
    const banners = [];
    const generator = snap.generator || {};
    const quality = snap.quality || {};
    const preflight = Array.isArray(snap.preflight) ? snap.preflight : [];
    if (quality.generator_limited) {
      banners.push(html`
        <div class="banner banner-danger">
          <div class="banner-body">
            <strong>压测机资源受限</strong>
            <span>本次结果可能低估目标容量。${Array.isArray(quality.notes) ? quality.notes.join('；') : ''}</span>
          </div>
        </div>`);
    } else if (generator.state === 'critical') {
      banners.push(html`
        <div class="banner banner-danger">
          <div class="banner-body"><strong>生成端健康临界</strong><span>请降低并发或检查压测机资源；当前结果可能不可信。</span></div>
        </div>`);
    } else if (generator.state === 'warn') {
      banners.push(html`
        <div class="banner banner-warn">
          <div class="banner-body"><strong>生成端健康警告</strong><span>压测机出现资源压力，请关注系统指标。</span></div>
        </div>`);
    }
    if (snap.status === 'stopping') {
      banners.push(html`<div class="banner banner-info"><div class="banner-body"><strong>正在停止</strong><span>等待在途请求结束并生成报告。</span></div></div>`);
    }
    for (const warning of preflight) {
      const level = String(warning.level || 'warn').toLowerCase();
      const tone = level === 'info' ? 'info' : level === 'error' || level === 'critical' ? 'danger' : 'warn';
      const title = tone === 'info' ? '预检信息' : tone === 'danger' ? '预检错误' : '预检警告';
      banners.push(html`
        <div class="banner banner-${tone}">
          <div class="banner-body"><strong>${title}</strong><span>${fmtText(warning.message, warning.code)}</span></div>
        </div>`);
    }
    node.innerHTML = String(html`${banners}`);
  }

  function updateTabs(snap) {
    const tabNode = qs('#run-tabs', container);
    if (tabNode) {
      const counts = {
        requests: Array.isArray(snap.requests) ? snap.requests.length : 0,
        transactions: Array.isArray(snap.transactions) ? snap.transactions.length : 0,
        errors: Array.isArray(snap.errors) ? snap.errors.length : 0,
      };
      tabNode.innerHTML = String(
        html`${TABS.map(
          (tab) => html`
            <button type="button" class="tab" role="tab" data-tab="${tab.id}" aria-selected="${activeTab === tab.id ? 'true' : 'false'}" aria-controls="run-tab-panel">
              ${tab.label}${counts[tab.id] !== undefined ? html`<span class="tab-count">${fmtInt(counts[tab.id])}</span>` : ''}
            </button>`,
        )}`,
      );
    }
    renderActiveTab(snap);
  }

  function renderActiveTab(snap) {
    const panel = qs('#run-tab-panel', container);
    if (!panel) return;
    const scrollState = captureTableScroll(panel);
    let content;
    if (activeTab === 'requests') content = renderRequestsTable(snap.requests);
    else if (activeTab === 'transactions') content = renderTransactionsTable(snap.transactions);
    else if (activeTab === 'errors') content = renderErrorsTable(snap.errors);
    else content = renderHealthTab(snap);
    mount(panel, content);
    restoreTableScroll(panel, scrollState);
  }

  function captureTableScroll(panel) {
    return Array.from(panel.querySelectorAll('.table-wrap')).map((node) => ({
      left: node.scrollLeft,
      top: node.scrollTop,
    }));
  }

  function restoreTableScroll(panel, state) {
    const nodes = panel.querySelectorAll('.table-wrap');
    state.forEach((entry, index) => {
      const node = nodes[index];
      if (!node) return;
      node.scrollLeft = entry.left;
      node.scrollTop = entry.top;
    });
  }

  function bindTabs() {
    const tabNode = qs('#run-tabs', container);
    if (!tabNode || tabNode.dataset.bound) return;
    tabNode.dataset.bound = '1';
    tabNode.addEventListener('click', (event) => {
      const button = event.target instanceof Element ? event.target.closest('[data-tab]') : null;
      if (!button) return;
      const tab = button.getAttribute('data-tab');
      if (!tab || tab === activeTab) return;
      activeTab = tab;
      for (const node of qsa('#run-tabs .tab', container)) {
        node.setAttribute('aria-selected', node.getAttribute('data-tab') === activeTab ? 'true' : 'false');
      }
      if (snapshot) renderActiveTab(snapshot);
    });
  }

  function updateSystemSummary(snap) {
    const system = liveSystemSnapshot(snap);
    const point = lastSystemPoint(snap);
    const notice = qs('#system-notice', container);
    const hasSystem = Boolean(system || point);
    if (notice) {
      if (!hasSystem) {
        const old = isTerminalStatus(snap.status);
        notice.innerHTML = String(
          html`<div class="old-data-notice">${icon('info', 15)} ${old ? '旧版本运行未采集压测机系统数据，本节无可用图表。' : '等待压测机首个采样点（约 1 秒）…'}</div>`,
        );
      } else {
        notice.innerHTML = '';
      }
    }
    if (gauge) {
      const dataDisk = (system && system.data_disk) || {};
      const used = Number(dataDisk.used_percent);
      gauge.setValue(Number.isFinite(used) ? used * 100 : point ? Number(point.data_disk_used_percent) * 100 : null);
    }
    const gaugeMeta = qs('#run-gauge-meta', container);
    if (gaugeMeta) {
      const dataDisk = (system && system.data_disk) || {};
      gaugeMeta.innerHTML = String(
        html`
          <div class="gauge-meta-row"><span>挂载点</span><b title="${escapeHTML(fmtText(dataDisk.mount, ''))}">${fmtMount(dataDisk.mount)}</b></div>
          <div class="gauge-meta-row"><span>已用</span><b>${fmtMB(dataDisk.used_mb)}</b></div>
          <div class="gauge-meta-row"><span>剩余</span><b>${fmtMB(dataDisk.free_mb)}</b></div>`,
      );
    }
    if (system) renderProcess(system);
  }

  function renderProcess(system) {
    const node = qs('#run-process', container);
    if (!node) return;
    const processInfo = system.process || {};
    node.innerHTML = String(
      html`
        ${processItem('RSS', fmtMB(processInfo.rss_mb), '常驻内存')}
        ${processItem('Heap', fmtMB(processInfo.heap_mb), 'Go 堆')}
        ${processItem('Goroutine', fmtInt(processInfo.goroutines), '协程数')}
        ${processItem('进程 CPU', fmtPctShort(processInfo.cpu_percent), '单进程')}
        ${processItem('整机 CPU', fmtPctShort(system.cpu && system.cpu.total), '含同机服务')}
        ${processItem('整机内存', fmtPctShort(system.memory && system.memory.used_percent), '含同机服务')}`,
    );
  }

  function processItem(label, value, hint) {
    return html`<div class="process-item"><div class="process-label">${label}</div><div class="process-value">${value}</div><div class="process-hint">${hint}</div></div>`;
  }

  function updateChartsFromSnapshot(snap, initial) {
    if (!charts || !snapshot) return;
    const config = snap.config || {};
    const target = Number(config.users) || 0;
    const bizRows = withTargetUsers(runBusinessRows(snap.series, chartBaseMs), target);
    const sysRows = runSystemRows(snap.series, chartBaseMs);
    for (const descriptor of RUN_BUSINESS_CHARTS) {
      const chart = chartMap.get('biz-' + descriptor.id);
      if (!chart) continue;
      if (initial) chart.setRows(bizRows);
      else syncChartRows(chart, bizRows);
    }
    for (const descriptor of RUN_SYSTEM_CHARTS) {
      const chart = chartMap.get('sys-' + descriptor.id);
      if (!chart) continue;
      if (initial) chart.setRows(sysRows);
      else syncChartRows(chart, sysRows);
    }
  }

  function patchText(selector, text) {
    const node = qs(selector, container);
    if (node) node.textContent = text === null || text === undefined ? '' : String(text);
  }

  function setConn(state) {
    const node = qs('#run-conn', container);
    if (!node) return;
    const labels = {
      live: '实时',
      connecting: '连接中',
      reconnecting: '重连中',
      disconnected: '已断开',
      polling: '轮询中',
      done: '已结束',
      closed: '已结束',
    };
    const classes = {
      live: 'conn conn-live',
      connecting: 'conn conn-connecting',
      reconnecting: 'conn conn-reconnecting',
      disconnected: 'conn conn-disconnected',
      polling: 'conn conn-polling',
      done: 'conn conn-done',
      closed: 'conn conn-done',
    };
    node.className = classes[state.state] || 'conn';
    node.textContent = labels[state.state] || '连接中';
  }

  return () => {
    destroyed = true;
    if (live) live.stop();
    live = null;
    if (charts) charts.destroy();
    charts = null;
    chartMap = new Map();
    gauge = null;
  };
}
