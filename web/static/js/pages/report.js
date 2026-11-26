// #/report/{id} - persisted report view: summary, charts, tables, config,
// environment and health events.

import { api, exportUrl } from '../api.js';
import { html, mount, qs, showError, showLoading } from '../dom.js';
import {
  calcFailureRate,
  fmtBool,
  fmtBytes,
  fmtDateTime,
  fmtDuration,
  fmtHealth,
  fmtInt,
  fmtMs,
  fmtNum,
  fmtPct,
  fmtRate,
  fmtScriptType,
  fmtShortHash,
  fmtSide,
  fmtStatus,
  fmtText,
  healthTone,
} from '../format.js';
import { mountRunCharts } from '../views/run-charts.js';
import {
  emptyInline,
  healthBadge,
  renderDefinitionList,
  renderErrorsTable,
  renderRequestsTable,
  renderTransactionsTable,
  statusBadge,
  typeBadge,
} from '../views.js';

function renderHealthEventsTable(events) {
  const rows = Array.isArray(events) ? events.slice(-100).reverse() : [];
  if (rows.length === 0) return emptyInline('暂无健康事件');
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>时间</th><th>状态</th><th>原因</th><th>指标</th></tr></thead>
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

function renderPreflightTable(warnings) {
  const rows = Array.isArray(warnings) ? warnings : [];
  if (rows.length === 0) return emptyInline('预检未发现问题');
  return html`
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>级别</th><th>代码</th><th>信息</th></tr></thead>
        <tbody>
          ${rows.map(
            (warning) => html`
              <tr>
                <td><span class="badge badge-${String(warning.level || 'warn').toLowerCase() === 'error' ? 'danger' : 'warn'}">${fmtText(warning.level, 'warn')}</span></td>
                <td class="mono">${fmtText(warning.code)}</td>
                <td>${fmtText(warning.message)}</td>
              </tr>`,
          )}
        </tbody>
      </table>
    </div>`;
}

function renderHeaders(headers) {
  if (!headers || typeof headers !== 'object') return emptyInline('未设置自定义 headers');
  const entries = Object.entries(headers);
  if (entries.length === 0) return emptyInline('未设置自定义 headers');
  return renderDefinitionList(
    entries.map(([key, value]) => ({ label: key, value: fmtText(value), mono: true })),
  );
}

function renderVariables(variables) {
  if (!variables || typeof variables !== 'object') return emptyInline('未设置 variables');
  const entries = Object.entries(variables);
  if (entries.length === 0) return emptyInline('未设置 variables');
  return renderDefinitionList(entries.map(([key, value]) => ({ label: key, value: fmtText(value), mono: true })));
}

export function reportPage(container, ctx) {
  const runId = ctx.params.id || '';
  const signal = ctx.signal;
  let destroyed = false;
  let charts = null;

  showLoading(container, '加载报告…');
  load();

  async function load() {
    if (destroyed) return;
    showLoading(container, '加载报告…');
    try {
      const report = await api.report(runId, { signal });
      if (destroyed || signal.aborted) return;
      render(report || {});
    } catch (error) {
      if (destroyed || (error && error.name === 'AbortError')) return;
      showError(container, error, load);
    }
  }

  function destroyCharts() {
    if (charts) {
      charts.destroy();
      charts = null;
    }
  }

  function render(report) {
    destroyCharts();
    const snapshot = report || {};
    const config = snapshot.config || {};
    const http = config.http || {};
    const users = snapshot.users || {};
    const qps = snapshot.qps || {};
    const tps = snapshot.tps || {};
    const latency = snapshot.latency || {};
    const requestLatency = latency.request || {};
    const transactionLatency = latency.transaction || {};
    const generator = snapshot.generator || {};
    const quality = snapshot.quality || {};
    const environment = report.environment || {};
    const script = snapshot.script || {};
    const title = snapshot.name || script.name || runId;

    mount(
      container,
      html`
        <div class="page report-page">
          <div class="page-head">
            <div>
              <a class="back-link" href="#/history">← 历史记录</a>
              <h1>${title}</h1>
              <div class="run-meta">
                <span class="mono">${runId}</span>
                <span class="meta-sep">·</span>
                <span>${fmtScriptType(script.type)}</span>
                <span class="meta-sep">·</span>
                <span>开始于 ${fmtDateTime(snapshot.started_at)}</span>
                ${snapshot.finished_at ? html`<span class="meta-sep">·</span><span>结束于 ${fmtDateTime(snapshot.finished_at)}</span>` : ''}
                <span class="meta-sep">·</span>
                ${statusBadge(snapshot.status)}
              </div>
            </div>
            <div class="page-head-actions">
              <a class="btn btn-primary" href="${exportUrl(runId)}" download>导出 ZIP</a>
              <a class="btn btn-ghost" href="#/runs/${encodeURIComponent(runId)}">实时看板</a>
              <a class="btn btn-ghost" href="#/history">返回历史</a>
            </div>
          </div>

          <div id="report-banners">
            ${
              quality.generator_limited
                ? html`<div class="banner banner-warn"><div class="banner-body"><strong>生成端受限</strong><span>本次运行的生成端资源不足，结果可能低估目标系统容量。</span></div></div>`
                : ''
            }
            ${
              quality.health_state === 'critical'
                ? html`<div class="banner banner-danger"><div class="banner-body"><strong>生成端健康状态：临界</strong><span>结果的可信度较低，建议降低并发或提高压测机资源后重跑。</span></div></div>`
                : ''
            }
            ${
              snapshot.status && snapshot.status !== 'completed'
                ? html`<div class="banner banner-warn"><div class="banner-body"><strong>运行状态：${fmtStatus(snapshot.status)}</strong><span>报告包含截至运行结束时的统计。</span></div></div>`
                : ''
            }
            ${(Array.isArray(quality.notes) ? quality.notes : []).map(
              (note) => html`<div class="banner banner-info"><div class="banner-body"><strong>质量说明</strong><span>${note}</span></div></div>`,
            )}
          </div>

          <section class="stat-grid" aria-label="报告汇总">
            <article class="stat-card">
              <header class="stat-card-label">QPS <span class="stat-card-hint">请求 / 秒</span></header>
              <div class="stat-value">${fmtRate(qps.avg)}<small>平均</small></div>
              <div class="stat-rows">
                <div class="stat-row"><span>请求总量</span><b class="mono">${fmtInt(qps.total)}</b></div>
                <div class="stat-row"><span>成功数</span><b class="mono">${fmtInt(qps.success)}</b></div>
                <div class="stat-row"><span>失败率</span><b class="mono">${fmtPct(qps.failure_rate)}</b></div>
                <div class="stat-row"><span>目标错误 / 生成端</span><b class="mono">${fmtInt(qps.target_errors)} / ${fmtInt(qps.generator_errors)}</b></div>
              </div>
            </article>

            <article class="stat-card">
              <header class="stat-card-label">TPS <span class="stat-card-hint">事务 / 秒</span></header>
              <div class="stat-value">${fmtRate(tps.avg)}<small>平均</small></div>
              <div class="stat-rows">
                <div class="stat-row"><span>事务总量</span><b class="mono">${fmtInt(tps.total)}</b></div>
                <div class="stat-row"><span>成功数</span><b class="mono">${fmtInt(tps.success)}</b></div>
                <div class="stat-row"><span>失败率</span><b class="mono">${fmtPct(tps.failure_rate)}</b></div>
                <div class="stat-row"><span>目标错误 / 生成端</span><b class="mono">${fmtInt(tps.target_errors)} / ${fmtInt(tps.generator_errors)}</b></div>
              </div>
            </article>

            <article class="stat-card">
              <header class="stat-card-label">请求延迟</header>
              <div class="stat-value">${fmtMs(requestLatency.p95_ms)}<small>P95</small></div>
              <div class="stat-rows">
                <div class="stat-row"><span>P50 / P90</span><b class="mono">${fmtMs(requestLatency.p50_ms)} / ${fmtMs(requestLatency.p90_ms)}</b></div>
                <div class="stat-row"><span>P99</span><b class="mono">${fmtMs(requestLatency.p99_ms)}</b></div>
                <div class="stat-row"><span>平均 / 最大</span><b class="mono">${fmtMs(requestLatency.avg_ms)} / ${fmtMs(requestLatency.max_ms)}</b></div>
                <div class="stat-row"><span>样本数</span><b class="mono">${fmtInt(requestLatency.count)}</b></div>
              </div>
            </article>

            <article class="stat-card">
              <header class="stat-card-label">事务延迟</header>
              <div class="stat-value">${fmtMs(transactionLatency.p95_ms)}<small>P95</small></div>
              <div class="stat-rows">
                <div class="stat-row"><span>P50 / P90</span><b class="mono">${fmtMs(transactionLatency.p50_ms)} / ${fmtMs(transactionLatency.p90_ms)}</b></div>
                <div class="stat-row"><span>P99</span><b class="mono">${fmtMs(transactionLatency.p99_ms)}</b></div>
                <div class="stat-row"><span>平均 / 最大</span><b class="mono">${fmtMs(transactionLatency.avg_ms)} / ${fmtMs(transactionLatency.max_ms)}</b></div>
                <div class="stat-row"><span>样本数</span><b class="mono">${fmtInt(transactionLatency.count)}</b></div>
              </div>
            </article>

            <article class="stat-card">
              <header class="stat-card-label">运行信息</header>
              <div class="stat-value">${fmtDuration(snapshot.elapsed_seconds)}<small>时长</small></div>
              <div class="stat-rows">
                <div class="stat-row"><span>目标 VU</span><b class="mono">${fmtInt(users.target)}</b></div>
                <div class="stat-row"><span>已生成 / 停止</span><b class="mono">${fmtInt(users.spawned)} / ${fmtInt(users.stopped)}</b></div>
                <div class="stat-row"><span>脚本哈希</span><b class="mono">${fmtShortHash(script.hash, 12)}</b></div>
                <div class="stat-row"><span>报告版本</span><b class="mono">${fmtInt(report.schema_version)}</b></div>
              </div>
            </article>

            <article class="stat-card">
              <header class="stat-card-label">生成端健康</header>
              <div class="stat-value">${healthBadge(generator.state)}</div>
              <div class="stat-rows">
                <div class="stat-row"><span>CPU / GC</span><b class="mono">${fmtPct(generator.cpu, 1)} / ${fmtPct(generator.gc_cpu, 1)}</b></div>
                <div class="stat-row"><span>调度 P99</span><b class="mono">${fmtMs(generator.sched_p99_ms)}</b></div>
                <div class="stat-row"><span>Goroutines</span><b class="mono">${fmtInt(generator.goroutines)}</b></div>
                <div class="stat-row"><span>Heap / RSS</span><b class="mono">${fmtNum(generator.heap_mb, 1)} / ${fmtNum(generator.rss_mb, 1)} MB</b></div>
              </div>
            </article>
          </section>

          <section class="card chart-section">
            <header class="card-head">
              <h2>时间序列</h2>
              <span class="card-head-hint">${Array.isArray(snapshot.series) ? snapshot.series.length : 0} 个采样点</span>
            </header>
            <div class="chart-grid" id="report-chart-grid"></div>
          </section>

          <section class="card">
            <header class="card-head"><h2>请求统计</h2><span class="card-head-hint">${Array.isArray(snapshot.requests) ? snapshot.requests.length : 0} 个指标</span></header>
            ${renderRequestsTable(snapshot.requests)}
          </section>
          <section class="card">
            <header class="card-head"><h2>事务统计</h2><span class="card-head-hint">${Array.isArray(snapshot.transactions) ? snapshot.transactions.length : 0} 个指标</span></header>
            ${renderTransactionsTable(snapshot.transactions)}
          </section>
          <section class="card">
            <header class="card-head"><h2>错误统计</h2><span class="card-head-hint">${Array.isArray(snapshot.errors) ? snapshot.errors.length : 0} 类错误</span></header>
            ${renderErrorsTable(snapshot.errors)}
          </section>

          <div class="layout-2col">
            <section class="card">
              <header class="card-head"><h2>运行配置</h2></header>
              ${renderDefinitionList([
                { label: '运行名称', value: fmtText(config.name) },
                { label: '脚本', value: fmtText(script.name) + '（' + fmtScriptType(script.type) + '）' },
                { label: '脚本 ID', value: fmtText(script.id), mono: true },
                { label: '脚本哈希', value: fmtText(script.hash), mono: true },
                { label: 'base_url', value: fmtText(config.base_url), mono: true },
                { label: 'users', value: fmtInt(config.users), mono: true },
                { label: 'spawn_rate', value: fmtNum(config.spawn_rate, 2) + ' VU/s', mono: true },
                { label: 'duration_seconds', value: fmtInt(config.duration_seconds), mono: true },
                { label: 'think_time_ms', value: config.think_time_ms ? fmtInt(config.think_time_ms.min_ms) + ' – ' + fmtInt(config.think_time_ms.max_ms) + ' ms' : '脚本内定义', mono: true },
                { label: 'seed', value: fmtText(config.seed), mono: true },
              ])}
              <h3 class="sub-heading">HTTP 选项</h3>
              ${renderDefinitionList([
                { label: 'timeout_ms', value: fmtInt(http.timeout_ms), mono: true },
                { label: 'connect_timeout_ms', value: fmtInt(http.connect_timeout_ms), mono: true },
                { label: 'max_conns_per_host', value: fmtInt(http.max_conns_per_host), mono: true },
                { label: 'follow_redirects', value: fmtBool(http.follow_redirects) },
                { label: 'http2', value: fmtBool(http.http2) },
                { label: 'tls_insecure_skip_verify', value: fmtBool(http.tls_insecure_skip_verify) },
              ])}
              <h3 class="sub-heading">自定义 Headers</h3>
              ${renderHeaders(http.headers)}
              <h3 class="sub-heading">Variables</h3>
              ${renderVariables(config.variables)}
            </section>

            <section class="card">
              <header class="card-head"><h2>运行环境</h2></header>
              ${renderDefinitionList([
                { label: '主机名', value: fmtText(environment.hostname), mono: true },
                { label: '操作系统', value: fmtText(environment.os) + ' / ' + fmtText(environment.arch), mono: true },
                { label: 'CPU', value: fmtInt(environment.cpus) + ' 核', mono: true },
                { label: 'Go 版本', value: fmtText(environment.go_version), mono: true },
                { label: 'gostress 版本', value: fmtText(environment.gostress_version), mono: true },
                { label: '采集时间', value: fmtDateTime(environment.started_at) },
              ])}
              <h3 class="sub-heading">系统限制</h3>
              ${
                environment.limits && typeof environment.limits === 'object'
                  ? renderDefinitionList(
                      Object.entries(environment.limits).map(([key, value]) => ({ label: key, value: fmtText(value), mono: true })),
                    )
                  : emptyInline('未记录系统限制')
              }
              <h3 class="sub-heading">预检警告</h3>
              ${renderPreflightTable(snapshot.preflight)}
            </section>
          </div>

          <section class="card">
            <header class="card-head"><h2>健康事件</h2><span class="card-head-hint">状态变化与临界记录</span></header>
            ${renderHealthEventsTable(generator.events)}
          </section>

          ${
            report.script_content
              ? html`
                  <section class="card">
                    <header class="card-head"><h2>运行脚本快照</h2><span class="card-head-hint">当次运行使用的脚本内容</span></header>
                    <details class="script-snapshot">
                      <summary>展开脚本内容（${report.script_content.length} 字符）</summary>
                      <pre class="code-block">${report.script_content}</pre>
                    </details>
                  </section>`
              : ''
          }
        </div>`,
    );

    charts = mountRunCharts(qs('#report-chart-grid', container));
    if (charts) charts.update(Array.isArray(snapshot.series) ? snapshot.series : []);
    document.title = title + ' · 报告 · gostress';
  }

  return () => {
    destroyed = true;
    destroyCharts();
    document.title = 'gostress · 压测控制台';
  };
}
