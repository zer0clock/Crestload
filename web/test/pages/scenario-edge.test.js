import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import {
  click,
  installApi,
  makeCtx,
  renderPage,
  setValue,
  setupPageDom,
  teardownPage,
} from '../helpers/page-harness.js';
import { SCENARIO_LIST } from '../helpers/scenario-fixtures.js';
import { scenarioPage } from '../../static/js/pages/scenario.js';

let clock;
let api;
let cleanup;
let navigations;

function scriptOf(id, content) {
  return { id, name: id, type: 'yaml', content: JSON.stringify(content), hash: 'sha256:x', size: 10, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' };
}

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes);
  const ctx = makeCtx({ path: options.path || '/scenario', params: options.params || {}, query: options.query });
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function builderRoutes(content) {
  return [
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, scriptOf('sc1', content)],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ];
}

function confirmDialog(confirm) {
  const dialog = document.querySelector('dialog.modal');
  assert.ok(dialog);
  click(dialog.querySelector(confirm ? '[data-role="confirm"]' : '[data-role="cancel"]'));
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('landing opens scripts, creates a new draft and retries load errors', async () => {
  await boot([[/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST]], { path: '/scenario' });
  click(document.querySelector('[data-action="open"]'));
  assert.equal(navigations[navigations.length - 1][0], '/scenario/sc1');
  click(document.querySelector('[data-action="new"]'));
  assert.equal(navigations[navigations.length - 1][0], '/scenario/new');

  let fail = true;
  await boot([[/\/api\/v1\/scripts\?limit=200/, () => (fail ? { __error: 'list down' } : SCENARIO_LIST)]], { path: '/scenario' });
  assert.match(document.getElementById('app-main').textContent, /加载失败/);
  fail = false;
  click(document.querySelector('[data-role="retry"]'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /场景列表/);
});

test('builder load errors show the error state', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, { __error: 'script down' }],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  assert.match(document.getElementById('app-main').textContent, /加载失败/);
});

test('empty model shows empty transaction and endpoint states', async () => {
  const model = { version: 2, name: 'empty', defaults: { base_url: 'http://x' }, endpoints: [], transactions: [] };
  await boot(builderRoutes(model), { path: '/scenario/sc1', params: { id: 'sc1' } });
  assert.match(document.getElementById('scenario-main').textContent, /还没有事务/);
  click(document.querySelector('[data-section="endpoints"]'));
  assert.match(document.getElementById('scenario-main').textContent, /还没有接口/);
  click(document.querySelector('[data-section="transactions"]'));
  click(document.querySelector('[data-action="add-transaction"]'));
  assert.equal(document.querySelectorAll('.sc-transaction').length, 1);
  click(document.querySelector('[data-action="add-step"][data-index="0"]'));
  await clock.flush();
});

test('set and invalid steps render', async () => {
  const model = {
    version: 2,
    name: 'steps',
    defaults: { base_url: 'http://x' },
    endpoints: [{ name: 'health', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } }],
    transactions: [{ name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ set: { name: 'x', value: '1' } }, { foo: 1 }, { endpoint: 'health' }] }],
  };
  await boot(builderRoutes(model), { path: '/scenario/sc1', params: { id: 'sc1' } });
  const text = document.getElementById('scenario-main').textContent;
  assert.match(text, /set/);
  assert.match(text, /无效步骤/);
});

test('unknown connection kind renders fallback details and muted tone', async () => {
  const model = {
    version: 2,
    name: 'bogus',
    defaults: { base_url: 'http://x' },
    connections: [{ name: 'c', kind: 'bogus' }],
    endpoints: [
      { name: 'bad', protocol: 'bogus' },
      { name: 'health', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } },
    ],
    transactions: [{ name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'bad' }] }],
  };
  await boot(builderRoutes(model), { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-section="connections"]'));
  assert.match(document.getElementById('scenario-main').textContent, /未配置/);
  click(document.querySelector('[data-action="select-connection"]'));
  assert.match(document.getElementById('scenario-main').textContent, /未配置/);
  click(document.querySelector('[data-section="endpoints"]'));
  assert.equal(document.querySelectorAll('[data-action="select-endpoint"]').length, 2);
  click(document.querySelectorAll('[data-action="select-endpoint"]')[0]);
  assert.match(document.getElementById('scenario-main').textContent, /bogus/);
});

test('delete endpoint and connection respect confirmation and success paths', async () => {
  const model = {
    version: 2,
    name: 'delete',
    defaults: { base_url: 'http://x' },
    connections: [{ name: 'db', kind: 'mysql', mysql: { host: 'h', user: 'u', password: '', database: 'd', port: 3306, max_open: 4, max_idle: 2, tls: 'disabled', conn_max_lifetime_ms: 1000, dial_timeout_ms: 1000, params: {} } }],
    endpoints: [{ name: 'e', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } }],
    transactions: [{ name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'e' }] }],
  };
  await boot(builderRoutes(model), { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-section="endpoints"]'));
  click(document.querySelector('[data-action="delete-endpoint"]'));
  confirmDialog(false);
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-action="select-endpoint"]').length, 1);
  click(document.querySelector('[data-action="delete-endpoint"]'));
  confirmDialog(true);
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-action="select-endpoint"]').length, 0);
  click(document.querySelector('[data-section="connections"]'));
  click(document.querySelector('[data-action="delete-connection"]'));
  confirmDialog(false);
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-action="select-connection"]').length, 1);
  click(document.querySelector('[data-action="delete-connection"]'));
  confirmDialog(true);
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-action="select-connection"]').length, 0);
});

test('delete scenario error is reported', async () => {
  const model = { version: 2, name: 'x', defaults: { base_url: 'http://x' }, endpoints: [], transactions: [] };
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, (call) => (call.method === 'DELETE' ? { __error: 'delete failed' } : scriptOf('sc1', model))],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-action="delete"]'));
  confirmDialog(true);
  await clock.flush();
  assert.match(document.body.textContent, /删除失败/);
});

test('import trigger, read errors and import from a saved route', async () => {
  const model = { version: 2, name: 'x', defaults: { base_url: 'http://x' }, endpoints: [{ name: 'e', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } }], transactions: [{ name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'e' }] }] };
  await boot(builderRoutes(model), { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-action="import"]'));
  setValue(document.querySelector('[data-set="name"]'), 'dirty', 'input');
  const input = document.getElementById('scenario-import-input');
  const badFile = { text: async () => { throw new Error('read boom'); } };
  Object.defineProperty(input, 'files', { configurable: true, value: [badFile] });
  input.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  assert.match(document.body.textContent, /读取文件失败/);

  const next = { version: 2, name: 'imported', defaults: { base_url: 'http://x' }, endpoints: [], transactions: [] };
  const file = { text: async () => JSON.stringify(next) };
  const goodInput = document.getElementById('scenario-import-input');
  Object.defineProperty(goodInput, 'files', { configurable: true, value: [file] });
  goodInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  confirmDialog(true);
  await clock.flush();
  assert.equal(navigations[navigations.length - 1][0], '/scenario/new');
});
