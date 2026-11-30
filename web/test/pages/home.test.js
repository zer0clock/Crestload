import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setHidden } from '../helpers/env.js';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import {
  click,
  installApi,
  makeCtx,
  renderPage,
  setValue,
  setupPageDom,
  submit,
  teardownPage,
} from '../helpers/page-harness.js';
import { ABOUT, HOST, RUNS, SCRIPTS, SCRIPT_SUMMARY, SYSTEM } from '../helpers/fixtures.js';
import { homePage } from '../../static/js/pages/home.js';

let clock;
let api;
let cleanup;
let navigations;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs\/active$/, options.active || { run_id: 'r1', name: 'active', status: 'running' }],
    [/\/api\/v1\/runs$/, { run_id: 'r1' }],
  ]);
  const ctx = makeCtx({ path: '/', query: options.query });
  navigations = ctx.navigations;
  cleanup = renderPage(homePage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('home renders the launch form, host card and recent runs', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /新建压测/);
  assert.match(main.textContent, /压测机实时/);
  assert.match(main.textContent, /最近运行/);
  assert.match(main.textContent, /smoke run/);
  assert.match(main.textContent, /已有压测正在运行/);
  assert.match(main.textContent, /test-host/);
  assert.equal(document.getElementById('f-users').value, '120');
  assert.equal(document.getElementById('f-script').value, 's1');
  assert.equal(document.getElementById('f-ws-base-url').value, '');
  assert.match(document.getElementById('script-hint').textContent, /demo.yaml/);
  assert.equal(document.querySelectorAll('.mini-canvas').length, 2);
  assert.equal(document.getElementById('run-form').hidden, false);
  const hostHealth = document.getElementById('host-health');
  assert.match(hostHealth.textContent, /警告/);
  assert.match(document.getElementById('home-cpu-value').textContent, /25\.0%/);
  assert.match(document.getElementById('home-mem-value').textContent, /50\.0%/);
});

test('home preselects a script from the query string', async () => {
  await boot([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, { items: [SCRIPT_SUMMARY, Object.assign({}, SCRIPT_SUMMARY, { id: 's2', name: 'other.yaml' })], total: 2 }],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs\/active$/, null],
  ], { query: 'script=s2' });
  assert.equal(document.getElementById('f-script').value, 's2');
});

test('home renders empty recent runs and script fallbacks', async () => {
  await boot([
    [/\/api\/v1\/system$/, { __error: 'no system' }],
    [/\/api\/v1\/scripts\?limit=200/, { items: [], total: 0 }],
    [/\/api\/v1\/runs\?limit=8/, { items: [], total: 0 }],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /还没有运行记录/);
  assert.match(main.textContent, /还没有脚本，请先在「脚本」页创建/);
  assert.match(main.textContent, /暂无脚本，请先创建/);
  assert.equal(document.getElementById('btn-start').disabled, true);
});

test('home shows the error state when every initial request fails and retries', async () => {
  let failing = true;
  const routes = [
    [/\/api\/v1\/system$/, () => (failing ? { __error: 'sys down' } : SYSTEM)],
    [/\/api\/v1\/scripts\?limit=200/, () => (failing ? { __error: 'scripts down' } : SCRIPTS)],
    [/\/api\/v1\/runs\?limit=8/, () => (failing ? { __error: 'runs down' } : RUNS)],
    [/\/api\/v1\/host\?window=60/, HOST],
  ];
  await boot(routes);
  assert.match(document.getElementById('app-main').textContent, /加载失败/);
  failing = false;
  click(document.querySelector('[data-role="retry"]'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /新建压测/);
});

test('home tolerates missing optional results and host errors', async () => {
  await boot([
    [/\/api\/v1\/system$/, { __error: 'no system' }],
    [/\/api\/v1\/scripts\?limit=200/, { __error: 'no scripts' }],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /系统信息不可用/);
  assert.match(document.getElementById('form-errors').textContent, /系统接口不可用/);
  await boot([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, { __error: 'host down' }],
  ]);
  assert.match(document.getElementById('app-main').textContent, /host down/);
});

test('home form toggles, random seed and reset work', async () => {
  await boot();
  const think = document.getElementById('f-think-enabled');
  assert.equal(document.getElementById('think-grid').hidden, false);
  setValue(think, false, 'change');
  assert.equal(document.getElementById('think-grid').hidden, true);
  setValue(think, true, 'change');
  assert.equal(document.getElementById('think-grid').hidden, false);
  const originalSeed = document.getElementById('f-seed').value;
  click(document.getElementById('btn-random-seed'));
  assert.notEqual(document.getElementById('f-seed').value, '');
  document.getElementById('f-name').value = 'changed';
  document.getElementById('f-ws-base-url').value = 'ws://127.0.0.1:9000';
  click(document.getElementById('btn-reset'));
  await clock.flush();
  assert.equal(document.getElementById('f-name').value, '');
  assert.equal(document.getElementById('f-ws-base-url').value, '');
  assert.equal(document.getElementById('f-seed').value, originalSeed);
  setValue(document.getElementById('f-script'), 's1', 'change');
});

test('home script refresh reloads the list and reports failures', async () => {
  await boot();
  setValue(document.getElementById('f-script'), 's1', 'change');
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();
  assert.equal(document.getElementById('btn-refresh-scripts').disabled, false);
  const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('脚本列表已刷新')));

  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, { __error: 'refresh down' }],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();
  const failureToasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(failureToasts.some((text) => text.includes('刷新脚本失败')));
});

