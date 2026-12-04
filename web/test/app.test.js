import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setHidden } from './helpers/env.js';
import { installClock, restoreClock } from './helpers/fake-clock.js';
import {
  installApi,
  setupPageDom,
  teardownPage,
} from './helpers/page-harness.js';
import {
  ABOUT,
  HOST,
  RUNS,
  RUN_REPORT,
  RUN_SNAPSHOT,
  SCRIPTS,
  SCRIPT_DETAIL,
  SYSTEM,
} from './helpers/fixtures.js';

import { crumbFor, setConnection, updateNav } from '../static/js/app.js';

let clock;
let api;
let appModule;

function baseRoutes() {
  return [
    [/\/api\/v1\/about$/, ABOUT],
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/healthz$/, {}],
    [/\/api\/v1\/host\?window=/, HOST],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, { valid: true, errors: [], warnings: [], summary: {} }],
    [/\/api\/v1\/scripts(\?|$)/, SCRIPTS],
    [/\/api\/v1\/runs\/active$/, { run_id: 'r9', name: 'pill run', status: 'running' }],
    [/\/api\/v1\/runs\/r1\/report$/, RUN_REPORT],
    [/\/api\/v1\/runs\/r1\?series=/, RUN_SNAPSHOT],
    [/\/api\/v1\/runs\?/, RUNS],
  ];
}

async function boot(routes) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || baseRoutes());
  window.__crestloadTestMode = true;
  if (!appModule) appModule = await import('../static/js/app.js');
  appModule.main();
  await clock.flush();
  await clock.tick(0);
  return api;
}

afterEach(() => {
  if (typeof window !== 'undefined') teardownPage();
  restoreClock();
});

