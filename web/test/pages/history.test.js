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
import { RUNS, RUN_SUMMARY } from '../helpers/fixtures.js';

let clock;
let api;
let cleanup;
let lastCtx;

function boot(routes) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [[/\/api\/v1\/runs\?/, RUNS]]);
  lastCtx = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), lastCtx.ctx);
  return clock.flush();
}

function renderPending(routes) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes);
  lastCtx = makeCtx({ path: '/history' });
  cleanup = renderPage(historyPage, document.getElementById('app-main'), lastCtx.ctx);
}

function makeRows(count, prefix = 'r', startIndex = 1) {
  const items = [];
  for (let i = 0; i < count; i += 1) {
    const n = startIndex + i;
    items.push(Object.assign({}, RUN_SUMMARY, { run_id: prefix + n, name: 'run ' + prefix + n }));
  }
  return items;
}

function queryOf(call) {
  return new URL(call.url, 'http://localhost').searchParams;
}

function lastQuery() {
  return queryOf(api.calls[api.calls.length - 1]);
}

function toastTexts() {
  return Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
}

function confirmButton() {
  return document.querySelector('dialog.modal [data-role="confirm"]');
}

function cancelButton() {
  return document.querySelector('dialog.modal [data-role="cancel"]');
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('history renders summary, rows and the default 15-row pager', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /运行总数/);
  assert.match(document.getElementById('history-summary').textContent, /本页完成/);
  assert.match(document.getElementById('history-count').textContent, /共 1 条 · 本页 1 条/);
  assert.match(main.textContent, /smoke run/);
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);
  assert.match(main.textContent, /导出/);

  assert.equal(document.getElementById('history-range').textContent, '第 1–1 条 / 共 1 条');
  assert.match(document.getElementById('history-pages').textContent, /第 1 \/ 1 页/);
  assert.equal(document.getElementById('history-page-size').value, '15');
  assert.equal(document.getElementById('history-page-size-custom').hidden, true);
  assert.equal(document.getElementById('history-first').disabled, true);
  assert.equal(document.getElementById('history-last').disabled, true);
  assert.equal(document.getElementById('history-select-all').checked, false);
  assert.equal(document.getElementById('history-select-all').disabled, false);
  assert.equal(document.getElementById('btn-bulk-delete').disabled, true);
  assert.equal(document.getElementById('btn-bulk-export').disabled, true);
  assert.equal(document.getElementById('btn-clear-selection').disabled, true);

  const query = queryOf(api.calls[0]);
  assert.equal(query.get('limit'), '15');
  assert.equal(query.get('offset'), '0');
  assert.equal(query.has('status'), false);
  assert.equal(query.has('q'), false);
});

test('history renders empty states and treats null payloads as empty', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: [], total: 0 }]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /还没有运行记录/);
  assert.ok(main.querySelector('.state-box a[href="#/"]'));
  assert.equal(document.getElementById('history-range').textContent, '共 0 条');

  await boot([[/\/api\/v1\/runs\?/, null]]);
  assert.match(document.getElementById('app-main').textContent, /还没有运行记录/);

  await boot([[/\/api\/v1\/runs\?/, { items: [], total: 0 }]]);
  setValue(document.getElementById('filter-status'), 'completed', 'change');
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /没有匹配的运行记录/);
  assert.equal(document.querySelector('.state-box a[href="#/"]'), null);
  assert.equal(lastQuery().get('status'), 'completed');

  setValue(document.getElementById('filter-status'), '', 'change');
  setValue(document.getElementById('filter-search'), 'missing');
  await clock.tick(250);
  assert.match(document.getElementById('app-main').textContent, /没有匹配的运行记录/);
  assert.equal(lastQuery().get('q'), 'missing');
  assert.equal(lastQuery().get('offset'), '0');
});

