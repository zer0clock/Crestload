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
import { HOST } from '../helpers/fixtures.js';
import { hostPage } from '../../static/js/pages/host.js';

let clock;
let api;
let cleanup;
let sources;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  if (options.noEventSource) removeEventSource();
  else sources = installEventSource();
  api = installApi(routes || [[/\/api\/v1\/host\?window=/, HOST]]);
  const ctx = makeCtx({ path: '/host' });
  cleanup = renderPage(hostPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  removeEventSource();
  teardownPage();
  restoreClock();
});

test('host page renders the monitoring dashboard and live stream', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /压测机/);
  assert.match(main.textContent, /test-host/);
  assert.match(main.textContent, /资源趋势/);
  assert.equal(document.querySelectorAll('[data-chart]').length, 7);
  assert.equal(document.querySelectorAll('[data-gauge]').length, 3);
  assert.match(document.getElementById('host-health').textContent, /警告/);
  assert.match(document.getElementById('host-alerts').textContent, /disk pressure/);
  assert.match(document.getElementById('host-disks').textContent, /\/var\/…\/data/);
  assert.match(document.getElementById('host-disk-devices').textContent, /sda/);
  assert.match(document.getElementById('host-nics').textContent, /eth0/);
  assert.match(document.getElementById('host-process').textContent, /RSS/);
  assert.equal(document.querySelectorAll('#host-gauges .gauge-meta').length, 3);
  assert.equal(document.getElementById('host-conn').textContent, '连接中');
  assert.equal(sources.instances[0].url, '/api/v1/host/stream');
  sources.instances[0].emit('open');
  assert.equal(document.getElementById('host-conn').textContent, '实时');
});

test('host page shows load errors and retries', async () => {
  clock = installClock();
  setupPageDom();
  sources = installEventSource();
  let failing = true;
  api = installApi([[/\/api\/v1\/host\?window=/, () => (failing ? { __error: 'host down' } : HOST)]]);
  const ctx = makeCtx({ path: '/host' });
  cleanup = renderPage(hostPage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /压测机监控不可用/);
  assert.match(document.getElementById('app-main').textContent, /host down/);
  assert.equal(document.getElementById('host-conn').textContent, '已断开');
  failing = false;
  click(document.getElementById('host-retry'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /资源趋势/);
});

test('host page switches time windows and refreshes manually', async () => {
  await boot();
  const five = document.querySelector('[data-window="300"]');
  click(five);
  await clock.flush();
  assert.equal(document.getElementById('host-window-label').textContent, '5 分钟');
  assert.equal(five.classList.contains('is-active'), true);
  assert.equal(api.calls.some((call) => call.url.includes('window=300')), true);

  click(document.querySelector('[data-window="900"]'));
  await clock.flush();
  assert.equal(document.getElementById('host-window-label').textContent, '15 分钟');
  click(document.querySelector('[data-window="900"]'));
  click(document.getElementById('host-window'));
  await clock.flush();

  click(document.getElementById('host-refresh'));
  await clock.flush();
  assert.equal(document.getElementById('host-refresh').disabled, false);
  const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('已刷新压测机数据')));
});

test('host page reports window and refresh failures', async () => {
  await boot();
  api.setRoutes([[/\/api\/v1\/host\?window=/, { __error: 'host fail' }]]);
  click(document.querySelector('[data-window="300"]'));
  await clock.flush();
  let toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('切换时间窗失败')));
  click(document.getElementById('host-refresh'));
  await clock.flush();
  toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('刷新失败')));
});

test('host live events update current values and append chart points', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  assert.equal(document.getElementById('host-conn').textContent, '实时');
  live.emit('host', {
    current: Object.assign({}, HOST.current, { health: 'critical', cpu: { total: 0.99 }, warnings: [] }),
    point: { t: 1700000100, system_cpu: 0.5, memory_used_percent: 0.6 },
  });
  assert.match(document.getElementById('host-health').textContent, /临界/);
  const chartRows = window.__crestload.charts[0].rows.length;
  assert.ok(chartRows > 0);
  live.emit('host', { current: { health: 'ok' }, point: null });
  live.emitRaw('host', 'null');
  assert.equal(live.closed, false);

  live.fail();
  await clock.flush();
  assert.equal(document.getElementById('host-conn').textContent, '重连中');
});

