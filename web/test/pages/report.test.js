import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import {
  click,
  installApi,
  makeCtx,
  renderPage,
  setupPageDom,
  teardownPage,
} from '../helpers/page-harness.js';
import { RUN_REPORT } from '../helpers/fixtures.js';
import { reportPage } from '../../static/js/pages/report.js';

let clock;
let api;
let cleanup;
let navigations;

function reportPayload(overrides) {
  return Object.assign({}, RUN_REPORT, overrides || {});
}

function render(report, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi([
    [/\/api\/v1\/runs\/r1\/report$/, report],
  ]);
  const ctx = makeCtx({ path: '/report/r1', params: { id: options.id || 'r1' } });
  navigations = ctx.navigations;
  cleanup = renderPage(reportPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('report renders KPIs, charts, tabs, config and environment', async () => {
  await render(reportPayload());
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /live demo/);
  assert.match(main.textContent, /QPS/);
  assert.match(main.textContent, /失败率/);
  assert.match(main.textContent, /业务汇总/);
  assert.match(main.textContent, /压测机系统/);
  assert.match(main.textContent, /运行配置/);
  assert.match(main.textContent, /ws:\/\/127\.0\.0\.1:8080/);
  assert.match(main.textContent, /数据盘使用率/);
  assert.match(main.textContent, /进程资源/);
  assert.match(main.textContent, /脚本快照/);
  assert.equal(document.querySelectorAll('#report-business-charts .chart-canvas').length, 4);
  assert.equal(document.querySelectorAll('#report-system-charts .chart-canvas').length, 4);
  assert.equal(document.querySelectorAll('.chart-legend-item').length, 15);
  assert.match(document.getElementById('report-tab-panel').textContent, /GET \/health/);
  assert.match(document.getElementById('report-tab-count-requests').textContent, /1/);
  assert.equal(document.querySelector('[data-tab="requests"]').getAttribute('aria-selected'), 'true');
  assert.equal(document.getElementById('report-gauge-meta').textContent.includes('/var/…/data'), true);
  assert.equal(document.querySelector('#report-process').textContent.includes('RSS'), true);
});

test('report tabs switch between requests, transactions, errors and health', async () => {
  await render(reportPayload());
  const tabs = document.getElementById('report-tabs');
  click(tabs.querySelector('[data-tab="transactions"]'));
  assert.match(document.getElementById('report-tab-panel').textContent, /browse/);
  assert.equal(tabs.querySelector('[data-tab="transactions"]').getAttribute('aria-selected'), 'true');
  click(tabs.querySelector('[data-tab="errors"]'));
  assert.match(document.getElementById('report-tab-panel').textContent, /http_status/);
  click(tabs.querySelector('[data-tab="health"]'));
  assert.match(document.getElementById('report-tab-panel').textContent, /生成端健康/);
  click(tabs.querySelector('[data-tab="requests"]'));
  assert.match(document.getElementById('report-tab-panel').textContent, /GET \/health/);
  click(tabs.querySelector('[data-tab="requests"]'));
  click(tabs);
  assert.match(document.getElementById('report-tab-panel').textContent, /GET \/health/);
});

test('report renders banners for limited generators and preflight levels', async () => {
  await render(reportPayload({
    status: 'running',
    quality: { generator_limited: true, health_state: 'critical', notes: ['note <x>', 'second'] },
    preflight: [
      { level: 'info', message: 'info message' },
      { level: 'error', message: 'error message' },
      { level: 'warn', code: 'warn_code' },
      { message: 'default level' },
    ],
    config: { duration_seconds: 0, users: 0 },
    users: { active: 10, target: 0, spawned: 5 },
  }));
  const banners = document.getElementById('report-banners');
  assert.match(banners.textContent, /资源受限/);
  assert.match(banners.textContent, /预检信息/);
  assert.match(banners.textContent, /预检错误/);
  assert.match(banners.textContent, /预检警告/);
  assert.match(banners.textContent, /运行尚未结束/);
  assert.match(banners.textContent, /note <x>/);
  assert.match(document.getElementById('report-kpis').textContent, /手动停止/);
});

test('report handles old data without host system metrics', async () => {
  await render(reportPayload({
    generator: { state: 'ok', system: null },
    series: [{ t: 1, qps: 1 }],
    quality: null,
    preflight: null,
    environment: {},
    config: {},
    script_content: '',
    requests: null,
    transactions: null,
    errors: null,
  }));
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /旧版本报告未采集压测机系统数据/);
  assert.doesNotMatch(main.textContent, /脚本快照/);
  assert.match(document.getElementById('report-tab-panel').textContent, /暂无请求统计/);
  assert.match(document.getElementById('report-tab-count-requests').textContent, /0/);
});

test('report falls back to the last system point for the data-disk gauge', async () => {
  await render(reportPayload({
    generator: { state: 'ok' },
    series: [{ t: 1, qps: 1, system: { data_disk_used_percent: 0.55, system_cpu: 0.1 } }],
  }));
  assert.match(document.getElementById('app-main').textContent, /旧版本|数据盘使用率/);
  assert.match(document.getElementById('report-gauge-meta').textContent, /—/);
});

test('report shows an error state and navigates away for missing reports', async () => {
  await render({ __error: 'report down' });
  assert.match(document.getElementById('app-main').textContent, /加载失败/);
  click(document.querySelector('[data-role="retry"]'));
  await clock.flush();
  assert.ok(api.calls.length >= 2);

  await render({});
  assert.match(document.getElementById('app-main').textContent, /报告不存在/);
  click(document.querySelector('[data-role="retry"]'));
  await clock.flush();
  assert.deepEqual(navigations[0], ['/history', undefined]);
});