test('history page size presets, custom input and paging limits', async () => {
  const route = () => ({ items: makeRows(20), total: 100 });
  await boot([[/\/api\/v1\/runs\?/, route]]);
  const select = document.getElementById('history-page-size');
  const input = document.getElementById('history-page-size-custom');

  setValue(select, '30', 'change');
  await clock.flush();
  assert.equal(lastQuery().get('limit'), '30');
  assert.equal(lastQuery().get('offset'), '0');
  assert.equal(document.getElementById('history-range').textContent, '第 1–30 条 / 共 100 条');
  assert.match(document.getElementById('history-pages').textContent, /第 1 \/ 4 页/);

  click(document.getElementById('history-next'));
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '30');
  click(document.getElementById('history-last'));
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '90');
  assert.equal(document.getElementById('history-next').disabled, true);
  click(document.getElementById('history-prev'));
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '60');
  click(document.getElementById('history-first'));
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '0');

  setValue(select, 'custom', 'change');
  assert.equal(input.hidden, false);
  assert.equal(input.value, '30');
  setValue(input, '7', 'change');
  await clock.flush();
  assert.equal(lastQuery().get('limit'), '7');
  assert.equal(select.value, 'custom');
  assert.equal(input.value, '7');

  const beforeInvalid = api.calls.length;
  setValue(input, '', 'change');
  assert.equal(input.value, '7');
  setValue(input, '0', 'change');
  assert.equal(input.value, '7');
  assert.equal(api.calls.length, beforeInvalid);

  setValue(input, '500', 'change');
  await clock.flush();
  assert.equal(lastQuery().get('limit'), '200');
  assert.equal(input.value, '200');

  setValue(input, '20.6', 'change');
  await clock.flush();
  assert.equal(lastQuery().get('limit'), '21');
  assert.equal(input.value, '21');

  setValue(select, '50', 'change');
  await clock.flush();
  assert.equal(input.hidden, true);
  assert.equal(lastQuery().get('limit'), '50');

  const beforeSame = api.calls.length;
  setValue(select, '50', 'change');
  await clock.flush();
  assert.equal(api.calls.length, beforeSame);

  select.value = 'bogus';
  select.dispatchEvent(new Event('change'));
  await clock.flush();
  assert.equal(api.calls.length, beforeSame);
});

test('history server-side filters reset to page 1 and debounce search', async () => {
  await boot([[/\/api\/v1\/runs\?/, () => ({ items: makeRows(15), total: 40 })]]);
  click(document.getElementById('history-next'));
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '15');

  setValue(document.getElementById('filter-status'), 'completed', 'change');
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '0');
  assert.equal(lastQuery().get('status'), 'completed');

  setValue(document.getElementById('filter-search'), 'Alpha');
  setValue(document.getElementById('filter-search'), 'Beta');
  await clock.tick(250);
  assert.equal(lastQuery().get('q'), 'Beta');
  assert.equal(lastQuery().get('offset'), '0');

  const beforeSame = api.calls.length;
  setValue(document.getElementById('filter-search'), ' Beta ');
  await clock.tick(250);
  assert.equal(api.calls.length, beforeSame);

  setValue(document.getElementById('filter-search'), '');
  await clock.tick(250);
  assert.equal(lastQuery().has('q'), false);

  const refresh = document.getElementById('btn-history-refresh');
  click(refresh);
  await clock.flush();
  assert.equal(refresh.disabled, false);
  assert.match(refresh.textContent, /刷新/);

  const beforeAbort = api.calls.length;
  lastCtx.abort();
  click(refresh);
  await clock.flush();
  assert.equal(api.calls.length, beforeAbort);
});

