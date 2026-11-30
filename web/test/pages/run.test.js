import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setHidden } from '../helpers/env.js';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import {
  click,
  installApi,
  makeCtx,
  renderPage,
  setupPageDom,
  teardownPage,
} from '../helpers/page-harness.js';
import { installEventSource, removeEventSource } from '../helpers/live-fakes.js';
import { RUN_SNAPSHOT } from '../helpers/fixtures.js';
import { runPage } from '../../static/js/pages/run.js';

let clock;
let api;
let cleanup;
let sources;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  if (options.noEventSource) removeEventSource();
  else sources = installEventSource();
  api = installApi(routes || [
    [/\/api\/v1\/runs\/r1\?series=600/, RUN_SNAPSHOT],
    [/\/api\/v1\/runs\/r1\/stop$/, {}],
    [/\/api\/v1\/runs\/r1\/abort$/, {}],
  ]);
  const ctx = makeCtx({ path: '/runs/r1', params: { id: 'r1' } });
  cleanup = renderPage(runPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  removeEventSource();
  teardownPage();
  restoreClock();
});

test('run page renders KPIs, charts, tabs and stream', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /live demo/);
  assert.match(main.textContent, /业务实时/);
  assert.match(main.textContent, /压测机实时/);
  assert.equal(document.querySelectorAll('#business-charts .chart-canvas').length, 4);
  assert.equal(document.querySelectorAll('#system-charts .chart-canvas').length, 4);
  assert.match(document.getElementById('kpi-qps').textContent, /120.5/);
  assert.match(document.getElementById('kpi-failure').textContent, /2\.00%/);
  assert.match(document.getElementById('run-tabs').textContent, /请求/);
  assert.match(document.getElementById('run-tab-panel').textContent, /GET \/health/);
  assert.equal(sources.instances[0].url, '/api/v1/runs/r1/stream');
  assert.equal(document.getElementById('run-conn').textContent, '实时');
  assert.match(document.querySelector('#run-actions').textContent, /停止/);
  assert.match(document.getElementById('run-meta').textContent, /开始/);
  assert.match(document.getElementById('run-meta').textContent, /ws:\/\/127\.0\.0\.1:8080/);
  assert.match(document.getElementById('run-banners').textContent, /资源受限/);
  assert.match(document.getElementById('run-banners').textContent, /预检警告/);
  assert.match(document.getElementById('run-gauge-meta').textContent, /\/var\/…\/data/);
  assert.match(document.getElementById('run-process').textContent, /RSS/);
});

test('run live events update KPIs, charts, tabs and connection state', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  assert.equal(document.getElementById('run-conn').textContent, '实时');
  live.emit('snapshot', Object.assign({}, RUN_SNAPSHOT, { status: 'running', qps: { current: 99, avg: 90, failure_rate: 0.3, target_errors: 1, generator_errors: 2 } }));
  assert.equal(document.getElementById('kpi-qps').textContent, '99');
  assert.match(document.querySelector('#kpi-failure').closest('.kpi-card').className, /kpi-tone-danger/);
  live.emit('point', { t: 5, qps: 50, tps: 5, system: { data_disk_used_percent: 0.42, system_cpu: 0.4 } });
  live.emit('state', { status: 'running' });
  live.emit('warning', { message: 'stream warning' });
  await clock.flush();
  const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('stream warning')));
  live.emitRaw('point', 'null');
  live.emitRaw('warning', 'null');
  live.emit('done', { status: 'completed' });
  await clock.flush();
  assert.equal(document.getElementById('run-conn').textContent, '已结束');
  const doneEvent = sources.instances[0];
  assert.equal(doneEvent.closed, true);
});

test('run tabs switch between data tables', async () => {
  await boot();
  const tabs = document.getElementById('run-tabs');
  click(tabs.querySelector('[data-tab="transactions"]'));
  assert.match(document.getElementById('run-tab-panel').textContent, /browse/);
  click(tabs.querySelector('[data-tab="errors"]'));
  assert.match(document.getElementById('run-tab-panel').textContent, /http_status/);
  click(tabs.querySelector('[data-tab="health"]'));
  assert.match(document.getElementById('run-tab-panel').textContent, /生成端健康/);
  click(tabs.querySelector('[data-tab="requests"]'));
  click(tabs);
  assert.match(document.getElementById('run-tab-panel').textContent, /GET \/health/);
});

