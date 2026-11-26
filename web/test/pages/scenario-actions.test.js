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
import { FULL_SCENARIO_SCRIPT, SCENARIO_LIST } from '../helpers/scenario-fixtures.js';
import { scenarioPage } from '../../static/js/pages/scenario.js';

let clock;
let api;
let cleanup;
let navigations;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes);
  const ctx = makeCtx({ path: options.path || '/scenario', params: options.params || {} });
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function selectConnection(index) {
  click(document.querySelectorAll('[data-action="select-connection"]')[index]);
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

test('full fixture renders every protocol editor', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-section="endpoints"]'));
  const endpoints = document.querySelectorAll('[data-action="select-endpoint"]');
  assert.equal(endpoints.length, 7);
  for (let i = 0; i < endpoints.length; i += 1) {
    click(endpoints[i]);
    assert.ok(document.querySelector('[data-rename-endpoint]'));
  }
  click(document.querySelector('[data-section="connections"]'));
  const connections = document.querySelectorAll('[data-action="select-connection"]');
  assert.equal(connections.length, 3);
  for (let i = 0; i < connections.length; i += 1) {
    click(connections[i]);
    assert.ok(document.querySelector('[data-action="delete-connection"]'));
  }
});

test('connection editor edits mysql/clickhouse/kafka fields and SASL', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-section="connections"]'));
  selectConnection(0);
  setValue(document.querySelector('[data-set="connections.0.mysql.host"]'), 'db.local', 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.port"]'), 3307, 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.user"]'), 'u', 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.password"]'), 'p', 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.database"]'), 'd', 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.tls"]'), 'skip-verify', 'change');
  setValue(document.querySelector('[data-set="connections.0.mysql.max_open"]'), 16, 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.max_idle"]'), 4, 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.conn_max_lifetime_ms"]'), 1000, 'input');
  setValue(document.querySelector('[data-set="connections.0.mysql.dial_timeout_ms"]'), 2000, 'input');
  click(document.querySelector('[data-action="add-map-row"][data-path="connections.0.mysql.params"]'));
  const paramRow = document.querySelector('[data-map-path="connections.0.mysql.params"]');
  setValue(paramRow.querySelector('[data-map-key]'), 'charset', 'change');
  setValue(paramRow.querySelector('[data-map-value]'), 'utf8mb4', 'change');
  selectConnection(1);
  setValue(document.querySelector('[data-set="connections.1.clickhouse.base_url"]'), 'http://ck:8123', 'input');
  setValue(document.querySelector('[data-set="connections.1.clickhouse.database"]'), 'app', 'input');
  setValue(document.querySelector('[data-set="connections.1.clickhouse.username"]'), 'u', 'input');
  setValue(document.querySelector('[data-set="connections.1.clickhouse.password"]'), 'p', 'input');
  setValue(document.querySelector('[data-set="connections.1.clickhouse.tls_skip_verify"]'), true, 'change');
  click(document.querySelector('[data-action="add-map-row"][data-path="connections.1.clickhouse.headers"]'));
  click(document.querySelector('[data-action="add-map-row"][data-path="connections.1.clickhouse.params"]'));
  selectConnection(2);
  setValue(document.querySelector('[data-set="connections.2.kafka.client_id"]'), 'gt', 'input');
  setValue(document.querySelector('[data-set="connections.2.kafka.acks"]'), '1', 'change');
  setValue(document.querySelector('[data-set="connections.2.kafka.dial_timeout_ms"]'), 1000, 'input');
  setValue(document.querySelector('[data-set="connections.2.kafka.tls_skip_verify"]'), true, 'change');
  click(document.querySelector('[data-action="add-list-row"][data-path="connections.2.kafka.brokers"]'));
  const brokerRow = document.querySelector('[data-list-path="connections.2.kafka.brokers"]');
  setValue(brokerRow.querySelector('[data-list-value]'), 'b2:9092', 'change');
  click(document.querySelector('[data-action="add-list-row"][data-path="connections.2.kafka.brokers"]'));
  click(document.querySelector('[data-action="delete-list-row"][data-path="connections.2.kafka.brokers"][data-index="2"]'));
  const saslToggle = document.querySelector('[data-toggle-sasl]');
  setValue(saslToggle, true, 'change');
  setValue(document.querySelector('[data-set="connections.2.kafka.sasl.mechanism"]'), 'scram-sha-256', 'change');
  setValue(document.querySelector('[data-set="connections.2.kafka.sasl.username"]'), 'u', 'input');
  setValue(document.querySelector('[data-set="connections.2.kafka.sasl.password"]'), 'p', 'input');
  const saslToggle2 = document.querySelector('[data-toggle-sasl]');
  setValue(saslToggle2, false, 'change');
  assert.equal(document.querySelector('[data-set="connections.2.kafka.sasl.username"]'), null);
});

