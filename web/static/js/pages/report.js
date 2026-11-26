// #/report/{id} — static report: KPIs, business + generator-host charts,
// tabbed tables, run configuration, environment and script snapshot.

import { api, exportUrl } from '../api.js';
import {
  RUN_BUSINESS_CHARTS,
  RUN_SYSTEM_CHARTS,
  lastSystemPoint,
  runBaseMs,
  runBusinessRows,
  runSystemRows,
  withTargetUsers,
} from '../chart-data.js';
import { ChartGroup, GaugeChart, LineChart } from '../chart.js';
import {
  escapeHTML,
  html,
  mount,
  qs,
  showError,
  showLoading,
} from '../dom.js';
import {
  fmtBool,
  fmtDateTime,
  fmtDuration,
  fmtInt,
  fmtMB,
  fmtMount,
  fmtMs,
  fmtNum,
  fmtPct,
  fmtPctShort,
  fmtScriptType,
  fmtText,
  fmtUptime,
} from '../format.js';
import { icon } from '../icons.js';
import { isTerminalStatus } from '../live.js';
import {
  renderDefinitionList,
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

export function reportPage(container, ctx) {
  const signal = ctx.signal;
  const runId = ctx.params && ctx.params.id ? ctx.params.id : '';
  let destroyed = false;
  let report = null;
  let charts = null;
  let activeTab = 'requests';
  let rendered = false;

  showLoading(container, '正在读取报告…', 'GET /api/v1/runs/' + runId + '/report');
  load();

  async function load() {
    try {
      const data = await api.report(runId, { signal });
      if (destroyed || signal.aborted) return;
      if (!data || !data.run_id) {
        showError(container, new Error('报告不存在或已被删除'), () => ctx.navigate('/history'));
        return;
      }
      report = data;
      renderPage(data);
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(container, error, load);
    }
  }

  function renderPage(data) {
    rendered = true;
    const environment = data.environment || {};
    const config = data.config || {};
    const system = data.generator && data.generator.system ? data.generator.system : null;
    const hasSystem = Boolean(system || lastSystemPoint(data));
    const baseMs = runBaseMs(data);
    mount(
      container,
      html`
        <div class="page page-report">
          <div class="report-head">
            <div>
              <div class="run-title-row">
                <h1 class="run-title">${fmtText(data.name, data.run_id)}</h1>
                ${statusBadge(data.status)}
                ${data.quality && data.quality.generator_limited ? html`<span class="badge badge-warn">生成端受限</span>` : ''}
              </div>
              <div class="run-meta">
                <span class="meta-item">${icon('clock', 13)} 开始 ${fmtDateTime(data.started_at)}</span>
                <span class="meta-sep">·</span>
                <span class="meta-item">结束 ${fmtDateTime(data.finished_at)}</span>
                <span class="meta-sep">·</span>
                <span class="meta-item">时长 ${fmtDuration(data.elapsed_seconds)}</span>
                <span class="meta-sep">·</span>
                <span class="meta-item mono">${data.run_id}</span>
              </div>
            </div>
            <div class="report-actions">
              <a class="btn btn-ghost btn-sm" href="#/history">${icon('history', 15)} 历史</a>
              <a class="btn btn-ghost btn-sm" href="#/runs/${encodeURIComponent(data.run_id)}">${icon('activity', 15)} 实时视图</a>
              <a class="btn btn-ghost btn-sm" href="${exportUrl(data.run_id)}" download>${icon('download', 15)} 导出 ZIP</a>
              <button type="button" class="btn btn-ghost btn-sm" id="btn-print">${icon('file', 15)} 打印</button>
            </div>
          </div>

          <div id="report-banners"></div>
          <div class="kpi-grid" id="report-kpis">${kpiMarkup(data)}</div>

          <section class="card">
            <div class="section-title"><h2>业务汇总</h2><span class="section-hint">静态图表 · 时间轴为运行时长</span></div>
            <div class="chart-grid" id="report-business-charts">
              ${RUN_BUSINESS_CHARTS.map(
                (descriptor) => html`
                  <article class="chart-card">
                    <header class="chart-card-head">
                      <span class="chart-card-title">${descriptor.title}</span>
                      <span class="chart-card-hint">${descriptor.hint}</span>
                    </header>
                    <div class="chart-legend" data-legend="biz-${descriptor.id}"></div>
                    <div class="chart-canvas" data-chart="biz-${descriptor.id}" role="img" aria-label="${descriptor.title}趋势图"></div>
                  </article>`,
              )}
            </div>
          </section>

          <section class="card">
            <div class="section-title"><h2>压测机系统</h2><span class="section-hint">整机指标包含同机被测服务</span></div>
            ${
              hasSystem
                ? html`<div class="chart-grid" id="report-system-charts">
                    ${RUN_SYSTEM_CHARTS.map(
                      (descriptor) => html`
                        <article class="chart-card">
                          <header class="chart-card-head">
                            <span class="chart-card-title">${descriptor.title}</span>
                            <span class="chart-card-hint">${descriptor.hint}</span>
                          </header>
                          <div class="chart-legend" data-legend="sys-${descriptor.id}"></div>
                          <div class="chart-canvas" data-chart="sys-${descriptor.id}" role="img" aria-label="${descriptor.title}趋势图"></div>
                        </article>`,
                    )}
                    <article class="chart-card">
                      <header class="chart-card-head"><span class="chart-card-title">数据盘使用率</span><span class="chart-card-hint">DataDir 所在卷</span></header>
                      <div class="gauge-canvas" data-gauge="report-disk" role="img" aria-label="数据盘使用率仪表盘"></div>
                      <div class="gauge-meta" id="report-gauge-meta"></div>
                    </article>
                    <article class="chart-card">
                      <header class="chart-card-head"><span class="chart-card-title">进程资源</span><span class="chart-card-hint">gostress 进程</span></header>
                      <div class="process-grid" id="report-process"></div>
                    </article>
                  </div>`
                : html`<div class="old-data-notice">${icon('info', 15)} 旧版本报告未采集压测机系统数据（v1.0 无 host monitoring），本节不可用；其余业务数据不受影响。</div>`
            }
          </section>

          <section class="card tabs-card">
            <div class="tabs" role="tablist" id="report-tabs">
              ${TABS.map(
                (tab) => html`<button type="button" class="tab" role="tab" data-tab="${tab.id}" aria-selected="${activeTab === tab.id ? 'true' : 'false'}" aria-controls="report-tab-panel">${tab.label}<span class="tab-count" id="report-tab-count-${tab.id}">0</span></button>`,
              )}
            </div>
            <div id="report-tab-panel" role="tabpanel"></div>
          </section>

          <section class="card">
            <header class="card-head"><div><h2>运行配置</h2><span class="card-head-hint">POST /api/v1/runs 的 RunConfig</span></div></header>
            <div class="report-config-grid">
              <div>${renderDefinitionList(runConfigPairs(config))}</div>
              <div>${renderDefinitionList(environmentPairs(environment))}</div>
            </div>
          </section>

          ${
            data.script_content
              ? html`
                <section class="card">
                  <details class="script-details">
                    <summary>脚本快照（${fmtText(data.script && data.script.name, 'script')} · ${fmtScriptType(data.script && data.script.type)}）</summary>
                    <pre class="script-pre">${data.script_content}</pre>
                  </details>
                </section>`
              : ''
          }
        </div>`,
    );

    createCharts(data, baseMs);
    updateKpis(data);
    updateBanners(data);
    updateTabs(data);
    bindTabs();
    const printButton = qs('#btn-print', container);
    if (printButton) printButton.addEventListener('click', () => window.print());
  }

  function kpiMarkup(data) {
    const qps = data.qps || {};
    const tps = data.tps || {};
    const latency = data.latency || {};
    const users = data.users || {};
    const config = data.config || {};
    const failureTone = (Number(qps.failure_rate) || 0) >= 0.05 ? 'danger' : (Number(qps.failure_rate) || 0) >= 0.01 ? 'warn' : 'ok';
    return html`
      ${kpiCard('qps', 'QPS', fmtNum(qps.current, 1), 'req/s', '平均 ' + fmtNum(qps.avg, 1))}
      ${kpiCard('tps', 'TPS', fmtNum(tps.current, 1), 'txn/s', '平均 ' + fmtNum(tps.avg, 1))}
      ${kpiCard('failure', '失败率', fmtPct(qps.failure_rate), '', '目标错误 ' + fmtInt(qps.target_errors) + ' · 生成端 ' + fmtInt(qps.generator_errors), failureTone)}
      ${kpiCard('p95', 'P95 请求延迟', fmtMs(latency.request && latency.request.p95_ms), '', 'P99 ' + fmtMs(latency.request && latency.request.p99_ms))}
      ${kpiCard('vu', '并发用户', fmtInt(isTerminalStatus(data.status) ? users.target || config.users || 0 : users.active), '/ ' + fmtInt(users.target || config.users), '已生成 ' + fmtInt(users.spawned))}
      ${kpiCard('elapsed', '运行时长', fmtDuration(data.elapsed_seconds), '', Number(config.duration_seconds) ? '目标 ' + fmtDuration(config.duration_seconds) : '手动停止')}`;
  }

  function kpiCard(key, label, value, unit, sub, tone) {
    return html`
      <article class="kpi-card ${tone ? 'kpi-tone-' + tone : ''}">
        <div class="kpi-label"><span>${label}</span></div>
        <div class="kpi-value"><span>${value}</span>${unit ? html`<span class="kpi-unit">${unit}</span>` : ''}</div>
        <div class="kpi-sub">${sub || ''}</div>
      </article>`;
  }

  function createCharts(data, baseMs) {
    if (charts) charts.destroy();
    charts = new ChartGroup();
    const target = Number((data.config || {}).users) || 0;
    const bizRows = withTargetUsers(runBusinessRows(data.series, baseMs), target);
    const sysRows = runSystemRows(data.series, baseMs);
    for (const descriptor of RUN_BUSINESS_CHARTS) {
      const hostEl = qs('[data-chart="biz-' + descriptor.id + '"]', container);
      if (!hostEl) continue;
      const chart = new LineChart(hostEl, {
        unit: descriptor.unit,
        xMode: 'clock',
        xBaseMs: baseMs,
        series: descriptor.series,
        legendEl: qs('[data-legend="biz-' + descriptor.id + '"]', container),
        maxPoints: 900,
        yMax: descriptor.unit === 'pct' ? 100 : undefined,
        ariaLabel: descriptor.title,
      });
      chart.setRows(bizRows);
      charts.add(chart);
    }
    for (const descriptor of RUN_SYSTEM_CHARTS) {
      const hostEl = qs('[data-chart="sys-' + descriptor.id + '"]', container);
      if (!hostEl) continue;
      const chart = new LineChart(hostEl, {
        unit: descriptor.unit,
        xMode: 'clock',
        xBaseMs: baseMs,
        series: descriptor.series,
        legendEl: qs('[data-legend="sys-' + descriptor.id + '"]', container),
        maxPoints: 900,
        yMax: descriptor.unit === 'pct' ? 100 : undefined,
        ariaLabel: descriptor.title,
      });
      chart.setRows(sysRows);
      charts.add(chart);
    }
    const gaugeHost = qs('[data-gauge="report-disk"]', container);
    const system = data.generator && data.generator.system ? data.generator.system : null;
    if (gaugeHost) {
      const point = lastSystemPoint(data);
      const used = system && system.data_disk ? Number(system.data_disk.used_percent) * 100 : point ? Number(point.data_disk_used_percent) * 100 : null;
      const gauge = new GaugeChart(gaugeHost, { warnAt: 90, dangerAt: 95, value: Number.isFinite(used) ? used : null });
      charts.add(gauge);
    }
    const gaugeMeta = qs('#report-gauge-meta', container);
    if (gaugeMeta) {
      const disk = (system && system.data_disk) || {};
      gaugeMeta.innerHTML = String(
        html`
          <div class="gauge-meta-row"><span>挂载点</span><b title="${escapeHTML(fmtText(disk.mount, ''))}">${fmtMount(disk.mount)}</b></div>
          <div class="gauge-meta-row"><span>已用</span><b>${fmtMB(disk.used_mb)}</b></div>
          <div class="gauge-meta-row"><span>剩余</span><b>${fmtMB(disk.free_mb)}</b></div>`,
      );
    }
    const processNode = qs('#report-process', container);
    if (processNode) {
      const processInfo = (system && system.process) || {};
      processNode.innerHTML = String(
        html`
          ${processItem('RSS', fmtMB(processInfo.rss_mb))}
          ${processItem('Heap', fmtMB(processInfo.heap_mb))}
          ${processItem('Goroutine', fmtInt(processInfo.goroutines))}
          ${processItem('进程 CPU', fmtPctShort(processInfo.cpu_percent))}
          ${processItem('整机 CPU', fmtPctShort(system && system.cpu && system.cpu.total))}
          ${processItem('整机内存', fmtPctShort(system && system.memory && system.memory.used_percent))}`,
      );
    }
  }

  function processItem(label, value) {
    return html`<div class="process-item"><div class="process-label">${label}</div><div class="process-value">${value}</div></div>`;
  }

  function updateKpis(data) {
    /* static: values were rendered inline */
  }

  function updateBanners(data) {
    const node = qs('#report-banners', container);
    if (!node) return;
    const banners = [];
    const quality = data.quality || {};
    if (quality.generator_limited) {
      banners.push(html`
        <div class="banner banner-danger">
          <div class="banner-body">
            <strong>压测机资源受限，结果可能低估目标容量</strong>
            <span>${Array.isArray(quality.notes) ? quality.notes.map((note) => escapeHTML(note)).join('；') : ''}</span>
          </div>
        </div>`);
    }
    const preflight = Array.isArray(data.preflight) ? data.preflight : [];
    for (const warning of preflight) {
      const level = String(warning.level || 'warn').toLowerCase();
      const tone = level === 'info' ? 'info' : level === 'error' || level === 'critical' ? 'danger' : 'warn';
      const title = tone === 'info' ? '预检信息' : tone === 'danger' ? '预检错误' : '预检警告';
      banners.push(html`<div class="banner banner-${tone}"><div class="banner-body"><strong>${title}</strong><span>${fmtText(warning.message, warning.code)}</span></div></div>`);
    }
    if (!isTerminalStatus(data.status)) {
      banners.push(html`<div class="banner banner-info"><div class="banner-body"><strong>运行尚未结束</strong><span>报告为当前快照，最终结果可能变化。</span></div></div>`);
    }
    node.innerHTML = String(html`${banners}`);
  }

  function updateTabs(data) {
    const counts = {
      requests: Array.isArray(data.requests) ? data.requests.length : 0,
      transactions: Array.isArray(data.transactions) ? data.transactions.length : 0,
      errors: Array.isArray(data.errors) ? data.errors.length : 0,
    };
    for (const [key, value] of Object.entries(counts)) {
      const node = qs('#report-tab-count-' + key, container);
      if (node) node.textContent = fmtInt(value);
    }
    renderActiveTab(data);
  }

  function renderActiveTab(data) {
    const panel = qs('#report-tab-panel', container);
    if (!panel) return;
    let content;
    if (activeTab === 'requests') content = renderRequestsTable(data.requests);
    else if (activeTab === 'transactions') content = renderTransactionsTable(data.transactions);
    else if (activeTab === 'errors') content = renderErrorsTable(data.errors);
    else content = renderHealthTab(data);
    mount(panel, content);
  }

  function bindTabs() {
    const tabNode = qs('#report-tabs', container);
    if (!tabNode) return;
    tabNode.addEventListener('click', (event) => {
      const button = event.target instanceof Element ? event.target.closest('[data-tab]') : null;
      if (!button) return;
      const tab = button.getAttribute('data-tab');
      if (!tab || tab === activeTab) return;
      activeTab = tab;
      for (const node of tabNode.querySelectorAll('.tab')) {
        node.setAttribute('aria-selected', node.getAttribute('data-tab') === activeTab ? 'true' : 'false');
      }
      if (report) renderActiveTab(report);
    });
  }

  function runConfigPairs(config) {
    const http = config.http || {};
    const think = config.think_time_ms;
    const variables = config.variables && typeof config.variables === 'object' ? Object.entries(config.variables) : [];
    return [
      { label: '运行名称', value: fmtText(config.name, '—') },
      { label: '脚本', value: fmtText((report.script && report.script.name) || config.script_id) },
      { label: 'base_url', value: fmtText(config.base_url, '脚本默认'), mono: true },
      { label: '并发用户', value: fmtInt(config.users) },
      { label: '启动速率', value: fmtNum(config.spawn_rate, 1) + ' VU/s' },
      { label: '持续时间', value: fmtInt(config.duration_seconds) + ' s' },
      { label: '思考时间', value: think ? fmtInt(think.min_ms) + ' – ' + fmtInt(think.max_ms) + ' ms' : '脚本内定义' },
      { label: '请求超时', value: fmtInt(http.timeout_ms) + ' ms' },
      { label: '连接超时', value: fmtInt(http.connect_timeout_ms) + ' ms' },
      { label: '每主机连接', value: fmtInt(http.max_conns_per_host) },
      { label: '跟随重定向', value: fmtBool(http.follow_redirects) },
      { label: 'HTTP/2', value: fmtBool(http.http2) },
      { label: '跳过 TLS 校验', value: fmtBool(http.tls_insecure_skip_verify) },
      { label: 'seed', value: fmtText(config.seed) },
      { label: '变量', value: variables.length ? variables.map(([key, value]) => key + '=' + value).join(', ') : '—' },
    ];
  }

  function environmentPairs(environment) {
    const limits = environment.limits && typeof environment.limits === 'object' ? Object.entries(environment.limits) : [];
    return [
      { label: '主机名', value: fmtText(environment.hostname), mono: true },
      { label: '操作系统', value: fmtText(environment.os) + ' / ' + fmtText(environment.arch), mono: true },
      { label: 'CPU', value: fmtText(environment.cpu_model, '—') + ' · ' + fmtInt(environment.cpus) + ' 核' },
      { label: '内存', value: fmtMB(environment.memory_total_mb) },
      { label: '内核', value: fmtText(environment.kernel_version, '—'), mono: true },
      { label: 'Uptime', value: fmtUptime(environment.uptime_seconds) },
      { label: 'Go 版本', value: fmtText(environment.go_version), mono: true },
      { label: 'gostress', value: fmtText(environment.gostress_version), mono: true },
      { label: '开始时间', value: fmtDateTime(environment.started_at) },
      ...limits.map(([key, value]) => ({ label: '限制 · ' + key, value: value, mono: true })),
    ];
  }

  return () => {
    destroyed = true;
    if (charts) charts.destroy();
    charts = null;
  };
}