test('home submit validates the form and starts a run', async () => {
  await boot();
  setValue(document.getElementById('f-users'), '0');
  submit(document.getElementById('run-form'));
  await clock.flush();
  assert.match(document.getElementById('form-errors').textContent, /users 必须在/);
  assert.equal(document.getElementById('form-errors').hidden, false);

  setValue(document.getElementById('f-users'), '50');
  setValue(document.getElementById('f-ws-base-url'), 'ws://127.0.0.1:8080', 'input');
  click(document.getElementById('btn-start'));
  await clock.flush();
  assert.equal(document.getElementById('form-errors').hidden, true);
  assert.equal(navigations.length, 1);
  assert.deepEqual(navigations[0], ['/runs/r1', undefined]);
  const startCall = api.calls.find((call) => call.method === 'POST' && call.url.endsWith('/runs'));
  assert.ok(startCall);
  assert.equal(JSON.parse(startCall.body).ws_base_url, 'ws://127.0.0.1:8080');
});

test('home submit reports active-run conflicts and generic failures', async () => {
  await boot();
  const route = [/\/api\/v1\/runs$/, () => ({ error: { code: 'run_active', message: 'busy' } })];
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs\/active$/, { run_id: 'r9', name: 'active' }],
    [/\/api\/v1\/runs$/, { __status: 409, body: { error: { code: 'run_active', message: 'busy' } } }],
  ]);
  setValue(document.getElementById('f-users'), '50');
  submit(document.getElementById('run-form'));
  await clock.flush();
  assert.match(document.getElementById('active-conflict').textContent, /启动失败/);
  assert.equal(document.getElementById('active-conflict').hidden, false);

  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs\/active$/, { __error: 'no active' }],
    [/\/api\/v1\/runs$/, { __error: 'start failed' }],
  ]);
  submit(document.getElementById('run-form'));
  await clock.flush();
  assert.match(document.getElementById('form-errors').textContent, /启动失败/);
});

test('home polls the host card and keeps it fresh', async () => {
  await boot([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  const before = api.count(/host\?window=60/);
  await clock.tick(3000);
  assert.ok(api.count(/host\?window=60/) > before);
  const updated = Object.assign({}, HOST, {
    current: Object.assign({}, HOST.current, { health: 'critical', cpu: { total: 0.9 }, memory: { used_percent: 0.95 }, sampled_at: '2026-01-02T03:04:10Z' }),
    environment: Object.assign({}, HOST.environment, { hostname: 'other-host' }),
  });
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, updated],
  ]);
  await clock.tick(3000);
  assert.match(document.getElementById('host-health').textContent, /临界/);
  assert.equal(document.querySelector('.host-id-name').textContent.includes('other-host'), true);
  assert.match(document.getElementById('home-cpu-value').textContent, /90\.0%/);

  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, { __error: 'poll down' }],
  ]);
  await clock.tick(3000);
});

test('home shows the host offline card when the first poll fails', async () => {
  await boot([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, () => ({ __error: 'host offline' })],
  ]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /压测机监控暂不可用/);
  assert.match(main.textContent, /host offline/);
  setValue(document.getElementById('f-script'), 's1', 'change');
  assert.match(document.getElementById('script-hint').textContent, /已选择/);
});