test('host live snapshots replace the series and connection states', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  const snapshot = Object.assign({}, HOST, {
    current: Object.assign({}, HOST.current, { cpu: { total: 0.5 } }),
  });
  live.emit('snapshot', snapshot);
  assert.ok(window.__crestload.charts[0].rows.length > 0);
  live.emit('host', { current: { health: 'ok' }, point: { t: 1700000200 } });
});

test('host page polls when EventSource is unavailable', async () => {
  await boot(undefined, { noEventSource: true });
  await clock.flush();
  const calls = api.calls.length;
  await clock.tick(2000);
  assert.ok(api.calls.length > calls);
  setHidden(true);
  const hiddenCalls = api.calls.length;
  await clock.tick(2000);
  assert.equal(api.calls.length, hiddenCalls);
  setHidden(false);
});

test('host page handles plain HTTP polling windows without EventSource', async () => {
  await boot(undefined, { noEventSource: true });
  click(document.querySelector('[data-window="60"]'));
  await clock.flush();
  assert.equal(document.getElementById('host-window-label').textContent, '1 分钟');
});

test('host page shows empty tables and unavailable IO states', async () => {
  const sparse = {
    current: Object.assign({}, HOST.current, {
      disks: [],
      disk_io: { available: false, devices: [] },
      net_io: { available: false, interfaces: [] },
      warnings: [],
      load: { available: false },
      process: {},
      cpu: { total: 0 },
      memory: {},
      data_disk: {},
    }),
    environment: {},
    interval_seconds: 0.5,
    series: [],
  };
  await boot([[/\/api\/v1\/host\?window=/, sparse]]);
  assert.match(document.getElementById('host-disks').textContent, /暂无磁盘信息/);
  assert.match(document.getElementById('host-disk-devices').textContent, /磁盘 IO 不可用/);
  assert.match(document.getElementById('host-nics').textContent, /网络 IO 不可用/);
  assert.equal(document.getElementById('host-alerts').textContent, '');
  assert.match(document.getElementById('app-main').textContent, /N\/A/);
});

test('host page ignores hidden poll ticks and survives teardown', async () => {
  await boot();
  cleanup();
  cleanup = null;
  const calls = api.calls.length;
  await clock.tick(5000);
  assert.equal(api.calls.length, calls);
});
test('host initial load ignores teardown and abort errors', async () => {
  clock = installClock();
  setupPageDom();
  sources = installEventSource();
  let releaseHost;
  api = installApi([[/\/api\/v1\/host\?window=/, () => new Promise((resolve) => {
    releaseHost = resolve;
  })]]);
  const ctx = makeCtx({ path: '/host' });
  cleanup = renderPage(hostPage, document.getElementById('app-main'), ctx.ctx);
  cleanup();
  cleanup = null;
  releaseHost(new Response(JSON.stringify(HOST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot([[/\/api\/v1\/host\?window=/, { __abort: true }]]);
  assert.match(document.getElementById('app-main').textContent, /正在读取压测机监控/);
});

test('host load error and success tolerate a missing body node', async () => {
  clock = installClock();
  setupPageDom();
  sources = installEventSource();
  api = installApi([[/\/api\/v1\/host\?window=/, { __error: 'early failure' }]]);
  const ctx = makeCtx({ path: '/host' });
  cleanup = renderPage(hostPage, document.getElementById('app-main'), ctx.ctx);
  document.getElementById('host-body').remove();
  await clock.flush();
  cleanup();
  cleanup = null;

  clock = installClock();
  setupPageDom();
  sources = installEventSource();
  api = installApi([[/\/api\/v1\/host\?window=/, HOST]]);
  const ctx2 = makeCtx({ path: '/host' });
  cleanup = renderPage(hostPage, document.getElementById('app-main'), ctx2.ctx);
  document.getElementById('host-body').remove();
  await clock.flush();
});

test('host renders minimal payloads without current or environment sections', async () => {
  await boot([[/\/api\/v1\/host\?window=/, { environment: {}, current: {}, series: [] }]]);
  assert.match(document.getElementById('app-main').textContent, /等待首样本/);
  assert.match(document.getElementById('app-main').textContent, /本机/);
  await boot([[/\/api\/v1\/host\?window=/, {}]]);
  assert.match(document.getElementById('host-health').textContent, /未知/);
});

test('host live events ignore teardown and null payloads, and trim narrow windows', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  click(document.querySelector('[data-window="300"]'));
  await clock.flush();
  const live2 = sources.instances[sources.instances.length - 1];
  live2.emit('host', { current: { health: 'ok' }, point: { t: 1700000300 } });
  live2.emit('host', { current: { health: 'bad' }, point: null });
  live2.emitRaw('host', 'null');
  live2.emit('snapshot', HOST);
  live2.emitRaw('snapshot', 'null');
  cleanup();
  cleanup = null;
  live2.emit('host', { current: { health: 'ok' }, point: { t: 1 } });
  live2.emit('snapshot', HOST);
});

test('host live updates tolerate removed status nodes', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  document.getElementById('host-facts').remove();
  document.getElementById('host-alerts').remove();
  document.getElementById('host-conn').remove();
  live.emit('snapshot', Object.assign({}, HOST, { current: Object.assign({}, HOST.current, { health: 'ok' }) }));
  live.emit('host', { current: { health: 'critical' }, point: { t: 1 } });
  document.getElementById('host-health').remove();
  live.emit('host', { current: { health: 'critical' }, point: { t: 2 } });
  assert.equal(live.closed, false);
});

test('host health badge covers ok and unknown states', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('host', { current: { health: 'ok' }, point: null });
  assert.match(document.getElementById('host-health').textContent, /健康/);
  live.emit('host', { current: {}, point: null });
  assert.match(document.getElementById('host-health').textContent, /未知/);
});

