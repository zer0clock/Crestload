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

const MODEL = {
  version: 2,
  name: 'late',
  defaults: { base_url: 'http://x' },
  endpoints: [{ name: 'e', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } }],
  transactions: [{ name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'e' }] }],
};

let clock;
let api;
let cleanup;
let controller;
let navigations;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes);
  const ctx = makeCtx({ path: options.path || '/scenario/sc1', params: options.params || { id: 'sc1' } });
  controller = ctx.controller;
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function scriptRoutes(validateRoute) {
  return [
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, { id: 'sc1', name: 'late', type: 'yaml', content: JSON.stringify(MODEL), hash: 'sha256:x', size: 1, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }],
    [/\/api\/v1\/scripts\/validate/, validateRoute || { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ];
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('landing handles empty, null and aborted payloads', async () => {
  await boot([[/\/api\/v1\/scripts\?limit=200/, { items: [], total: 0 }]], { path: '/scenario', params: {} });
  assert.match(document.getElementById('app-main').textContent, /还没有场景/);
  await boot([[/\/api\/v1\/scripts\?limit=200/, null]], { path: '/scenario', params: {} });
  assert.match(document.getElementById('app-main').textContent, /还没有场景/);
  await boot([[/\/api\/v1\/scripts\?limit=200/, { __abort: true }]], { path: '/scenario', params: {} });
});

test('landing ignores late results after cleanup or abort', async () => {
  let release;
  await boot([[/\/api\/v1\/scripts\?limit=200/, () => new Promise((resolve) => { release = resolve; })]], { path: '/scenario', params: {} });
  cleanup();
  cleanup = null;
  release(new Response(JSON.stringify(SCENARIO_LIST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  let release2;
  await boot([[/\/api\/v1\/scripts\?limit=200/, () => new Promise((resolve) => { release2 = resolve; })]], { path: '/scenario', params: {} });
  controller.abort();
  release2(new Response(JSON.stringify(SCENARIO_LIST), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('openScript ignores late results, aborts and destroy flags', async () => {
  let release;
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, () => new Promise((resolve) => { release = resolve; })],
  ]);
  cleanup();
  cleanup = null;
  release(new Response(JSON.stringify({ id: 'sc1', name: 'x', type: 'yaml', content: JSON.stringify(MODEL) }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, { __abort: true }],
  ]);
  assert.equal(document.getElementById('app-main').textContent !== '', true);
});

test('delete scenario handles cancel, late results and aborts', async () => {
  await boot(scriptRoutes());
  click(document.querySelector('[data-action="delete"]'));
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
  let release;
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, () => new Promise((resolve) => { release = resolve; })],
  ]);
  click(document.querySelector('[data-action="delete"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  cleanup();
  cleanup = null;
  release(new Response('{}', { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, (call) => (call.method === 'DELETE' ? { __abort: true } : { id: 'sc1', name: 'x', type: 'yaml', content: JSON.stringify(MODEL) })],
  ]);
  click(document.querySelector('[data-action="delete"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
});

test('save handles double click, late results and aborts', async () => {
  let release;
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts$/, () => new Promise((resolve) => { release = resolve; })],
  ], { path: '/scenario/new', params: { id: 'new' } });
  click(document.querySelector('[data-action="save"]'));
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
  cleanup();
  cleanup = null;
  release(new Response(JSON.stringify({ id: 'n1', name: 'late' }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts$/, { __abort: true }],
  ], { path: '/scenario/new', params: { id: 'new' } });
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
});

test('validate handles late results, aborts and errors without line numbers', async () => {
  await boot(scriptRoutes({ valid: false, type: 'yaml', errors: [{ message: 'no line' }], warnings: [] }));
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
  assert.match(document.querySelector('.scenario-issues').textContent, /no line/);

  let release;
  await boot(scriptRoutes(() => new Promise((resolve) => { release = resolve; })));
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
  cleanup();
  cleanup = null;
  release(new Response(JSON.stringify({ valid: true }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot(scriptRoutes({ __abort: true }));
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
});

test('step same value and empty-name deletes are handled', async () => {
  await boot(scriptRoutes());
  const stepSelect = document.querySelector('[data-step-endpoint]');
  setValue(stepSelect, stepSelect.value, 'change');

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, { id: 'sc1', name: 'empty', type: 'yaml', content: JSON.stringify(Object.assign({}, MODEL, {
      connections: [{ name: '', kind: 'mysql', mysql: { host: '', port: 3306, user: '', password: '', database: '', params: {}, tls: 'disabled', max_open: 1, max_idle: 1, conn_max_lifetime_ms: 1, dial_timeout_ms: 100 } }],
      endpoints: [{ name: '', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } }],
      transactions: [{ name: '', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, steps: [{ endpoint: '' }] }],
    })) }],
  ]);
  click(document.querySelector('[data-section="endpoints"]'));
  click(document.querySelector('[data-action="delete-endpoint"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  click(document.querySelector('[data-section="connections"]'));
  click(document.querySelector('[data-action="delete-connection"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
});
