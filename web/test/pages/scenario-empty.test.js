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

const EMPTY_MODEL = {"version":2,"name":"","description":"","defaults":{"base_url":"","timeout_ms":0,"headers":{}},"variables":{},"connections":[{"name":"","kind":"mysql","mysql":{"host":"","port":0,"user":"","password":"","database":"","params":{},"tls":"","max_open":0,"max_idle":0,"conn_max_lifetime_ms":0,"dial_timeout_ms":0}},{"name":"","kind":"clickhouse","clickhouse":{"base_url":"","database":"","username":"","password":"","headers":{},"params":{},"tls_skip_verify":false}},{"name":"","kind":"kafka","kafka":{"brokers":[],"client_id":"","tls_skip_verify":false,"acks":"","dial_timeout_ms":0,"sasl":{"mechanism":"","username":"","password":""}}}],"endpoints":[{"name":"","protocol":"http","http":{"method":"","path":"","headers":{},"body":"","expect":{"status":200,"json":"x"},"extract":{"r":{"regex":"x"},"h":{"header":"X"},"j":{"json":"a"},"n":{}},"timeout_ms":0,"continue_on_error":false}},{"name":"","protocol":"websocket","websocket":{"url":"","headers":{},"send_type":"","send":"","expect":{},"extract":{},"timeout_ms":0,"reuse":false,"continue_on_error":false}},{"name":"","protocol":"mysql","mysql":{"connection":"","mode":"","sql":"","args":[],"max_rows":0,"expect":{},"extract":{},"timeout_ms":0,"continue_on_error":false}},{"name":"","protocol":"clickhouse","clickhouse":{"connection":"","query":"","expect":{},"extract":{},"timeout_ms":0,"continue_on_error":false}},{"name":"","protocol":"kafka","kafka":{"connection":"","action":"","topic":"","key":"","value":"","headers":{},"group":"","start":"","max_records":0,"min_records":0,"expect":{},"extract":{},"timeout_ms":0,"continue_on_error":false}},{"name":"","protocol":"kafka","kafka":{"connection":"","action":"consume","topic":"","group":"","start":"","max_records":0,"min_records":0,"headers":{},"expect":{},"extract":{},"timeout_ms":0,"continue_on_error":false}}],"transactions":[{"name":"","weight":0,"wait_ms":{"min_ms":0,"max_ms":0},"continue_on_error":false,"steps":[]}]};