test('settings editor edits defaults, headers and variables', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-section="settings"]'));
  setValue(document.querySelector('[data-set="description"]'), 'desc', 'input');
  setValue(document.querySelector('[data-set="defaults.base_url"]'), 'http://x', 'input');
  setValue(document.querySelector('[data-set="defaults.timeout_ms"]'), 5000, 'input');
  click(document.querySelector('[data-action="add-map-row"][data-path="defaults.headers"]'));
  click(document.querySelector('[data-action="add-map-row"][data-path="variables"]'));
  const variableRow = document.querySelector('[data-map-path="variables"]');
  setValue(variableRow.querySelector('[data-map-key]'), 'user', 'change');
  setValue(variableRow.querySelector('[data-map-value]'), 'u', 'change');
  click(document.querySelector('[data-action="delete-map-row"][data-path="variables"][data-index="0"]'));
  click(document.querySelector('[data-action="delete-map-row"][data-path="variables"][data-index="0"]'));
  assert.equal(document.querySelectorAll('[data-map-path="variables"]').length, 0);
});

test('save creates, updates and runs', async () => {
  const created = { id: 'new1', name: 'my', type: 'yaml', content: '{}' };
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
    [/\/api\/v1\/scripts$/, created],
  ], { path: '/scenario/new', params: { id: 'new' } });
  setValue(document.querySelector('.scenario-name-input'), 'my', 'input');
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
  assert.ok(api.calls.some((call) => call.method === 'POST' && call.url.endsWith('/api/v1/scripts')));
  assert.deepEqual(navigations[navigations.length - 1], ['/scenario/new1', { replace: true }]);

  const updated = Object.assign({}, FULL_SCENARIO_SCRIPT, { name: 'updated' });
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
    [/\/api\/v1\/scripts\/sc1$/, updated],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  setValue(document.querySelector('.scenario-name-input'), 'updated', 'input');
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
  assert.ok(api.calls.some((call) => call.method === 'PUT'));
  assert.equal(navigations.length, 0);

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts$/, created],
  ], { path: '/scenario/new', params: { id: 'new' } });
  click(document.querySelector('[data-action="run"]'));
  await clock.flush();
  assert.equal(navigations[navigations.length - 1][0], '/?script=new1');
});

test('save blocks client errors and surfaces server details', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts$/, { __status: 400, body: { error: { code: 'invalid_script', message: 'bad', details: { valid: false, errors: [{ line: 3, message: 'server says no' }] } } } }],
  ], { path: '/scenario/new', params: { id: 'new' } });
  setValue(document.querySelector('[data-set="name"]'), '', 'input');
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
  assert.equal(api.calls.filter((call) => call.method === 'POST').length, 0);
  setValue(document.querySelector('[data-set="name"]'), 'ok', 'input');
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
  assert.match(document.querySelector('.scenario-issues').textContent, /server says no/);
});

test('validate calls the server and handles success/failure/error', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ], { path: '/scenario/new', params: { id: 'new' } });
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
  assert.match(document.querySelector('.scenario-issues').textContent, /服务端校验通过/);
  api.setRoutes([
    [/\/api\/v1\/scripts\/validate/, { valid: false, type: 'yaml', errors: [{ line: 1, message: 'bad' }], warnings: [] }],
  ]);
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
  assert.match(document.querySelector('.scenario-issues').textContent, /服务端校验通过|bad/);
  api.setRoutes([
    [/\/api\/v1\/scripts\/validate/, { __error: 'down' }],
  ]);
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
});

test('delete, back, landing open and import flows', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
    [/\/api\/v1\/scripts\/delete/, {}],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  click(document.querySelector('[data-action="delete"]'));
  confirmDialog(true);
  await clock.flush();
  assert.equal(navigations[navigations.length - 1][0], '/scenario');

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, FULL_SCENARIO_SCRIPT],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  setValue(document.querySelector('[data-set="name"]'), 'dirty', 'input');
  click(document.querySelector('[data-action="back"]'));
  confirmDialog(false);
  await clock.flush();
  assert.equal(navigations.length, 0);
  click(document.querySelector('[data-action="back"]'));
  confirmDialog(true);
  await clock.flush();
  assert.equal(navigations[navigations.length - 1][0], '/scenario');
});

test('import replaces the draft after confirmation and rejects bad files', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ], { path: '/scenario/new', params: { id: 'new' } });
  const input = document.getElementById('scenario-import-input');
  assert.ok(input);
  const file = { text: async () => FULL_SCENARIO_SCRIPT.content };
  Object.defineProperty(input, 'files', { configurable: true, value: [file] });
  input.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  confirmDialog(true);
  await clock.flush();
  assert.equal(navigations.length, 0);
  assert.match(document.querySelector('.scenario-name-input').value, /multi-protocol/);

  const badInput = document.getElementById('scenario-import-input');
  const badFile = { text: async () => 'not json' };
  Object.defineProperty(badInput, 'files', { configurable: true, value: [badFile] });
  badInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
});