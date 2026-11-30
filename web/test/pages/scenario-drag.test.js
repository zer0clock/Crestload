import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import {
  installApi,
  makeCtx,
  renderPage,
  setupPageDom,
  teardownPage,
} from '../helpers/page-harness.js';
import { SCENARIO_LIST } from '../helpers/scenario-fixtures.js';
import { scenarioPage } from '../../static/js/pages/scenario.js';

let clock;
let api;
let cleanup;

function scriptOf(content) {
  return { id: 'sc1', name: 'drag', type: 'yaml', content: JSON.stringify(content), hash: 'sha256:x', size: 1, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' };
}

function modelWith(steps0, steps1) {
  return {
    version: 2,
    name: 'drag',
    defaults: { base_url: 'http://x' },
    endpoints: [
      { name: 'e1', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } },
      { name: 'e2', protocol: 'http', http: { method: 'GET', path: '/y', headers: {}, body: '', expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } },
    ],
    transactions: [
      { name: 't1', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: steps0 },
      { name: 't2', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: steps1 },
    ],
  };
}

function boot(content) {
  clock = installClock();
  setupPageDom();
  api = installApi([
    [/\/api\/v1\/scripts\?limit=200/, SCENARIO_LIST],
    [/\/api\/v1\/scripts\/sc1$/, scriptOf(content)],
    [/\/api\/v1\/scripts\/validate/, { valid: true, type: 'yaml', errors: [], warnings: [], summary: {} }],
  ]);
  const ctx = makeCtx({ path: '/scenario/sc1', params: { id: 'sc1' } });
  cleanup = renderPage(scenarioPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

function fireDrag(type, target, payload, options = {}) {
  const event = new window.Event(type, { bubbles: true, cancelable: true });
  const dataTransfer = options.noDataTransfer ? undefined : {
    data: payload,
    setData(_kind, value) { this.data = value; },
    getData() { return this.data || ''; },
    effectAllowed: '',
    dropEffect: '',
  };
  Object.defineProperty(event, 'dataTransfer', { value: dataTransfer });
  Object.defineProperty(event, 'relatedTarget', { value: options.relatedTarget || null });
  target.dispatchEvent(event);
  return event;
}

function stepValues(txIndex) {
  return Array.from(document.querySelectorAll('[data-drop-tx="' + txIndex + '"] [data-step-endpoint]')).map((node) => node.value);
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('dragging an endpoint chip into a transaction inserts a step', async () => {
  await boot(modelWith([{ endpoint: 'e1' }], []));
  const chip = document.querySelector('[data-drag-endpoint="e2"]');
  fireDrag('dragstart', chip, 'endpoint:e2');
  assert.equal(chip.classList.contains('is-dragging'), true);
  const zone = document.querySelector('[data-drop-tx="0"]');
  const over = fireDrag('dragover', zone, '');
  assert.equal(over.defaultPrevented, true);
  assert.equal(zone.classList.contains('is-drop-target'), true);
  fireDrag('drop', zone, 'endpoint:e2');
  assert.deepEqual(stepValues(0), ['e1', 'e2']);
  assert.match(document.getElementById('toast-root').textContent, /已把接口组件加入事务/);
  fireDrag('dragend', chip, '');
  assert.equal(document.querySelector('.is-dragging'), null);
  assert.equal(document.querySelector('.is-drop-target'), null);
});

test('dropping an endpoint on a step inserts before it and does not need dataTransfer', async () => {
  await boot(modelWith([{ endpoint: 'e1' }, { endpoint: 'e2' }], []));
  const chip = document.querySelector('[data-drag-endpoint="e1"]');
  fireDrag('dragstart', chip, '', { noDataTransfer: true });
  const row = document.querySelectorAll('[data-drag-step-index]')[1];
  fireDrag('drop', row, '', { noDataTransfer: true });
  assert.deepEqual(stepValues(0), ['e1', 'e1', 'e2']);
});

test('dragging steps reorders within and across transactions', async () => {
  await boot(modelWith([{ endpoint: 'e1' }, { endpoint: 'e2' }], [{ endpoint: 'e1' }]));
  const steps = document.querySelectorAll('[data-drag-step-index]');
  fireDrag('dragstart', steps[0], 'step:0:0');
  const zone = document.querySelector('[data-drop-tx="0"]');
  fireDrag('drop', zone, 'step:0:0');
  assert.deepEqual(stepValues(0), ['e2', 'e1']);
  const rows = document.querySelectorAll('[data-drag-step-index]');
  fireDrag('dragstart', rows[1], 'step:0:1');
  fireDrag('dragover', document.querySelector('[data-drop-tx="1"]'), '');
  fireDrag('drop', document.querySelector('[data-drop-tx="1"]'), 'step:0:1');
  assert.deepEqual(stepValues(0), ['e2']);
  assert.deepEqual(stepValues(1), ['e1', 'e1']);
});

test('drag guards, leave handling and no-op drops are safe', async () => {
  await boot(modelWith([{ endpoint: 'e1' }], [{ endpoint: 'e2' }]));
  const container = document.getElementById('app-main');
  fireDrag('dragstart', container, '');
  const zone = document.querySelector('[data-drop-tx="0"]');
  const noOver = fireDrag('dragover', zone, '');
  assert.equal(noOver.defaultPrevented, false);
  const chip = document.querySelector('[data-drag-endpoint="e1"]');
  fireDrag('dragstart', chip, 'endpoint:e1');
  fireDrag('dragover', zone, '');
  assert.equal(zone.classList.contains('is-drop-target'), true);
  const inside = zone.querySelector('[data-drag-step-index]');
  fireDrag('dragleave', zone, '', { relatedTarget: inside });
  assert.equal(zone.classList.contains('is-drop-target'), true);
  fireDrag('dragleave', zone, '', { relatedTarget: document.body });
  assert.equal(zone.classList.contains('is-drop-target'), false);
  fireDrag('dragleave', container, '');
  fireDrag('dragover', zone, '');
  fireDrag('dragleave', zone, '');
  assert.equal(zone.classList.contains('is-drop-target'), false);
  fireDrag('drop', container, 'endpoint:e1');
  fireDrag('dragend', chip, '');
  fireDrag('drop', zone, '');
  assert.deepEqual(stepValues(0), ['e1']);
  const stale = zone;
  stale.setAttribute('data-drop-tx', '99');
  fireDrag('dragover', stale, 'endpoint:e1');
  fireDrag('drop', stale, 'endpoint:e1');
  stale.setAttribute('data-drop-tx', '0');
  assert.deepEqual(stepValues(0), ['e1']);
  const step = document.querySelector('[data-drag-step-index]');
  fireDrag('dragstart', step, 'step:0:0');
  fireDrag('drop', document.querySelector('[data-drop-tx="0"]'), 'step:0:0');
  assert.deepEqual(stepValues(0), ['e1']);
});
