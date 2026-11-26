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
import {
  FULL_SCENARIO_SCRIPT,
  SCENARIO_LIST,
  makeScenario,
} from '../helpers/scenario-fixtures.js';
import { scenarioPage } from '../../static/js/pages/scenario.js';
import { createDefaultScenario } from '../../static/js/scenario-model.js';

let clock;
let api;
let cleanup;
let navigations;

function bootFull(routes) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ]);
  const ctx = makeCtx({ path: '/scenario/sc1', params: { id: 'sc1' } });
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function bootNew(routes) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ]);
  const ctx = makeCtx({ path: '/scenario/new', params: { id: 'new' } });
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function action(name, selector) {
  const node = document.querySelector(selector || ('[data-action="' + name + '"]'));
  assert.ok(node, 'missing action ' + name + ' ' + (selector || ''));
  click(node);
}

function field(path) {
  return document.querySelector('[data-set="' + path + '"]');
}

function setField(path, value, eventName) {
  const node = field(path);
  assert.ok(node, 'missing field ' + path);
  setValue(node, value, eventName || (node.type === 'checkbox' || node.tagName === 'SELECT' ? 'change' : 'input'));
}

function tab(name) {
  click(document.querySelector('[data-section="' + name + '"]'));
}

function selectEndpoint(index) {
  const buttons = document.querySelectorAll('[data-action="select-endpoint"]');
  click(buttons[index]);
}