test('home recent runs show limited and unknown quality states', async () => {
  await boot([
    [/\/api\/v1\/system$/, Object.assign({}, SYSTEM, { active: null })],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, {
      items: [
        { run_id: null, name: null, script_name: null, status: 'completed', generator_limited: true, started_at: '2026-01-02T03:04:05Z' },
        { run_id: 'r2', name: 'no health', status: 'failed', health_state: 'critical', started_at: '2026-01-02T03:04:05Z' },
        { run_id: 'r3', status: 'running', health_state: 'warn', started_at: '2026-01-02T03:04:05Z' },
        { run_id: 'r4', status: 'aborted', health_state: 'ok', started_at: '2026-01-02T03:04:05Z' },
      ],
      total: 4,
    }],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /受限/);
  assert.match(main.textContent, /临界/);
  assert.match(main.textContent, /警告/);
  assert.match(main.textContent, /健康/);
  assert.match(main.textContent, /未命名运行/);
});

test('home stops polling after teardown', async () => {
  await boot();
  cleanup();
  cleanup = null;
  const calls = api.calls.length;
  await clock.tick(9000);
  assert.equal(api.calls.length, calls);
});
test('home handles minimal host payloads, health states and missing selected script', async () => {
  const minimalHost = { current: {}, environment: {} };
  await boot([
    [/\/api\/v1\/system$/, Object.assign({}, SYSTEM, { active: null })],
    [/\/api\/v1\/scripts\?limit=200/, { items: [{ id: 'other', name: 'other', type: 'starlark' }], total: 1 }],
    [/\/api\/v1\/runs\?limit=8/, { items: 'not-an-array', total: 0 }],
    [/\/api\/v1\/host\?window=60/, minimalHost],
  ]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /本机/);
  assert.match(main.textContent, /未知/);
  assert.equal(document.getElementById('f-script').value, 'other');
  assert.match(document.getElementById('script-hint').textContent, /other/);

  for (const health of ['ok', 'critical', 'warn']) {
    await boot([
      [/\/api\/v1\/system$/, Object.assign({}, SYSTEM, { active: null })],
      [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
      [/\/api\/v1\/runs\?limit=8/, {
        items: [
          { run_id: 'r1', status: 'completed', health_state: health, started_at: '2026-01-02T03:04:05Z' },
          { run_id: 'r2', status: 'failed', started_at: '2026-01-02T03:04:05Z' },
        ],
        total: 2,
      }],
      [/\/api\/v1\/host\?window=60/, HOST],
    ]);
    assert.match(document.getElementById('app-main').textContent, /健康|临界|警告|—/);
  }
});

test('home form degrades when optional nodes are removed', async () => {
  await boot();
  document.getElementById('f-users').remove();
  document.getElementById('f-name').remove();
  document.getElementById('f-think-enabled').remove();
  document.getElementById('f-seed').remove();
  document.getElementById('form-errors').remove();
  document.getElementById('think-grid').remove();
  document.getElementById('active-conflict').remove();
  click(document.getElementById('btn-random-seed'));
  submit(document.getElementById('run-form'));
  await clock.flush();
  click(document.getElementById('btn-reset'));
  await clock.flush();
  assert.equal(document.getElementById('f-script').value, 's1');
});

test('home conflict banner omits the link when no active run is known', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs\/active$/, () => ({ __error: 'nope' })],
    [/\/api\/v1\/runs$/, { __status: 409, body: { error: { code: 'run_active', message: 'busy' } } }],
  ]);
  setValue(document.getElementById('f-users'), '10');
  submit(document.getElementById('run-form'));
  await clock.flush();
  const conflict = document.getElementById('active-conflict');
  assert.match(conflict.textContent, /启动失败/);
  assert.equal(conflict.querySelector('a'), null);
});

test('home reports empty script refresh and aborted refreshes', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, { items: [], total: 0 }],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();
  const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((entry) => entry.includes('暂无脚本，请先创建脚本')));

  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, { __abort: true }],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();
});

test('home submit falls back to history and handles aborts/teardown', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs$/, {}],
  ]);
  setValue(document.getElementById('f-users'), '10');
  submit(document.getElementById('run-form'));
  await clock.flush();
  assert.deepEqual(navigations[navigations.length - 1], ['/history', undefined]);

  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs$/, { __abort: true }],
  ]);
  submit(document.getElementById('run-form'));
  await clock.flush();

  let releaseStart;
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs$/, () => new Promise((resolve) => {
      releaseStart = resolve;
    })],
  ]);
  submit(document.getElementById('run-form'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseStart(new Response(JSON.stringify({ run_id: 'r1' }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('home poll skips hidden documents and aborted requests', async () => {
  await boot();
  setHidden(true);
  const calls = api.calls.length;
  await clock.tick(3000);
  assert.equal(api.calls.length, calls);
  setHidden(false);

  let releaseHost;
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, () => new Promise((resolve) => {
      releaseHost = resolve;
    })],
  ]);
  await clock.tick(3000);
  cleanup();
  cleanup = null;
  releaseHost(new Response(JSON.stringify(HOST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('home poll handles aborts, empty hosts and hostReady errors', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, { __abort: true }],
  ]);
  await clock.tick(3000);
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, null],
  ]);
  await clock.tick(3000);
  assert.ok(api.count(/host\?window=60/) > 1);
});

