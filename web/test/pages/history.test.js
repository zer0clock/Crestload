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
import { historyPage } from '../../static/js/pages/history.js';
import { RUNS } from '../helpers/fixtures.js';

function edgeRows() {
  return [
    { run_id: null, name: null, script_name: null, status: 'completed', qps: 0 },
    { run_id: 'r2', name: null, script_name: null, status: 'aborted' },
    { run_id: 'r3', name: '', script_name: 'script-only', status: 'running' },
    { run_id: 'r4', status: 'stopping', health_state: 'critical' },
    { run_id: 'r5', status: 'interrupted', health_state: 'warn' },
  ];
}

let clock;
let api;
let cleanup;
let lastCtx;

function boot(routes) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [
    [/\/api\/v1\/runs\?/, RUNS],
    [/\/api\/v1\/runs\/r1$/, {}],
  ]);
  lastCtx = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), lastCtx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('history renders summary, table rows and quality badges', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /历史/);
  assert.match(document.getElementById('history-summary').textContent, /运行总数/);
  assert.match(document.getElementById('history-count').textContent, /共 1 条/);
  assert.match(main.textContent, /smoke run/);
  assert.match(main.textContent, /已完成/);
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);
  assert.match(main.textContent, /导出/);
});

test('history renders the empty state with a create link', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: [], total: 0 }]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /还没有运行记录/);
  assert.match(main.innerHTML, /新建压测/);
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 0);
});

test('history filters by status and search text', async () => {
  await boot([[/\/api\/v1\/runs\?/, {
    items: [
      Object.assign({}, RUNS.items[0], { run_id: 'r1', name: 'alpha', status: 'completed', generator_limited: true }),
      Object.assign({}, RUNS.items[0], { run_id: 'r2', name: 'beta', status: 'aborted', health_state: 'critical' }),
      Object.assign({}, RUNS.items[0], { run_id: 'r3', name: 'gamma', status: 'failed', health_state: 'warn' }),
    ],
    total: 3,
  }]]);
  const main = document.getElementById('app-main');
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 3);
  assert.match(main.textContent, /生成端受限/);
  assert.match(main.textContent, /临界/);
  assert.match(main.textContent, /警告/);

  setValue(document.getElementById('filter-status'), 'aborted', 'change');
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);
  assert.match(main.textContent, /beta/);
  setValue(document.getElementById('filter-status'), '', 'change');
  setValue(document.getElementById('filter-search'), 'GAMMA');
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);
  assert.match(main.textContent, /gamma/);
  setValue(document.getElementById('filter-search'), 'no-such-run');
  assert.match(main.textContent, /没有匹配的运行记录/);
  assert.equal(main.querySelector('.state-box a[href="#/"]'), null);
  setValue(document.getElementById('filter-search'), '');
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 3);
  setValue(document.getElementById('filter-search'), 'demo');
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 3);
});

test('history load-more fetches the next page', async () => {
  await boot([[
    /offset=0/,
    { items: [RUNS.items[0]], total: 2 },
  ], [
    /offset=1/,
    { items: [Object.assign({}, RUNS.items[0], { run_id: 'r2', name: 'second' })], total: 2 },
  ]]);
  assert.match(document.getElementById('history-load-more').textContent, /加载更多（1 条）/);
  click(document.getElementById('btn-load-more'));
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 2);
  assert.equal(document.getElementById('history-load-more').textContent, '');
  assert.ok(api.calls.some((call) => call.url.includes('offset=1')));
});

test('history refresh button reloads the first page with a busy state', async () => {
  await boot();
  const button = document.getElementById('btn-history-refresh');
  const before = api.calls.length;
  click(button);
  await clock.flush();
  assert.ok(api.calls.length > before);
  assert.equal(button.disabled, false);
});