test('run stop and abort buttons confirm and call the API', async () => {
  await boot();
  click(document.getElementById('btn-stop'));
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /停止压测/);
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
  assert.equal(document.querySelector('dialog.modal'), null);

  click(document.getElementById('btn-stop'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  assert.ok(api.calls.some((call) => call.url.includes('/runs/r1/stop') && call.method === 'POST'));

  click(document.getElementById('btn-abort'));
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /中止压测/);
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
  assert.equal(document.querySelector('dialog.modal'), null);
  click(document.getElementById('btn-abort'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  assert.ok(api.calls.some((call) => call.url.includes('/runs/r1/abort') && call.method === 'POST'));
});

test('run stop/abort failures show toasts', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/runs\/r1\?series=600/, RUN_SNAPSHOT],
    [/\/api\/v1\/runs\/r1\/stop$/, { __error: 'stop failed' }],
    [/\/api\/v1\/runs\/r1\/abort$/, {}],
  ]);
  click(document.getElementById('btn-stop'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  let toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('停止失败')));

  api.setRoutes([
    [/\/api\/v1\/runs\/r1\?series=600/, RUN_SNAPSHOT],
    [/\/api\/v1\/runs\/r1\/stop$/, { __error: 'stop failed' }],
    [/\/api\/v1\/runs\/r1\/abort$/, { __error: 'abort failed' }],
  ]);
  click(document.getElementById('btn-abort'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('中止失败')));
});

test('run page shows error state and retries for missing snapshots', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, { __error: 'snapshot down' }]]);
  assert.match(document.getElementById('app-main').textContent, /加载失败/);
  click(document.querySelector('[data-role="retry"]'));
  await clock.flush();

  await boot([[/\/api\/v1\/runs\/r1\?series=600/, {}]]);
  assert.match(document.getElementById('app-main').textContent, /运行不存在/);
});

test('run page renders terminal runs with finish state and limited banners', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, Object.assign({}, RUN_SNAPSHOT, {
    status: 'completed',
    finished_at: '2026-01-02T03:05:35Z',
    users: { target: 100, spawned: 100, stopped: 100 },
    quality: { generator_limited: true, notes: ['limited'] },
    preflight: [{ level: 'error', message: 'pre error' }, { level: 'info', message: 'pre info' }, { message: 'default warn' }],
    config: { duration_seconds: 0, users: 100 },
  })]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /资源受限/);
  assert.match(main.textContent, /预检错误/);
  assert.match(main.textContent, /预检信息/);
  assert.match(main.textContent, /预检警告/);
  assert.match(main.textContent, /手动停止/);
  assert.match(document.getElementById('run-actions').textContent, /返回历史/);
});

test('run page handles warnings, stopping state and missing system data', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, Object.assign({}, RUN_SNAPSHOT, {
    status: 'stopping',
    generator: { state: 'warn' },
    series: [{ t: 1 }],
    quality: {},
    preflight: [],
  })]]);
  assert.match(document.getElementById('run-banners').textContent, /正在停止/);
  assert.match(document.getElementById('run-banners').textContent, /生成端健康警告/);
  assert.match(document.getElementById('system-notice').textContent, /等待压测机首个采样点|旧版本/);

  await boot([[/\/api\/v1\/runs\/r1\?series=600/, Object.assign({}, RUN_SNAPSHOT, {
    status: 'completed',
    generator: { state: 'critical' },
    series: [],
    quality: {},
    preflight: [],
    users: { target: 0, spawned: 0, stopped: 0 },
    config: { users: 0, duration_seconds: 0 },
  })]]);
  assert.match(document.getElementById('run-banners').textContent, /生成端健康临界/);
  assert.match(document.getElementById('system-notice').textContent, /旧版本/);
});

test('run page handles empty tables and unknown series', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, Object.assign({}, RUN_SNAPSHOT, {
    requests: [],
    transactions: [],
    errors: [],
  })]]);
  assert.match(document.getElementById('run-tab-panel').textContent, /暂无请求统计/);
});

test('run page works without ECharts and stops live updates after teardown', async () => {
  clock = installClock();
  setupPageDom();
  delete window.echarts;
  sources = installEventSource();
  api = installApi([[/\/api\/v1\/runs\/r1\?series=600/, RUN_SNAPSHOT]]);
  const ctx = makeCtx({ path: '/runs/r1', params: { id: 'r1' } });
  cleanup = renderPage(runPage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /图表库未加载/);
  cleanup();
  cleanup = null;
  assert.equal(sources.instances[0].closed, true);
});

test('run page ignores hidden documents for point updates', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  setHidden(true);
  live.emit('point', { t: 4, qps: 1 });
  setHidden(false);
  await clock.flush();
});
function minimalRun(overrides) {
  return Object.assign({ run_id: 'r1', status: 'running' }, overrides || {});
}

test('run page renders a minimal snapshot without optional sections', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, minimalRun({ status: 'completed' })]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /运行时长/);
  assert.match(document.getElementById('kpi-vu').textContent, /0/);
  assert.match(document.getElementById('kpi-elapsed-sub').textContent, /手动停止/);
  assert.match(document.getElementById('run-conn').textContent, /已结束/);
  assert.match(document.getElementById('run-tab-panel').textContent, /暂无请求统计/);
});

test('run page computes the terminal VU value from the config fallback', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, minimalRun({ status: 'completed', users: { target: 0 }, config: { users: 5 } })]]);
  assert.match(document.getElementById('kpi-vu').textContent, /5/);
});