test('report print button calls window.print', async () => {
  await render(reportPayload());
  click(document.getElementById('btn-print'));
  assert.equal(window.__printed, 1);
});

test('report cleans up charts on teardown', async () => {
  await render(reportPayload());
  const chartsBefore = window.__crestload.charts.length;
  assert.ok(chartsBefore >= 9);
  cleanup();
  cleanup = null;
  assert.equal(window.__crestload.charts.length, 0);
});

test('report runs without ECharts installed', async () => {
  clock = installClock();
  setupPageDom();
  window.__crestload.charts = [];
  delete window.echarts;
  api = installApi([[/\/api\/v1\/runs\/r1\/report$/, reportPayload()]]);
  const ctx = makeCtx({ path: '/report/r1', params: { id: 'r1' } });
  cleanup = renderPage(reportPage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /图表库未加载/);
});
test('report tolerates a minimal payload and optional sections', async () => {
  await render({ run_id: 'r1', status: 'running' });
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /运行配置/);
  assert.equal(document.querySelectorAll('#report-business-charts .chart-canvas').length, 4);
  assert.match(main.textContent, /旧版本报告未采集压测机系统数据/);
  assert.match(main.textContent, /暂无请求统计/);
  await render({ run_id: 'r1', status: 'completed', qps: { failure_rate: 0.02 }, users: { target: 0 }, config: { users: 0 } });
  assert.ok(document.querySelector('.kpi-tone-warn'));
  await render({ run_id: 'r1', status: 'failed', qps: { failure_rate: 0.06 }, users: { target: 0 }, config: { users: 25 } });
  assert.ok(document.querySelector('.kpi-tone-danger'));
  assert.match(document.getElementById('report-kpis').textContent, /25\/ 25/);
});

test('report renders think time, variables, script and limited notes variants', async () => {
  await render(reportPayload({
    script: null,
    config: {
      script_id: 's9',
      think_time_ms: { min_ms: 5, max_ms: 9 },
      variables: { a: 1, b: 'x' },
      duration_seconds: 0,
      users: 0,
      http: {},
    },
    quality: { generator_limited: true, notes: 'not-an-array' },
    users: { active: 1, target: 0 },
  }));
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /s9/);
  assert.match(main.textContent, /5 – 9 ms/);
  assert.match(main.textContent, /a=1, b=x/);
  assert.match(document.getElementById('report-banners').textContent, /资源受限/);
});

test('report handles fetch aborts, teardown during load and empty params', async () => {
  await render({ __abort: true });
  assert.match(document.getElementById('app-main').textContent, /正在读取报告/);

  clock = installClock();
  setupPageDom();
  let release;
  api = installApi([[/\/report$/, () => new Promise((resolve) => {
    release = resolve;
  })]]);
  const ctx = makeCtx({ path: '/report/r1', params: {} });
  cleanup = renderPage(reportPage, document.getElementById('app-main'), ctx.ctx);
  assert.match(document.getElementById('app-main').textContent, /runs\/\/report/);
  cleanup();
  cleanup = null;
  release(new Response(JSON.stringify(reportPayload()), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  clock = installClock();
  setupPageDom();
  api = installApi([[/\/report$/, reportPayload()]]);
  const ctx2 = makeCtx({ path: '/report', params: {} });
  cleanup = renderPage(reportPage, document.getElementById('app-main'), ctx2.ctx);
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /live demo/);
});

test('report tab panel removal and text-node clicks are ignored', async () => {
  await render(reportPayload());
  const tabs = document.getElementById('report-tabs');
  const label = tabs.querySelector('[data-tab="transactions"]');
  label.firstChild && label.firstChild.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  document.getElementById('report-tab-panel').remove();
  click(tabs.querySelector('[data-tab="errors"]'));
  assert.equal(document.getElementById('report-tab-panel'), null);
});
test('report gauge handles an empty system snapshot', async () => {
  await render(reportPayload({
    generator: { state: 'ok', system: {} },
    series: [{ t: 1, qps: 1 }],
  }));
  assert.match(document.getElementById('report-gauge-meta').textContent, /—/);
});
test('report renders insight cards and advanced tables', async () => {
  await render(
    reportPayload({
      validity: { ok: false, reasons: ['生成端 CPU 受限'] },
      steady: { points: 20, qps: 42.5, p95_request_ms: 88, from_seconds: 10, target_errors: 0 },
      capacity: { qps: 40, users: 8, sustained_seconds: 30, slo: { p95_ms: 100 } },
      groups: [{ name: 'checkout', requests: 10, qps: 2, p95_ms: 30, failure_rate: 0.01, transactions: 5, tps: 1 }],
      status_codes: [{ code: 200, count: 9 }, { code: 500, count: 1 }],
      target_metrics: {
        url: 'http://prom',
        summary: [{ name: 'target_cpu', min: 0.4, mean: 0.5, max: 0.6, last: 0.55, samples: 3 }],
        samples: [{}, {}, {}],
        errors: 0,
      },
    }),
  );
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /结果有效性/);
  assert.match(main.textContent, /结论受限/);
  assert.match(main.textContent, /稳态 QPS/);
  assert.match(main.textContent, /容量估算/);
  assert.match(main.textContent, /目标侧指标/);
  assert.match(main.textContent, /指标分组/);
  assert.match(main.textContent, /状态码分布/);
  assert.match(main.textContent, /checkout/);
  assert.match(main.textContent, /target_cpu/);
  assert.ok(document.getElementById('report-insights'));
  assert.equal(document.querySelectorAll('.advanced-card').length, 3);
});