test('history clamps a page that no longer exists after a refresh', async () => {
  let shrunk = false;
  await boot([[/\/api\/v1\/runs\?/, (call) => {
    const query = queryOf(call);
    if (query.get('offset') === '15') {
      return shrunk ? { items: [], total: 15 } : { items: makeRows(1, 'r', 16), total: 16 };
    }
    return { items: makeRows(15), total: shrunk ? 15 : 16 };
  }]]);
  click(document.getElementById('history-next'));
  await clock.flush();
  assert.match(document.getElementById('history-pages').textContent, /第 2 \/ 2 页/);
  assert.equal(document.getElementById('history-next').disabled, true);

  shrunk = true;
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  assert.equal(lastQuery().get('offset'), '0');
  assert.match(document.getElementById('history-pages').textContent, /第 1 \/ 1 页/);
  assert.equal(document.getElementById('history-range').textContent, '第 1–15 条 / 共 15 条');
  assert.equal(document.getElementById('history-first').disabled, true);
  assert.equal(document.getElementById('history-prev').disabled, true);
});

test('history shows an error state and retries', async () => {
  let failing = true;
  await boot([[/\/api\/v1\/runs\?/, () => (failing ? { __error: 'runs down' } : RUNS)]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /加载失败/);
  assert.match(main.textContent, /runs down/);
  failing = false;
  click(main.querySelector('[data-role="retry"]'));
  await clock.flush();
  assert.match(main.textContent, /smoke run/);
});

test('history ignores aborted, superseded and post-teardown responses', async () => {
  const releases = [];
  renderPending([[/\/api\/v1\/runs\?/, () => new Promise((resolve) => { releases.push(resolve); })]]);
  assert.equal(api.calls.length, 1);
  assert.equal(document.getElementById('history-range').textContent, '共 0 条');
  lastCtx.abort();
  releases[0](new Response(JSON.stringify(RUNS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录/);

  await boot([[/\/api\/v1\/runs\?/, { __abort: true }]]);
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录/);

  renderPending([[/\/api\/v1\/runs\?/, () => new Promise((resolve) => { releases.push(resolve); })]]);
  const pendingApi = api;
  const pendingCtx = lastCtx;
  cleanup();
  cleanup = null;
  releases[1](new Response(JSON.stringify(RUNS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
  assert.equal(pendingApi.calls.length, 1);
  assert.ok(pendingCtx);
});

test('history supersedes an in-flight load when refreshed', async () => {
  const releases = [];
  renderPending([[/\/api\/v1\/runs\?/, () => new Promise((resolve) => { releases.push(resolve); })]]);
  click(document.getElementById('btn-history-refresh'));
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  assert.equal(api.calls.length, 3);
  releases[0](new Response(JSON.stringify({ items: [], total: 0 }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录/);
  releases[1](new Response(JSON.stringify({ items: [], total: 0 }), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
  releases[2](new Response(JSON.stringify(RUNS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /smoke run/);
});

test('history select-all, row toggles, compare and clear', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: makeRows(3), total: 3 }]]);
  const selectAll = document.getElementById('history-select-all');
  const count = document.getElementById('history-selection-count');
  const compare = document.getElementById('btn-compare-runs');
  const boxes = Array.from(document.querySelectorAll('[data-compare-run]'));
  assert.equal(selectAll.disabled, false);

  setValue(selectAll, true, 'change');
  assert.equal(count.textContent, '3');
  assert.ok(boxes.every((box) => box.checked));
  assert.equal(selectAll.checked, true);
  assert.equal(selectAll.indeterminate, false);
  assert.equal(compare.disabled, true);
  assert.equal(document.getElementById('btn-bulk-export').disabled, false);
  assert.equal(document.getElementById('btn-bulk-delete').disabled, false);

  setValue(boxes[1], false, 'change');
  assert.equal(count.textContent, '2');
  assert.equal(selectAll.checked, false);
  assert.equal(selectAll.indeterminate, true);
  assert.equal(compare.disabled, false);
  click(compare);
  assert.equal(lastCtx.navigations.length, 1);
  assert.match(lastCtx.navigations[0][0], /^\/compare\/r1\/r3$/);

  setValue(boxes[1], true, 'change');
  assert.equal(count.textContent, '3');
  assert.equal(compare.disabled, true);
  click(compare);
  assert.equal(lastCtx.navigations.length, 1);

  click(document.getElementById('btn-clear-selection'));
  assert.equal(count.textContent, '0');
  assert.equal(selectAll.checked, false);
  assert.equal(selectAll.indeterminate, false);
  assert.equal(compare.disabled, true);
  assert.ok(boxes.every((box) => !box.checked));

  setValue(selectAll, true, 'change');
  assert.equal(count.textContent, '3');
  setValue(selectAll, false, 'change');
  assert.equal(count.textContent, '0');
});

test('history keeps cross-page selection and ignores rows without ids', async () => {
  await boot([[/\/api\/v1\/runs\?/, (call) => {
    const query = queryOf(call);
    if (query.get('offset') === '15') return { items: makeRows(5, 'b', 16), total: 20 };
    return { items: makeRows(15, 'a'), total: 20 };
  }]]);
  const firstBox = document.querySelector('[data-compare-run="a1"]');
  setValue(firstBox, true, 'change');
  click(document.getElementById('history-next'));
  await clock.flush();
  assert.equal(document.querySelector('[data-compare-run="a1"]'), null);
  setValue(document.getElementById('history-select-all'), true, 'change');
  assert.equal(document.getElementById('history-selection-count').textContent, '6');
  click(document.getElementById('history-prev'));
  await clock.flush();
  assert.equal(document.querySelector('[data-compare-run="a1"]').checked, true);
  assert.equal(document.getElementById('history-selection-count').textContent, '6');
  assert.equal(document.getElementById('history-select-all').indeterminate, true);

  await boot([[/\/api\/v1\/runs\?/, { items: [
    { run_id: null, status: 'completed' },
    Object.assign({}, RUN_SUMMARY, { run_id: 'only', name: 'only row' }),
  ], total: 2 }]]);
  const boxes = Array.from(document.querySelectorAll('[data-compare-run]'));
  assert.equal(boxes[0].disabled, true);
  setValue(document.getElementById('history-select-all'), true, 'change');
  assert.equal(document.getElementById('history-selection-count').textContent, '1');
  setValue(boxes[0], true, 'change');
  assert.equal(document.getElementById('history-selection-count').textContent, '1');
});

test('history bulk export downloads all selected runs', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: makeRows(2), total: 2 }]]);
  const originalClick = window.HTMLAnchorElement.prototype.click;
  const downloads = [];
  window.HTMLAnchorElement.prototype.click = function captureClick() {
    downloads.push(this.getAttribute('href'));
  };
  try {
    document.getElementById('btn-bulk-export').dispatchEvent(new Event('click'));
    assert.deepEqual(downloads, []);
    setValue(document.getElementById('history-select-all'), true, 'change');
    click(document.getElementById('btn-bulk-export'));
    assert.deepEqual(downloads, ['/api/v1/runs/export.zip?ids=r1,r2']);
    assert.ok(toastTexts().some((text) => text.includes('已开始导出 2 条')));
  } finally {
    window.HTMLAnchorElement.prototype.click = originalClick;
  }
});

test('history bulk delete cancels, reports failures and reloads', async () => {
  let deleted = false;
  await boot([
    [/\/api\/v1\/runs\?/, () => ({ items: deleted ? makeRows(1) : makeRows(2), total: deleted ? 1 : 2 })],
    [/\/api\/v1\/runs\/r1$/, () => { deleted = true; return {}; }],
    [/\/api\/v1\/runs\/r2$/, { __error: 'locked' }],
  ]);
  document.getElementById('btn-bulk-delete').dispatchEvent(new Event('click'));
  await clock.flush();
  assert.equal(document.querySelector('dialog.modal'), null);
  setValue(document.getElementById('history-select-all'), true, 'change');
  click(document.getElementById('btn-bulk-delete'));
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /批量删除运行记录/);
  click(cancelButton());
  await clock.flush();
  assert.equal(api.count(/DELETE/), 0);
  assert.equal(document.getElementById('history-selection-count').textContent, '2');

  click(document.getElementById('btn-bulk-delete'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  assert.ok(toastTexts().some((text) => text.includes('已删除 1 条，1 条删除失败')));
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);
  assert.equal(document.getElementById('history-selection-count').textContent, '1');
});

test('history bulk delete clamps the page and survives aborts and teardown', async () => {
  let total = 16;
  await boot([[/\/api\/v1\/runs\?/, (call) => {
    const query = queryOf(call);
    const offset = Number(query.get('offset'));
    if (offset >= total) return { items: [], total };
    return { items: makeRows(Math.min(15, total - offset), 'r', offset + 1), total };
  }]]);
  click(document.getElementById('history-next'));
  await clock.flush();
  assert.match(document.getElementById('history-pages').textContent, /第 2 \/ 2 页/);

  api.setRoutes([
    [/\/api\/v1\/runs\?/, (call) => {
      const query = queryOf(call);
      const offset = Number(query.get('offset'));
      if (offset >= total) return { items: [], total };
      return { items: makeRows(Math.min(15, total - offset), 'r', offset + 1), total };
    }],
    [/\/api\/v1\/runs\/r16$/, () => { total = 15; return {}; }],
  ]);
  setValue(document.querySelector('[data-compare-run="r16"]'), true, 'change');
  click(document.getElementById('btn-bulk-delete'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  assert.match(document.getElementById('history-pages').textContent, /第 1 \/ 1 页/);
  assert.equal(lastQuery().get('offset'), '0');
  assert.equal(document.getElementById('history-selection-count').textContent, '0');

  api.setRoutes([
    [/\/api\/v1\/runs\?/, { items: makeRows(2), total: 2 }],
    [/\/api\/v1\/runs\/r2$/, { __abort: true }],
  ]);
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  setValue(document.getElementById('history-select-all'), true, 'change');
  click(document.getElementById('btn-bulk-delete'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  assert.equal(document.getElementById('btn-bulk-delete').disabled, false);

  let releaseDelete;
  api.setRoutes([
    [/\/api\/v1\/runs\?/, { items: makeRows(1), total: 1 }],
    [/\/api\/v1\/runs\/r1$/, () => new Promise((resolve) => { releaseDelete = resolve; })],
  ]);
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  setValue(document.querySelector('[data-compare-run="r1"]'), true, 'change');
  click(document.getElementById('btn-bulk-delete'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseDelete(new Response('{}', { status: 200 }));
  await clock.flush();

  await boot([[/\/api\/v1\/runs\?/, { items: makeRows(1), total: 1 }]]);
  setValue(document.querySelector('[data-compare-run="r1"]'), true, 'change');
  click(document.getElementById('btn-bulk-delete'));
  await clock.flush();
  cleanup();
  cleanup = null;
  click(confirmButton());
  await clock.flush();
});

test('history deletes a single run after confirmation and handles failures', async () => {
  let failing = true;
  await boot([
    [/\/api\/v1\/runs\?/, { items: makeRows(2), total: 2 }],
    [/\/api\/v1\/runs\/r1$/, () => (failing ? { __error: 'delete failed' } : {})],
  ]);
  click(document.querySelector('[data-delete-run="r1"]'));
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /删除运行记录/);
  click(cancelButton());
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 2);

  click(document.querySelector('[data-delete-run="r1"]'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  assert.ok(toastTexts().some((text) => text.includes('删除失败')));
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 2);

  failing = false;
  api.setRoutes([
    [/\/api\/v1\/runs\?/, { items: makeRows(1), total: 1 }],
    [/\/api\/v1\/runs\/r1$/, {}],
  ]);
  click(document.querySelector('[data-delete-run="r1"]'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  assert.ok(toastTexts().some((text) => text.includes('运行记录已删除')));
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 1);

  api.setRoutes([
    [/\/api\/v1\/runs\?/, { items: makeRows(2), total: 2 }],
    [/\/api\/v1\/runs\/r2$/, { __abort: true }],
  ]);
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  click(document.querySelector('[data-delete-run="r2"]'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 2);
});

test('history delete uses the id for an empty name and stops after teardown', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: [
    Object.assign({}, RUN_SUMMARY, { run_id: 'r9', name: '' }),
  ], total: 1 }]]);
  const button = document.querySelector('[data-delete-run="r9"]');
  button.setAttribute('data-run-name', '');
  click(button);
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /运行「r9」/);
  click(confirmButton());
  await clock.flush();

  let releaseDelete;
  api.setRoutes([
    [/\/api\/v1\/runs\?/, { items: makeRows(1, 'r', 5), total: 1 }],
    [/\/api\/v1\/runs\/r5$/, () => new Promise((resolve) => { releaseDelete = resolve; })],
  ]);
  click(document.getElementById('btn-history-refresh'));
  await clock.flush();
  click(document.querySelector('[data-delete-run="r5"]'));
  await clock.flush();
  click(confirmButton());
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseDelete(new Response('{}', { status: 200 }));
  await clock.flush();
});

test('history summary and quality badges cover edge values', async () => {
  const items = [
    { run_id: null, name: null, script_name: null, status: 'completed', qps: 0 },
    { run_id: 'r2', name: null, script_name: null, status: 'aborted' },
    { run_id: 'r3', name: '', script_name: 'script-only', status: 'running', health_state: 'ok' },
    { run_id: 'r4', status: 'stopping', health_state: 'critical' },
    { run_id: 'r5', status: 'interrupted', health_state: 'warn' },
    { run_id: 'r6', status: 'completed', health_state: 'critical', generator_limited: true },
  ];
  await boot([[/\/api\/v1\/runs\?/, { items, total: 6 }]]);
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /未命名运行/);
  assert.match(main.textContent, /script-only/);
  assert.match(main.textContent, /临界/);
  assert.match(main.textContent, /警告/);
  assert.match(main.textContent, /健康/);
  assert.match(main.textContent, /未知/);
  assert.match(main.textContent, /生成端受限/);
  assert.equal(document.querySelectorAll('[data-delete-run]').length, 6);

  await boot([[/\/api\/v1\/runs\?/, { items: makeRows(1), total: 1 }]]);
  assert.match(document.getElementById('history-summary').textContent, /质量正常/);
});

test('history ignores a pending search timer after teardown', async () => {
  await boot();
  const before = api.calls.length;
  setValue(document.getElementById('filter-search'), 'pending');
  cleanup();
  cleanup = null;
  await clock.tick(500);
  assert.equal(api.calls.length, before);
});
test('history drops errors from superseded, aborted and torn-down loads', async () => {
  const rejects = [];
  renderPending([[/\/api\/v1\/runs\?/, () => new Promise((resolve, reject) => { rejects.push(reject); })]]);
  const refresh = document.getElementById('btn-history-refresh');
  click(refresh);
  click(refresh);
  await clock.flush();
  rejects[0](new Error('stale load'));
  await clock.flush();
  lastCtx.abort();
  rejects[1](new Error('late load'));
  rejects[2](new Error('aborted load'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录/);

  renderPending([[/\/api\/v1\/runs\?/, () => new Promise((resolve, reject) => { rejects.push(reject); })]]);
  cleanup();
  cleanup = null;
  rejects[3](new Error('after teardown'));
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /正在读取历史记录/);
});
test('history bulk export refuses more than the server limit', async () => {
  await boot([[/\/api\/v1\/runs\?/, { items: makeRows(101), total: 101 }]]);
  const originalClick = window.HTMLAnchorElement.prototype.click;
  const downloads = [];
  window.HTMLAnchorElement.prototype.click = function captureClick() {
    downloads.push(this.getAttribute('href'));
  };
  try {
    setValue(document.getElementById('history-select-all'), true, 'change');
    click(document.getElementById('btn-bulk-export'));
    assert.deepEqual(downloads, []);
    assert.ok(toastTexts().some((text) => text.includes('单次最多导出 100 条')));
  } finally {
    window.HTMLAnchorElement.prototype.click = originalClick;
  }
});