test('run page reacts to live status changes and section updates', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  const terminal = Object.assign({}, RUN_SNAPSHOT, {
    status: 'completed',
    finished_at: '2026-01-02T03:05:35Z',
    script: null,
    users: { target: 0, spawned: 0, stopped: 0 },
    config: { users: 5, duration_seconds: 0, spawn_rate: 0 },
    generator: { state: 'critical' },
    quality: {},
    preflight: [],
    requests: null,
    transactions: null,
    errors: null,
    series: [{ t: 1 }],
  });
  live.emit('snapshot', Object.assign({}, terminal, { status: 'running', generator: { state: 'warn' } }));
  assert.match(document.getElementById('run-banners').textContent, /生成端健康警告/);
  live.emit('snapshot', Object.assign({}, terminal, { status: 'running', generator: { state: 'ok' }, quality: { generator_limited: true, notes: 'bad' } }));
  assert.match(document.getElementById('run-banners').textContent, /资源受限/);
  live.emit('snapshot', Object.assign({}, terminal, { status: 'running', generator: { state: 'ok', system: {} }, quality: { generator_limited: true } }));
  live.emit('point', { t: 11, system: { data_disk_used_percent: 0.2 } });
  assert.match(document.getElementById('run-banners').textContent, /资源受限/);
  live.emit('snapshot', terminal);
  assert.match(document.getElementById('run-actions').textContent, /返回历史/);
  assert.match(document.getElementById('run-banners').textContent, /生成端健康临界/);
  assert.match(document.getElementById('run-tabs').textContent, /请求0/);
  assert.match(document.getElementById('system-notice').textContent, /旧版本/);
  assert.equal(document.getElementById('run-conn').textContent, '已结束');
});

test('run live updates tolerate removed optional nodes', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  document.getElementById('run-meta').remove();
  document.getElementById('run-banners').remove();
  document.getElementById('run-process').remove();
  document.getElementById('run-conn').remove();
  document.getElementById('run-tab-panel').remove();
  document.getElementById('kpi-qps').remove();
  live.emit('snapshot', Object.assign({}, RUN_SNAPSHOT, { status: 'stopping', generator: { state: 'warn', system: { process: {} } } }));
  document.getElementById('run-process');
  live.emit('point', { t: 9, system: { data_disk_used_percent: 0.3 } });
  await clock.flush();
});

test('run page updates point data with a config-less snapshot', async () => {
  await boot([[/\/api\/v1\/runs\/r1\?series=600/, minimalRun({ series: [{ t: 1 }] })]]);
  const live = sources.instances[0];
  live.emit('point', { t: 3, qps: 5, system: { data_disk_used_percent: 0.5, system_cpu: 0.1 } });
  assert.equal(live.closed, false);
});

test('run tab table scroll restoration tolerates fewer tables', async () => {
  await boot();
  const tabs = document.getElementById('run-tabs');
  click(tabs.querySelector('[data-tab="transactions"]'));
  const panel = document.getElementById('run-tab-panel');
  panel.querySelectorAll('.table-wrap').forEach((node) => {
    node.scrollLeft = 5;
    node.scrollTop = 6;
  });
  const live = sources.instances[0];
  live.emit('snapshot', Object.assign({}, RUN_SNAPSHOT, { transactions: [] }));
  assert.match(document.getElementById('run-tab-panel').textContent, /暂无事务统计/);
});

test('run tab clicks on text nodes and the active tab are ignored', async () => {
  await boot();
  const tabs = document.getElementById('run-tabs');
  const active = tabs.querySelector('[data-tab="requests"]');
  active.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  const label = tabs.querySelector('[data-tab="errors"]');
  label.firstChild.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  assert.match(document.getElementById('run-tab-panel').textContent, /GET \/health/);
});

test('run page ignores teardown and abort during the initial load', async () => {
  clock = installClock();
  setupPageDom();
  sources = installEventSource();
  let releaseSnap;
  api = installApi([[/\/api\/v1\/runs\/r1\?series=600/, () => new Promise((resolve) => {
    releaseSnap = resolve;
  })]]);
  const ctx = makeCtx({ path: '/runs/r1', params: { id: 'r1' } });
  cleanup = renderPage(runPage, document.getElementById('app-main'), ctx.ctx);
  cleanup();
  cleanup = null;
  releaseSnap(new Response(JSON.stringify(RUN_SNAPSHOT), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot([[/\/api\/v1\/runs\/r1\?series=600/, { __abort: true }]]);
  assert.match(document.getElementById('app-main').textContent, /正在读取运行快照/);
});

test('run page handles a missing run id parameter', async () => {
  clock = installClock();
  setupPageDom();
  sources = installEventSource();
  api = installApi([[/\/api\/v1\/runs\/\?series=600/, RUN_SNAPSHOT]]);
  const ctx = makeCtx({ path: '/runs' });
  ctx.ctx.params = undefined;
  cleanup = renderPage(runPage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /live demo/);
});
test('run live connection errors switch to the reconnecting state', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  api.setRoutes([[/\/api\/v1\/runs\/r1\?series=600/, { __error: 'stream snapshot failed' }]]);
  live.fail();
  await clock.flush();
  assert.equal(document.getElementById('run-conn').textContent, '重连中');
});