test('main boots the shell, loads info and renders the home page', async () => {
  await boot();
  assert.equal(window.__crestload.ready, true);
  assert.ok(window.__crestload.router);
  assert.equal(window.__crestload.router.routes.length, 10);
  assert.equal(document.getElementById('crumb-current').textContent, '概览');
  assert.equal(document.title, '概览 · Crestload Mission Control');
  assert.equal(document.getElementById('app-version').textContent, 'v1.2.3');
  assert.equal(document.getElementById('footer-version').textContent, 'v1.2.3');
  assert.match(document.getElementById('app-version').title, /Crestload v1\.2\.3/);
  assert.equal(document.getElementById('side-host-name').textContent, 'test-host');
  assert.match(document.getElementById('side-host').title, /test-host/);
  const nav = document.querySelector('#side-nav a[data-nav="home"]');
  assert.equal(nav.getAttribute('aria-current'), 'page');
  assert.match(document.getElementById('app-main').textContent, /概览/);
  assert.match(document.getElementById('app-main').textContent, /已选择|脚本/);

  const conn = document.getElementById('conn-status');
  assert.equal(conn.className, 'conn-status conn-ok');
  assert.equal(document.getElementById('conn-text').textContent, '已连接');
  const pill = document.getElementById('active-run-pill');
  assert.equal(pill.hidden, false);
  assert.match(pill.getAttribute('href'), /#\/runs\/r9/);
  assert.match(document.getElementById('active-run-label').textContent, /pill run/);
});

test('router navigation updates crumbs, nav state and page content', async () => {
  await boot();
  const router = window.__crestload.router;
  const crumb = () => document.getElementById('crumb-current').textContent;
  const pages = [
    ['/scripts', '脚本'],
    ['/scripts/new', '脚本 / 新建'],
    ['/scripts/s1', '脚本 / 编辑'],
    ['/host', '压测机'],
    ['/history', '历史'],
    ['/runs/r1', '运行 / r1'],
    ['/report/r1', '报告 / r1'],
    ['/missing', '未找到页面'],
    ['/', '概览'],
  ];
  for (const [path, expected] of pages) {
    router.navigate(path);
    await clock.flush();
    if (path === '/host') await clock.tick(0);
    assert.equal(crumb(), expected);
  }
  router.navigate('/history');
  await clock.flush();
  assert.equal(document.querySelector('#side-nav a[data-nav="history"]').getAttribute('aria-current'), 'page');
  assert.match(document.getElementById('app-main').textContent, /历史/);
  assert.equal(document.getElementById('conn-status').className, 'conn-status conn-ok');
});

test('new routes render the create UIs instead of the empty pickers', async () => {
  await boot();
  const router = window.__crestload.router;

  router.navigate('/scripts/new');
  await clock.flush();
  assert.deepEqual(router.current.params, { id: 'new' });
  assert.equal(window.location.hash, '#/scripts/new');
  assert.ok(document.getElementById('editor-input'));
  assert.match(document.getElementById('editor-panel').textContent, /保存/);
  assert.equal(document.getElementById('editor-name').value, '');

  router.navigate('/scenario/new');
  await clock.flush();
  assert.deepEqual(router.current.params, { id: 'new' });
  assert.ok(document.querySelector('[data-action="add-transaction"]'));
  assert.match(document.getElementById('app-main').textContent, /新增事务/);

  router.navigate('/scripts/s1');
  await clock.flush();
  assert.match(document.getElementById('editor-input').value, /version: 1/);
});

test('long run ids are shortened in the breadcrumb', async () => {
  await boot();
  window.__crestload.router.navigate('/runs/abcdefghijklmnopqrstuvwxyz');
  await clock.flush();
  assert.equal(document.getElementById('crumb-current').textContent, '运行 / abcdefghijklmnop…');
});

test('theme toggle applies, labels and persists the theme', async () => {
  await boot();
  const button = document.getElementById('theme-toggle');
  const label = document.getElementById('theme-label');
  assert.equal(document.documentElement.getAttribute('data-theme'), 'dark');
  assert.equal(label.textContent, '深色');
  button.click();
  assert.equal(document.documentElement.getAttribute('data-theme'), 'light');
  assert.equal(label.textContent, '浅色');
  assert.equal(button.getAttribute('aria-label'), '切换到深色主题');
  assert.equal(button.title, '切换到深色主题');
  button.click();
  assert.equal(document.documentElement.getAttribute('data-theme'), 'dark');
  assert.equal(label.textContent, '深色');
  assert.equal(button.getAttribute('aria-label'), '切换到浅色主题');
});

test('mobile drawer opens and closes from every control', async () => {
  await boot();
  const menu = document.getElementById('menu-btn');
  const backdrop = document.getElementById('sidebar-backdrop');
  const assertOpen = (open) => {
    assert.equal(document.body.classList.contains('sidebar-open'), open);
    assert.equal(menu.getAttribute('aria-expanded'), open ? 'true' : 'false');
    assert.equal(backdrop.hidden, !open);
  };
  menu.click();
  assertOpen(true);
  backdrop.click();
  assertOpen(false);
  menu.click();
  document.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape' }));
  assertOpen(false);
  menu.click();
  document.querySelector('#side-nav a[href="#/scripts"]').click();
  assertOpen(false);
  menu.click();
  Object.defineProperty(window, 'innerWidth', { value: 1200, configurable: true });
  window.dispatchEvent(new window.Event('resize'));
  assertOpen(false);
  Object.defineProperty(window, 'innerWidth', { value: 390, configurable: true });
});

test('refresh button reruns the router with a busy state', async () => {
  await boot();
  const button = document.getElementById('refresh-btn');
  const before = api.count(/\/api\/v1\/system$/);
  button.click();
  assert.equal(button.classList.contains('is-busy'), true);
  await clock.flush();
  assert.ok(api.count(/\/api\/v1\/system$/) > before);
  await clock.tick(500);
  assert.equal(button.classList.contains('is-busy'), false);
});

test('connection probe and visibility refresh the API status', async () => {
  await boot();
  api.setRoutes(baseRoutes().map(([matcher, respond]) => [matcher, respond]));
  api.setRoutes([
    [/\/api\/v1\/healthz$/, { __error: 'down' }],
  ].concat(baseRoutes()));
  await clock.tick(15000);
  assert.equal(document.getElementById('conn-status').className, 'conn-status conn-danger');
  assert.equal(document.getElementById('conn-text').textContent, '连接中断');

  const probes = api.count(/healthz/);
  setHidden(true);
  await clock.tick(15000);
  assert.equal(api.count(/healthz/), probes);
  setHidden(false);
  document.dispatchEvent(new window.Event('visibilitychange'));
  await clock.flush();
  assert.ok(api.count(/healthz/) > probes);
});

test('active-run pill hides on errors and refreshes on the app event', async () => {
  await boot();
  const pill = document.getElementById('active-run-pill');
  api.setRoutes([[/\/api\/v1\/runs\/active$/, { __error: 'boom' }]].concat(baseRoutes()));
  await clock.tick(5000);
  assert.equal(pill.hidden, true);
  window.dispatchEvent(new window.CustomEvent('app:active-run-changed'));
  await clock.flush();
  assert.equal(pill.hidden, true);
  api.setRoutes(baseRoutes());
  window.dispatchEvent(new window.CustomEvent('app:active-run-changed'));
  await clock.flush();
  assert.equal(pill.hidden, false);
});

test('global errors surface throttled toasts and ignore aborts', async () => {
  await boot();
  const toastRoot = document.getElementById('toast-root');
  const abort = new Error('cancel');
  abort.name = 'AbortError';
  const events = [
    { reason: abort },
    { reason: new Error('first failure') },
    { reason: new Error('too soon') },
  ];
  for (const event of events) {
    const rejection = new window.Event('unhandledrejection');
    rejection.reason = event.reason;
    window.dispatchEvent(rejection);
    await clock.flush();
  }
  const toasts = toastRoot.querySelectorAll('.toast');
  assert.equal(toasts.length, 1);
  assert.match(toasts[0].textContent, /页面异常：first failure/);
  await clock.tick(4200);
  await clock.tick(200);
  const errorEvent = new window.Event('error');
  errorEvent.message = 'window exploded';
  window.dispatchEvent(errorEvent);
  await clock.flush();
  const texts = Array.from(toastRoot.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(texts.includes('页面异常：window exploded'));
  const silent = new window.Event('error');
  window.dispatchEvent(silent);
  await clock.tick(5000);
  const plainRejection = new window.Event('unhandledrejection');
  plainRejection.reason = 'plain reason';
  window.dispatchEvent(plainRejection);
  await clock.flush();
  const plainTexts = Array.from(toastRoot.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(plainTexts.includes('页面异常：plain reason'));
});

test('shell info falls back when optional endpoints fail', async () => {
  const routes = [
    [/\/api\/v1\/about$/, { go_version: 'go1.27.4' }],
    [/\/api\/v1\/system$/, { __error: 'no system' }],
    [/\/api\/v1\/host\?window=/, HOST],
    [/\/api\/v1\/scripts(\?|$)/, SCRIPTS],
    [/\/api\/v1\/runs\/active$/, { __error: 'no run' }],
    [/\/api\/v1\/runs\?/, RUNS],
  ];
  await boot(routes);
  assert.equal(document.getElementById('app-version').textContent, 'v1.1');
  assert.equal(document.getElementById('side-host-name').textContent, '本机');
  assert.equal(document.getElementById('active-run-pill').hidden, true);
  assert.match(document.getElementById('app-main').textContent, /系统信息不可用/);
});

test('boot without ECharts shows an error toast but still renders', async () => {
  const routes = baseRoutes();
  clock = installClock();
  setupPageDom();
  delete window.echarts;
  api = installApi(routes);
  window.__crestloadTestMode = true;
  if (!appModule) appModule = await import('../static/js/app.js');
  appModule.main();
  await clock.flush();
  const toasts = document.getElementById('toast-root').querySelectorAll('.toast');
  assert.equal(toasts.length, 1);
  assert.match(toasts[0].textContent, /ECharts 图表库加载失败/);
  assert.equal(window.__crestload.ready, true);
});
test('route helpers normalise missing navigation context', () => {
  setupPageDom();
  assert.equal(crumbFor(null), '概览');
  assert.equal(crumbFor({}), '概览');
  assert.equal(crumbFor({ path: '/runs/' }), '运行 / ');
  assert.equal(crumbFor({ path: '/scenario' }), '场景');
  assert.equal(crumbFor({ path: '/scenario/new' }), '场景 / 新建');
  assert.equal(crumbFor({ path: '/scenario/x' }), '场景 / 编辑');
  updateNav(null);
  assert.equal(document.querySelector('#side-nav a[data-nav="home"]').getAttribute('aria-current'), 'page');
  updateNav({ path: '/scripts' });
  assert.equal(document.querySelector('#side-nav a[data-nav="scripts"]').getAttribute('aria-current'), 'page');
  updateNav({ path: '/scenario/sc1' });
  assert.equal(document.querySelector('#side-nav a[data-nav="scenario"]').getAttribute('aria-current'), 'page');
  setConnection('weird');
  assert.equal(document.getElementById('conn-text').textContent, '连接中');
  assert.equal(document.getElementById('conn-status').className, 'conn-status conn-weird');
});

test('drawer closes when the router navigates', async () => {
  await boot();
  const menu = document.getElementById('menu-btn');
  menu.click();
  assert.equal(document.body.classList.contains('sidebar-open'), true);
  window.__crestload.router.navigate('/history');
  await clock.flush();
  assert.equal(document.body.classList.contains('sidebar-open'), false);
  assert.equal(document.getElementById('menu-btn').getAttribute('aria-expanded'), 'false');
});

test('active pill hides when no run is active and truncates long names', async () => {
  await boot();
  const pill = document.getElementById('active-run-pill');
  const label = document.getElementById('active-run-label');
  api.setRoutes([[/\/api\/v1\/runs\/active$/, { run_id: 'r9', name: 'x'.repeat(40) }]].concat(baseRoutes()));
  window.dispatchEvent(new window.CustomEvent('app:active-run-changed'));
  await clock.flush();
  assert.equal(pill.hidden, false);
  assert.equal(label.textContent.length, 6 + 24);
  api.setRoutes([[/\/api\/v1\/runs\/active$/, null]].concat(baseRoutes()));
  window.dispatchEvent(new window.CustomEvent('app:active-run-changed'));
  await clock.flush();
  assert.equal(pill.hidden, true);
  api.setRoutes([[/\/api\/v1\/runs\/active$/, { run_id: 'only-id' }]].concat(baseRoutes()));
  window.dispatchEvent(new window.CustomEvent('app:active-run-changed'));
  await clock.flush();
  assert.equal(pill.hidden, false);
  assert.match(label.textContent, /only-id/);
});

test('boot tolerates a minimal shell and missing optional payloads', async () => {
  clock = installClock();
  setupPageDom('<!doctype html><html data-theme="dark"><head></head><body><main id="app-main"></main></body></html>');
  delete window.__crestload;
  api = installApi([
    [/\/api\/v1\/about$/, { version: '2.0.0', go_version: 'go1.27.4' }],
    [/\/api\/v1\/system$/, { hostname: 'bare-host' }],
    [/\/api\/v1\/healthz$/, {}],
    [/\/api\/v1\/host\?window=/, HOST],
    [/\/api\/v1\/runs\/active$/, null],
    [/\/api\/v1\/scripts(\?|$)/, SCRIPTS],
    [/\/api\/v1\/runs\?/, RUNS],
  ]);
  window.__crestloadTestMode = true;
  if (!appModule) appModule = await import('../static/js/app.js');
  appModule.main();
  await clock.flush();
  assert.equal(window.__crestload.ready, true);
  assert.equal(window.__crestload.version, '2.0.0');
  assert.equal(window.__crestload.router.routes.length, 10);
});

test('about failures leave the version badge untouched', async () => {
  const routes = [
    [/\/api\/v1\/about$/, { __error: 'no about' }],
    [/\/api\/v1\/system$/, { hostname: 'host-only', os: '' }],
    [/\/api\/v1\/healthz$/, {}],
    [/\/api\/v1\/host\?window=/, HOST],
    [/\/api\/v1\/runs\/active$/, null],
    [/\/api\/v1\/scripts(\?|$)/, SCRIPTS],
    [/\/api\/v1\/runs\?/, RUNS],
  ];
  await boot(routes);
  assert.equal(document.getElementById('app-version').textContent, 'v1.1');
  assert.equal(document.getElementById('side-host-name').textContent, 'host-only');
});
test('about payloads without optional fields keep the fallback title', async () => {
  const routes = [
    [/\/api\/v1\/about$/, { version: '1.5.0' }],
    [/\/api\/v1\/system$/, { hostname: 'host-only' }],
    [/\/api\/v1\/healthz$/, {}],
    [/\/api\/v1\/host\?window=/, HOST],
    [/\/api\/v1\/runs\/active$/, null],
    [/\/api\/v1\/scripts(\?|$)/, SCRIPTS],
    [/\/api\/v1\/runs\?/, RUNS],
  ];
  await boot(routes);
  assert.equal(document.getElementById('app-version').textContent, 'v1.5.0');
  assert.equal(document.getElementById('app-version').title, 'Crestload 1.5.0');
  assert.equal(window.__crestload.version, '1.5.0');
});