function selectConnection(index) {
  const buttons = document.querySelectorAll('[data-action="select-connection"]');
  click(buttons[index]);
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('transaction editor edits fields and steps', async () => {
  await bootNew();
  setField('transactions.0.name', 'browse');
  setField('transactions.0.weight', 5);
  setField('transactions.0.wait_ms.min_ms', 10);
  setField('transactions.0.wait_ms.max_ms', 20);
  setValue(field('transactions.0.continue_on_error'), true, 'change');
  action('add-transaction');
  assert.equal(document.querySelectorAll('.sc-transaction').length, 2);
  action('add-step', '[data-action="add-step"][data-index="0"]');
  assert.equal(document.querySelectorAll('.sc-transaction')[0].querySelectorAll('.sc-step').length, 2);
  action('add-sleep', '[data-action="add-sleep"][data-index="0"]');
  assert.equal(document.querySelectorAll('.sc-transaction')[0].querySelectorAll('.sc-step').length, 3);
  const sleepMin = document.querySelector('[data-sleep-field="min_ms"]');
  setValue(sleepMin, 5, 'change');
  const sleepMax = document.querySelector('[data-sleep-field="max_ms"]');
  setValue(sleepMax, 8, 'change');
  action('move-step', '[data-action="move-step"][data-index="0"][data-step="2"][data-delta="-1"]');
  action('delete-step', '[data-action="delete-step"][data-index="0"][data-step="0"]');
  action('delete-transaction', '[data-action="delete-transaction"][data-index="1"]');
  assert.equal(document.querySelectorAll('.sc-transaction').length, 1);
  const select = document.querySelector('[data-step-endpoint][data-tx="0"][data-step="1"]');
  setValue(select, 'health', 'change');
  assert.equal(select.value, 'health');
});

test('endpoint editor covers HTTP fields and map/list/extract editors', async () => {
  await bootNew();
  tab('endpoints');
  selectEndpoint(0);
  setField('endpoints.0.http.method', 'POST');
  setField('endpoints.0.http.path', '/api/x');
  setField('endpoints.0.http.body', '{"a":1}');
  setField('endpoints.0.http.timeout_ms', 1500);
  setValue(field('endpoints.0.http.continue_on_error'), true, 'change');
  setValue(document.querySelector('[data-status-path="endpoints.0.http.expect.status"]'), '200, 201', 'change');
  setField('endpoints.0.http.expect.body_contains', 'ok');
  action('add-map-row', '[data-action="add-map-row"][data-path="endpoints.0.http.headers"]');
  action('add-map-row', '[data-action="add-map-row"][data-path="endpoints.0.http.expect.json"]');
  const headerRow = document.querySelector('[data-map-path="endpoints.0.http.headers"]');
  setValue(headerRow.querySelector('[data-map-key]'), 'X-Test', 'change');
  setValue(headerRow.querySelector('[data-map-value]'), 'v', 'change');
  action('add-map-row', '[data-action="add-map-row"][data-path="endpoints.0.http.headers"]');
  const rows = document.querySelectorAll('[data-map-path="endpoints.0.http.headers"]');
  action('delete-map-row', '[data-action="delete-map-row"][data-path="endpoints.0.http.headers"][data-index="1"]');
  assert.equal(document.querySelectorAll('[data-map-path="endpoints.0.http.headers"]').length, 1);
  action('add-extract', '[data-action="add-extract"][data-path="endpoints.0.http.extract"]');
  const extractRow = document.querySelector('[data-extract-path="endpoints.0.http.extract"]');
  setValue(extractRow.querySelector('[data-extract-name]'), 'token', 'change');
  setValue(extractRow.querySelector('[data-extract-kind]'), 'header', 'change');
  setValue(extractRow.querySelector('[data-extract-expr]'), 'X-Token', 'change');
  setValue(extractRow.querySelector('[data-extract-group]'), 2, 'change');
  setValue(extractRow.querySelector('[data-extract-required]'), false, 'change');
  action('add-extract', '[data-action="add-extract"][data-path="endpoints.0.http.extract"]');
  action('delete-extract', '[data-action="delete-extract"][data-path="endpoints.0.http.extract"][data-index="1"]');
  assert.equal(document.querySelectorAll('[data-extract-path="endpoints.0.http.extract"]').length, 1);
  const endpointName = document.querySelector('[data-rename-endpoint]');
  setValue(endpointName, 'http-renamed', 'change');
  await clock.flush();
  assert.equal(document.querySelector('[data-rename-endpoint]').value, 'http-renamed');
});

test('endpoint editor covers websocket, mysql, clickhouse and kafka fields', async () => {
  await bootNew();
  tab('endpoints');
  action('add-endpoint', '[data-action="add-endpoint"][data-protocol="websocket"]');
  selectEndpoint(document.querySelectorAll('[data-action="select-endpoint"]').length - 1);
  setField('endpoints.1.websocket.url', 'ws://localhost/ws');
  setField('endpoints.1.websocket.send', 'hello');
  setField('endpoints.1.websocket.send_type', 'binary', 'change');
  setValue(field('endpoints.1.websocket.reuse'), true, 'change');
  setField('endpoints.1.websocket.expect.body_contains', 'pong');
  action('add-endpoint', '[data-action="add-endpoint"][data-protocol="mysql"]');
  const mysqlIndex = document.querySelectorAll('[data-action="select-endpoint"]').length - 1;
  selectEndpoint(mysqlIndex);
  setField('endpoints.' + mysqlIndex + '.mysql.sql', 'SELECT 1');
  setField('endpoints.' + mysqlIndex + '.mysql.mode', 'exec', 'change');
  setField('endpoints.' + mysqlIndex + '.mysql.max_rows', 5);
  action('add-list-row', '[data-action="add-list-row"][data-path="endpoints.' + mysqlIndex + '.mysql.args"]');
  const argRow = document.querySelector('[data-list-path="endpoints.' + mysqlIndex + '.mysql.args"]');
  setValue(argRow.querySelector('[data-list-value]'), 'x', 'change');
  action('add-list-row', '[data-action="add-list-row"][data-path="endpoints.' + mysqlIndex + '.mysql.args"]');
  action('delete-list-row', '[data-action="delete-list-row"][data-path="endpoints.' + mysqlIndex + '.mysql.args"][data-index="1"]');
  action('add-endpoint', '[data-action="add-endpoint"][data-protocol="clickhouse"]');
  const ckIndex = document.querySelectorAll('[data-action="select-endpoint"]').length - 1;
  selectEndpoint(ckIndex);
  setField('endpoints.' + ckIndex + '.clickhouse.query', 'SELECT count()');
  action('add-endpoint', '[data-action="add-endpoint"][data-protocol="kafka"]');
  const kafkaIndex = document.querySelectorAll('[data-action="select-endpoint"]').length - 1;
  selectEndpoint(kafkaIndex);
  setField('endpoints.' + kafkaIndex + '.kafka.topic', 'topic');
  setField('endpoints.' + kafkaIndex + '.kafka.key', 'k');
  setField('endpoints.' + kafkaIndex + '.kafka.value', 'v');
  action('add-map-row', '[data-action="add-map-row"][data-path="endpoints.' + kafkaIndex + '.kafka.headers"]');
  setField('endpoints.' + kafkaIndex + '.kafka.action', 'consume', 'change');
  await clock.flush();
  setField('endpoints.' + kafkaIndex + '.kafka.topic', 'topic');
  setField('endpoints.' + kafkaIndex + '.kafka.group', 'g');
  setField('endpoints.' + kafkaIndex + '.kafka.start', 'earliest', 'change');
  setField('endpoints.' + kafkaIndex + '.kafka.max_records', 2);
  setField('endpoints.' + kafkaIndex + '.kafka.min_records', 0);
  action('delete-endpoint', '[data-action="delete-endpoint"][data-index="' + kafkaIndex + '"]');
  await clock.flush();
});
test('extract fallback kind and step endpoint changes are handled', async () => {
  const model = {
    version: 2,
    name: 'branch',
    defaults: { base_url: 'http://x' },
    endpoints: [
      { name: 'e1', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: { n: {}, h: { header: 'X' }, j: { json: 'a' } }, timeout_ms: 0, continue_on_error: false } },
      { name: 'e2', protocol: 'http', http: { method: 'GET', path: '/y', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } },
    ],
    transactions: [{ name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'e1' }] }],
  };
  await bootFull([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, { id: 'sc1', name: 'branch', type: 'yaml', content: JSON.stringify(model), hash: 'sha256:x', size: 1, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }],
  ]);
  click(document.querySelector('[data-section="endpoints"]'));
  selectEndpoint(0);
  const exprs = document.querySelectorAll('[data-extract-path="endpoints.0.http.extract"] [data-extract-expr]');
  assert.equal(exprs.length, 3);
  setValue(exprs[0], 'abc', 'change');
  setValue(exprs[1], 'X-New', 'change');
  setValue(exprs[2], 'newpath', 'change');
  click(document.querySelector('[data-section="transactions"]'));
  const select = document.querySelector('[data-step-endpoint]');
  setValue(select, 'e2', 'change');
  assert.equal(select.value, 'e2');
});
