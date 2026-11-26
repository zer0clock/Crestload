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
import { SCENARIO_LIST, SCENARIO_SCRIPT, makeScenario } from '../helpers/scenario-fixtures.js';
import { scenarioPage } from '../../static/js/pages/scenario.js';

let clock;
let api;
let cleanup;
let navigations;

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, SCENARIO_SCRIPT],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ]);
  const ctx = makeCtx({ path: options.path || '/scenario', params: options.params || {} });
  navigations = ctx.navigations;
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('scenario landing lists scripts and offers new/import', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /场景列表/);
  assert.match(main.textContent, /smoke/);
  assert.equal(document.querySelectorAll('[data-action="new"]').length, 1);
  assert.equal(document.querySelectorAll('[data-action="import"]').length, 1);
});

test('scenario new route renders the builder and tabs', async () => {
  await boot(undefined, { path: '/scenario/new', params: { id: 'new' } });
  assert.match(document.getElementById('app-main').textContent, /新场景/);
  assert.equal(document.querySelectorAll('.scenario-tab').length, 4);
  assert.match(document.querySelector('.scenario-preview').textContent, /场景概览/);
  assert.match(document.querySelector('.scenario-issues').textContent, /客户端预检/);
});

test('scenario open route parses a builder script', async () => {
  await boot(undefined, { path: '/scenario/sc1', params: { id: 'sc1' } });
  assert.match(document.querySelector('.scenario-name-input').value, /smoke/);
  assert.equal(document.querySelector('[data-set="transactions.0.name"]').value, 'browse');
  assert.equal(document.querySelector('#scenario-dirty').textContent, '已保存');
});

test('scenario non-builder script shows a clear message', async () => {
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, Object.assign({}, SCENARIO_SCRIPT, { content: 'version: 1\nname: x\nflows: []' })],
  ], { path: '/scenario/sc1', params: { id: 'sc1' } });
  assert.match(document.getElementById('app-main').textContent, /无法用图形化构建器打开/);
  assert.match(document.getElementById('app-main').textContent, /手写 YAML/);
});

test('scenario can add endpoint/transaction and switch tabs', async () => {
  await boot(undefined, { path: '/scenario/new', params: { id: 'new' } });
  click(document.querySelector('[data-section="endpoints"]'));
  assert.match(document.getElementById('scenario-main').textContent, /接口/);
  click(document.querySelector('[data-action="add-endpoint"][data-protocol="kafka"]'));
  assert.match(document.getElementById('scenario-main').textContent, /Kafka/);
  click(document.querySelector('[data-section="transactions"]'));
  click(document.querySelector('[data-action="add-transaction"]'));
  assert.equal(document.querySelectorAll('.sc-transaction').length, 2);
  click(document.querySelector('[data-section="connections"]'));
  click(document.querySelector('[data-action="add-connection"][data-kind="kafka"]'));
  assert.match(document.getElementById('scenario-main').textContent, /Brokers/);
});

test('scenario edits fields and saves', async () => {
  await boot(undefined, { path: '/scenario/new', params: { id: 'new' } });
  const name = document.querySelector('.scenario-name-input');
  setValue(name, 'my-scenario');
  assert.equal(document.querySelector('#scenario-dirty').textContent, '未保存');
  click(document.querySelector('[data-action="save"]'));
  await clock.flush();
  const createCall = api.calls.find((call) => call.method === 'POST' && call.url.endsWith('/api/v1/scripts'));
  assert.ok(createCall);
  assert.match(createCall.body, /my-scenario/);
  assert.match(createCall.body, /version/);
  assert.equal(navigations[navigations.length - 1][0].startsWith('/scenario/'), true);
});

test('scenario validation surfaces client errors', async () => {
  await boot(undefined, { path: '/scenario/new', params: { id: 'new' } });
  setValue(document.querySelector('[data-set="name"]'), '');
  click(document.querySelector('[data-action="validate"]'));
  await clock.flush();
  assert.match(document.querySelector('.scenario-issues').textContent, /场景名称不能为空/);
});

test('scenario export downloads JSON', async () => {
  await boot(undefined, { path: '/scenario/new', params: { id: 'new' } });
  let downloaded = null;
  const originalCreate = URL.createObjectURL;
  const originalRevoke = URL.revokeObjectURL;
  URL.createObjectURL = () => 'blob:scenario';
  URL.revokeObjectURL = () => {};
  const originalClick = window.HTMLAnchorElement.prototype.click;
  window.HTMLAnchorElement.prototype.click = function clickAnchor() { downloaded = this.download; };
  try {
    click(document.querySelector('[data-action="export"]'));
    assert.match(downloaded, /\.scenario\.json$/);
  } finally {
    URL.createObjectURL = originalCreate;
    URL.revokeObjectURL = originalRevoke;
    window.HTMLAnchorElement.prototype.click = originalClick;
  }
});