let clock;
let api;
let cleanup;
let navigations;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes);
  const ctx = makeCtx({ path: options.path || '/scenario/sc1', params: options.params || { id: 'sc1' } });
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function routesFor(content) {
  return [
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, { id: 'sc1', name: 'empty', type: 'yaml', content: JSON.stringify(content), hash: 'sha256:x', size: 1, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ];
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('empty model exercises every fallback in editors', async () => {
  await boot(routesFor(EMPTY_MODEL));
  assert.match(document.querySelector('.scenario-preview').textContent, /\(未命名\)/);
  click(document.querySelector('[data-section="settings"]'));
  assert.equal(document.querySelector('[data-set="description"]').value, '');
  click(document.querySelector('[data-section="endpoints"]'));
  const endpointButtons = document.querySelectorAll('[data-action="select-endpoint"]');
  assert.equal(endpointButtons.length, 6);
  for (let i = 0; i < endpointButtons.length; i += 1) {
    click(document.querySelectorAll('[data-action="select-endpoint"]')[i]);
    assert.ok(document.querySelector('[data-rename-endpoint]'));
  }
  click(document.querySelectorAll('[data-action="select-endpoint"]')[0]);
  const status = document.querySelector('[data-status-path="endpoints.0.http.expect.status"]');
  setValue(status, '', 'change');
  click(document.querySelector('[data-action="add-map-row"][data-path="endpoints.0.http.headers"]'));
  click(document.querySelector('[data-action="add-map-row"][data-path="endpoints.0.http.headers"]'));
  assert.equal(document.querySelectorAll('[data-map-path="endpoints.0.http.headers"]').length, 2);
  const mapRow = document.querySelector('[data-map-path="endpoints.0.http.headers"]');
  setValue(mapRow.querySelector('[data-map-key]'), '', 'change');
  const mapRows = document.querySelectorAll('[data-map-path="endpoints.0.http.headers"]');
  setValue(mapRows[0].querySelector('[data-map-key]'), 'key', 'change');
  click(document.querySelector('[data-action="add-extract"][data-path="endpoints.0.http.extract"]'));
  click(document.querySelector('[data-action="add-extract"][data-path="endpoints.0.http.extract"]'));
  const extractRows = document.querySelectorAll('[data-extract-path="endpoints.0.http.extract"]');
  setValue(extractRows[0].querySelector('[data-extract-name]'), '', 'change');
  setValue(extractRows[1].querySelector('[data-extract-name]'), extractRows[1].querySelector('[data-extract-name]').value, 'change');
  setValue(extractRows[2].querySelector('[data-extract-kind]'), 'regex', 'change');
  setValue(extractRows[2].querySelector('[data-extract-group]'), '', 'change');
  setValue(extractRows[3].querySelector('[data-extract-kind]'), 'header', 'change');
  setValue(extractRows[3].querySelector('[data-extract-kind]'), 'regex', 'change');
  const rename = document.querySelector('[data-rename-endpoint]');
  setValue(rename, '', 'change');
  setValue(document.querySelector('[data-rename-endpoint]'), '', 'change');
  click(document.querySelector('[data-section="connections"]'));
  const connectionButtons = document.querySelectorAll('[data-action="select-connection"]');
  assert.equal(connectionButtons.length, 3);
  for (let i = 0; i < connectionButtons.length; i += 1) {
    click(document.querySelectorAll('[data-action="select-connection"]')[i]);
    assert.ok(document.querySelector('[data-action="delete-connection"]'));
  }
  click(document.querySelector('[data-section="transactions"]'));
  const stepSelect = document.querySelector('[data-step-endpoint]');
  if (stepSelect) setValue(stepSelect, stepSelect.value, 'change');
});

test('number, sleep and map key edge inputs are handled', async () => {
  await boot(routesFor(EMPTY_MODEL));
  const transaction = document.querySelector('.sc-transaction');
  assert.ok(transaction);
  click(document.querySelector('[data-action="add-sleep"][data-index="0"]'));
  const sleepMin = document.querySelector('[data-sleep-field="min_ms"]');
  setValue(sleepMin, '', 'change');
  const sleepMax = document.querySelector('[data-sleep-field="max_ms"]');
  setValue(sleepMax, '', 'change');
  click(document.querySelector('[data-section="endpoints"]'));
  click(document.querySelector('[data-action="select-endpoint"]'));
  const numberField = document.querySelector('[data-set="endpoints.0.http.timeout_ms"]');
  setValue(numberField, '', 'input');
  const headers = document.querySelector('[data-action="add-map-row"][data-path="endpoints.0.http.headers"]');
  click(headers);
  const keyInput = document.querySelector('[data-map-key]');
  setValue(keyInput, 'same', 'change');
  setValue(keyInput, 'same', 'change');
  click(document.querySelector('[data-section="transactions"]'));
});

test('confirm cancellations and empty import file are handled', async () => {
  await boot(routesFor(EMPTY_MODEL));
  click(document.querySelector('[data-action="delete"]'));
  assert.ok(document.querySelector('dialog.modal'));
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
  click(document.querySelector('[data-action="import"]'));
  const input = document.getElementById('scenario-import-input');
  Object.defineProperty(input, 'files', { configurable: true, value: [] });
  input.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  setValue(document.querySelector('[data-set="name"]'), 'dirty', 'input');
  const good = { text: async () => JSON.stringify(EMPTY_MODEL) };
  Object.defineProperty(input, 'files', { configurable: true, value: [good] });
  input.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  assert.ok(document.querySelector('dialog.modal'));
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
});