test('host refresh renders the body after an initial failure', async () => {
  await boot([[/\/api\/v1\/host\?window=/, { __error: 'down' }]]);
  assert.match(document.getElementById('app-main').textContent, /压测机监控不可用/);
  api.setRoutes([[/\/api\/v1\/host\?window=/, HOST]]);
  click(document.getElementById('host-refresh'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /资源趋势/);
  click(document.getElementById('host-refresh'));
  await clock.flush();
});

test('host refresh ignores aborts and teardown', async () => {
  await boot();
  api.setRoutes([[/\/api\/v1\/host\?window=/, { __abort: true }]]);
  click(document.getElementById('host-refresh'));
  await clock.flush();

  let releaseRefresh;
  api.setRoutes([[/\/api\/v1\/host\?window=/, () => new Promise((resolve) => {
    releaseRefresh = resolve;
  })]]);
  click(document.getElementById('host-refresh'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseRefresh(new Response(JSON.stringify(HOST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('host window switch renders after failure and handles aborts', async () => {
  await boot([[/\/api\/v1\/host\?window=/, { __error: 'down' }]]);
  api.setRoutes([[/\/api\/v1\/host\?window=/, HOST]]);
  click(document.querySelector('[data-window="300"]'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /资源趋势/);

  api.setRoutes([[/\/api\/v1\/host\?window=/, { __abort: true }]]);
  click(document.querySelector('[data-window="60"]'));
  await clock.flush();

  let releaseWindow;
  api.setRoutes([[/\/api\/v1\/host\?window=/, () => new Promise((resolve) => {
    releaseWindow = resolve;
  })]]);
  click(document.querySelector('[data-window="900"]'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseWindow(new Response(JSON.stringify(HOST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('host renders empty IO structures with available flags missing', async () => {
  const sparse = {
    current: {
      health: 'ok',
      cpu: { total: 0 },
      memory: {},
      data_disk: {},
      process: {},
      warnings: [],
      disks: [],
      disk_io: {},
      net_io: {},
    },
    environment: {},
    series: [],
  };
  await boot([[/\/api\/v1\/host\?window=/, sparse]]);
  assert.match(document.getElementById('host-disk-devices').textContent, /暂无设备数据/);
  assert.match(document.getElementById('host-nics').textContent, /暂无网卡数据/);
});
test('host window switch ignores clicks on plain text nodes', async () => {
  await boot();
  const windowNode = document.getElementById('host-window');
  const label = windowNode.querySelector('[data-window="300"]').firstChild;
  label.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  assert.equal(document.getElementById('host-window-label').textContent, '15 分钟');
});

test('host page renders per-core CPU tiles with a summary', async () => {
  await boot();
  const tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles.length, 2);
  assert.equal(tiles[0].querySelector('.core-name').textContent, 'C0');
  assert.equal(tiles[1].querySelector('.core-name').textContent, 'C1');
  assert.equal(tiles[0].querySelector('.core-value').textContent, '20.0%');
  assert.equal(tiles[1].querySelector('.core-value').textContent, '30.0%');
  assert.equal(Number.parseFloat(tiles[0].querySelector('.core-bar-fill').style.width), 20);
  assert.equal(Number.parseFloat(tiles[1].querySelector('.core-bar-fill').style.width), 30);
  assert.equal(tiles[0].classList.contains('is-warn'), false);
  assert.equal(tiles[0].classList.contains('is-danger'), false);
  assert.equal(Number.parseFloat(tiles[0].querySelector('.core-bar-peak').style.left), 20);
  assert.match(tiles[0].getAttribute('title'), /C0/);
  assert.match(tiles[0].getAttribute('title'), /峰值 20\.0%/);
  const summary = document.getElementById('host-core-summary').textContent;
  assert.match(summary, /最忙 C1 30\.0%/);
  assert.match(summary, /平均 25\.0%/);
  assert.match(summary, /≥95% 0 核/);
});

test('host per-core tiles follow live snapshots, thresholds and peaks', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('open');
  live.emit('host', {
    current: { health: 'ok', cpu: { total: 0.6, per_core: [0.96, 0.5] } },
    point: null,
  });
  let tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles[0].classList.contains('is-danger'), true);
  assert.equal(tiles[1].classList.contains('is-danger'), false);
  assert.match(document.getElementById('host-core-summary').textContent, /≥95% 1 核/);

  live.emit('host', {
    current: { health: 'ok', cpu: { total: 0.8, per_core: [0.9, 0.2] } },
    point: null,
  });
  tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles[0].classList.contains('is-warn'), true);
  assert.equal(tiles[0].classList.contains('is-danger'), false);
  assert.equal(Number.parseFloat(tiles[0].querySelector('.core-bar-fill').style.width), 90);
  assert.equal(Number.parseFloat(tiles[0].querySelector('.core-bar-peak').style.left), 96);
  assert.match(tiles[0].getAttribute('title'), /峰值 96\.0%/);
  assert.match(document.getElementById('host-core-summary').textContent, /最忙 C0 90\.0%/);
});

test('host per-core panel shows unavailable state and recovers', async () => {
  await boot([[/\/api\/v1\/host\?window=/, {
    current: { health: 'ok', cpu: { total: 0.1, per_core: null } },
    environment: {},
    series: [],
  }]]);
  assert.match(document.getElementById('host-cores').textContent, /每核数据不可用/);
  assert.equal(document.getElementById('host-core-summary').textContent, '每核数据不可用');

  const live = sources.instances[0];
  live.emit('host', {
    current: { health: 'ok', cpu: { per_core: [null, 0.5] } },
    point: null,
  });
  let tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles.length, 2);
  assert.equal(tiles[0].querySelector('.core-value').textContent, 'N/A');
  assert.equal(tiles[1].querySelector('.core-value').textContent, '50.0%');
  assert.match(document.getElementById('host-core-summary').textContent, /最忙 C1 50\.0%/);

  live.emit('host', {
    current: { health: 'ok', cpu: { per_core: [null, null] } },
    point: null,
  });
  tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles.length, 2);
  assert.equal(document.getElementById('host-core-summary').textContent, '每核数据不可用');

  document.getElementById('host-core-summary').remove();
  live.emit('host', {
    current: { health: 'ok', cpu: { per_core: [0.9, 0.1] } },
    point: null,
  });
  tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles.length, 2);
  assert.match(tiles[0].getAttribute('title'), /使用率 90\.0%/);

  document.getElementById('host-cores').remove();
  live.emit('host', {
    current: { health: 'ok', cpu: { per_core: [0.5, 0.5] } },
    point: null,
  });
  assert.equal(live.closed, false);
});

test('host per-core peaks reset when the core count changes', async () => {
  await boot();
  const live = sources.instances[0];
  live.emit('host', {
    current: { health: 'ok', cpu: { per_core: [0.8] } },
    point: null,
  });
  let tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles.length, 1);
  assert.equal(Number.parseFloat(tiles[0].querySelector('.core-bar-peak').style.left), 80);

  live.emit('host', {
    current: { health: 'ok', cpu: { per_core: [0.1, 0.2] } },
    point: null,
  });
  tiles = document.querySelectorAll('#host-cores .core-tile');
  assert.equal(tiles.length, 2);
  assert.equal(Number.parseFloat(tiles[0].querySelector('.core-bar-peak').style.left), 10);
  assert.equal(Number.parseFloat(tiles[1].querySelector('.core-bar-peak').style.left), 20);
});