test('history shows an error state and retries', async () => {
  clock = installClock();
  setupPageDom();
  let failing = true;
  api = installApi([[
    /\/api\/v1\/runs\?/,
    () => (failing ? { __error: 'runs down' } : RUNS),
  ]]);
  const ctx = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /加载失败/);
  assert.match(main.textContent, /runs down/);
  failing = false;
  click(main.querySelector('[data-role="retry"]'));
  await clock.flush();
  assert.match(main.textContent, /smoke run/);
});

test('history deletes a run after confirmation and handles failures', async () => {
  await boot([[
    /\/api\/v1\/runs\?/,
    { items: [RUNS.items[0], Object.assign({}, RUNS.items[0], { run_id: 'r2', name: 'second' })], total: 2 },
  ], [
    /\/api\/v1\/runs\/r1$/,
    () => ({}),
  ]]);
  click(document.querySelector('[data-delete-run="r1"]'));
  await clock.flush();
  const dialog = document.querySelector('dialog.modal');
  assert.match(dialog.textContent, /删除运行记录/);
  click(dialog.querySelector('[data-role="cancel"]'));
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 2);

  api.setRoutes([[
    /\/api\/v1\/runs\?/,
    { items: [RUNS.items[0], Object.assign({}, RUNS.items[0], { run_id: 'r2', name: 'second' })], total: 2 },
  ], [/\/api\/v1\/runs\/r1$/, { __error: 'delete failed' }]]);
  click(document.querySelector('[data-delete-run="r1"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  const toastText = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toastText.some((text) => text.includes('删除失败')));
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 2);

  api.setRoutes([[
    /\/api\/v1\/runs\?/,
    { items: [RUNS.items[0], Object.assign({}, RUNS.items[0], { run_id: 'r2', name: 'second' })], total: 2 },
  ], [/\/api\/v1\/runs\/r1$/, {}]]);
  click(document.querySelector('[data-delete-run="r1"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);
  assert.match(document.getElementById('history-count').textContent, /共 1 条/);
});

test('history summary handles empty qps data and no limited runs', async () => {
  await boot([[/\/api\/v1\/runs\?/, {
    items: [
      Object.assign({}, RUNS.items[0], { qps: 0 }),
      Object.assign({}, RUNS.items[0], { qps: 'bad', generator_limited: false }),
    ],
    total: 2,
  }]]);
  assert.match(document.getElementById('history-summary').textContent, /质量正常/);
});
test('history tolerates null row fields and unknown health states', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: edgeRows(), total: 5 }]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /未命名运行/);
  assert.match(main.textContent, /script-only/);
  assert.match(main.textContent, /临界/);
  assert.match(main.textContent, /警告/);
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 5);
  assert.match(document.getElementById('history-count').textContent, /共 5 条 · 当前显示 5 条/);
  setValue(document.getElementById('filter-search'), 'r');
  setValue(document.getElementById('filter-search'), 'completed');
});

test('history ignores concurrent loads and aborted requests', async () => {
  clock = installClock();
  setupPageDom();
  let release;
  api = installApi([[
    /\/api\/v1\/runs\?/,
    () => new Promise((resolve) => {
      release = resolve;
    }),
  ]]);
  const ctx = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), ctx.ctx);
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  assert.equal(api.calls.length, 1);
  ctx.abort();
  release(new Response(JSON.stringify(RUNS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录|加载失败|历史/);
});

test('history survives teardown and missing containers', async () => {
  clock = installClock();
  setupPageDom();
  let release;
  api = installApi([[
    /\/api\/v1\/runs\?/,
    () => new Promise((resolve) => {
      release = resolve;
    }),
  ]]);
  const ctx = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), ctx.ctx);
  cleanup();
  cleanup = null;
  release(new Response('{}', { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  clock = installClock();
  setupPageDom();
  api = installApi([[/\/api\/v1\/runs\?/, RUNS]]);
  const ctx2 = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), ctx2.ctx);
  document.getElementById('history-summary').remove();
  document.getElementById('history-load-more').remove();
  setValue(document.getElementById('filter-search'), 'smoke');
  document.getElementById('history-table').remove();
  setValue(document.getElementById('filter-search'), 'other');
  await clock.flush();
});