test('home initial load ignores late results after teardown', async () => {
  clock = installClock();
  setupPageDom();
  let releaseSystem;
  api = installApi([
    [/\/api\/v1\/system$/, () => new Promise((resolve) => {
      releaseSystem = resolve;
    })],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  const ctx = makeCtx({ path: '/' });
  cleanup = renderPage(homePage, document.getElementById('app-main'), ctx.ctx);
  cleanup();
  cleanup = null;
  releaseSystem(new Response(JSON.stringify(SYSTEM), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot([[
    /\/api\/v1\/system$/,
    { __abort: true },
  ], [/\/api\/v1\/scripts\?limit=200/, { __abort: true }], [/\/api\/v1\/runs\?limit=8/, { __abort: true }], [/\/api\/v1\/host\?window=60/, HOST]]);
  assert.doesNotMatch(document.getElementById('app-main').textContent, /加载失败/);
});
test('home host card reacts to every health state and an empty host payload', async () => {
  for (const [payload, expected] of [
    [{ current: { health: 'critical' }, environment: {} }, /临界/],
    [{ current: { health: 'ok' }, environment: {} }, /健康/],
    [{ current: {}, environment: {} }, /未知/],
    [{}, /未知/],
  ]) {
    await boot([
      [/\/api\/v1\/system$/, SYSTEM],
      [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
      [/\/api\/v1\/runs\?limit=8/, RUNS],
      [/\/api\/v1\/host\?window=60/, payload],
    ]);
    assert.match(document.getElementById('app-main').textContent, expected);
  }
});

test('home recovers the host card on a later successful poll', async () => {
  await boot([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, { __error: 'host down' }],
  ]);
  assert.match(document.getElementById('app-main').textContent, /压测机监控暂不可用/);
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  await clock.tick(3000);
  assert.match(document.getElementById('app-main').textContent, /压测机实时/);
  assert.match(document.getElementById('home-cpu-value').textContent, /25\.0%/);
});

test('home host poll ignores results after abort', async () => {
  clock = installClock();
  setupPageDom();
  api = installApi([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  const ctx = makeCtx({ path: '/' });
  cleanup = renderPage(homePage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  let releaseHost;
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, () => new Promise((resolve) => {
      releaseHost = resolve;
    })],
  ]);
  await clock.tick(3000);
  ctx.abort();
  releaseHost(new Response(JSON.stringify(HOST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('home script refresh keeps the previous selection when possible', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, { items: [{ id: 's2', name: 'other', type: 'starlark' }], total: 1 }],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();
  assert.equal(document.getElementById('f-script').value, 's2');
});
test('home keeps polling failures on the offline card until the host recovers', async () => {
  await boot([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, null],
  ]);
  assert.match(document.getElementById('app-main').textContent, /等待首个采样点/);
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, { __error: 'poll fails' }],
  ]);
  await clock.tick(3000);
  assert.match(document.getElementById('app-main').textContent, /poll fails/);
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, {}],
  ]);
  await clock.tick(3000);
  assert.match(document.getElementById('app-main').textContent, /压测机实时/);
});

test('home script refresh handles empty payloads and teardown mid-flight', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, {}],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();

  let releaseScripts;
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, () => new Promise((resolve) => {
      releaseScripts = resolve;
    })],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
  ]);
  click(document.getElementById('btn-refresh-scripts'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseScripts(new Response(JSON.stringify(SCRIPTS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('home conflict handling stops when the page is torn down', async () => {
  await boot();
  let releaseActive;
  api.setRoutes([
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/runs\?limit=8/, RUNS],
    [/\/api\/v1\/host\?window=60/, HOST],
    [/\/api\/v1\/runs\/active$/, () => new Promise((resolve) => {
      releaseActive = resolve;
    })],
    [/\/api\/v1\/runs$/, { __status: 409, body: { error: { code: 'run_active', message: 'busy' } } }],
  ]);
  submit(document.getElementById('run-form'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseActive(new Response(JSON.stringify({ run_id: 'r1' }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});