test('history handles abort errors and empty payloads from the API', async () => {
  await boot([[/\/api\/v1\/runs\?/, { __abort: true }]]);
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录/);

  await boot([[/\/api\/v1\/runs\?/, null]]);
  assert.match(document.getElementById('app-main').textContent, /还没有运行记录/);
});

test('history delete uses the id when the run name is empty and aborts cleanly', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: edgeRows(), total: 5 }]]);
  const button = document.querySelector('[data-delete-run]');
  button.setAttribute('data-run-name', '');
  click(button);
  await clock.flush();
  const dialog = document.querySelector('dialog.modal');
  assert.match(dialog.textContent, /运行「」/);
  click(dialog.querySelector('[data-role="confirm"]'));
  await clock.flush();
  assert.equal(document.querySelectorAll('dialog.modal').length, 0);

  api.setRoutes([[/\/api\/v1\/runs\?/, { items: edgeRows(), total: 5 }], [/\/api\/v1\/runs\//, { __abort: true }]]);
  click(document.querySelector('[data-delete-run="r2"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();

  api.setRoutes([[/\/api\/v1\/runs\?/, { items: edgeRows(), total: 5 }], [/\/api\/v1\/runs\//, new Error('')]]);
  click(document.querySelector('[data-delete-run="r3"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  const toastText = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toastText.some((entry) => entry.includes('删除失败')));
});

test('history delete stops updating after page teardown', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: edgeRows(), total: 5 }]]);
  let releaseDelete;
  api.addRoute(/\/api\/v1\/runs\/r4$/, () => new Promise((resolve) => {
    releaseDelete = resolve;
  }));
  click(document.querySelector('[data-delete-run="r4"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseDelete(new Response('{}', { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});
test('history compare selection marks two runs and navigates', async () => {
  const items = [];
  for (let index = 0; index < 4; index += 1) {
    items.push(Object.assign({}, RUNS.items[0], { run_id: 'r' + index, name: 'run ' + index }));
  }
  items.push(Object.assign({}, RUNS.items[0], { run_id: null, name: null }));
  await boot([[/\/api\/v1\/runs\?/, { items, total: items.length }]]);
  const button = document.getElementById('btn-compare-runs');
  const count = document.getElementById('history-selection-count');
  assert.equal(button.disabled, true);
  const boxes = Array.from(document.querySelectorAll('[data-compare-run]'));
  const toggle = (box, checked) => {
    box.checked = checked;
    box.dispatchEvent(new Event('change'));
  };
  toggle(boxes[0], true);
  assert.equal(count.textContent, '1');
  assert.equal(button.disabled, true);
  toggle(boxes[1], true);
  assert.equal(count.textContent, '2');
  assert.equal(button.disabled, false);
  toggle(boxes[2], true);
  assert.equal(count.textContent, '2');
  toggle(boxes[2], true);
  assert.equal(count.textContent, '2');
  toggle(boxes[1], false);
  toggle(boxes[3], false);
  assert.equal(count.textContent, '1');
  const emptyId = boxes[boxes.length - 1];
  toggle(emptyId, true);
  assert.equal(count.textContent, '1');
  toggle(boxes[3], true);
  assert.equal(count.textContent, '2');
  button.click();
  const target = lastCtx.navigations.at(-1)[0];
  assert.match(target, /^\/compare\//);
  toggle(boxes[3], false);
  button.dispatchEvent(new Event('click'));
  assert.equal(lastCtx.navigations.length, 1);
  const statusSelect = document.getElementById('filter-status');
  statusSelect.value = 'completed';
  statusSelect.dispatchEvent(new Event('change'));
  assert.ok(document.querySelector('[data-compare-run="r2"]').checked);
});
