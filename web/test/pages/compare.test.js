import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import { click, installApi, makeCtx, renderPage, setupPageDom, teardownPage } from '../helpers/page-harness.js';
import { RUN_REPORT } from '../helpers/fixtures.js';
import { comparePage } from '../../static/js/pages/compare.js';

let clock;
let api;
let cleanup;
let pageCtx;

function reportPayload(overrides) {
  return Object.assign({}, RUN_REPORT, overrides || {});
}

function render(options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(options.routes || []);
  pageCtx = makeCtx({
    path: '/compare/aa/bb',
    params: options.params === undefined ? { a: 'aa', b: 'bb' } : options.params,
  });
  cleanup = renderPage(comparePage, document.getElementById('app-main'), pageCtx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('compare page renders metric diff and swap navigation', async () => {
  await render({
    routes: [
      [new RegExp('/api/v1/runs/aa/report$'), reportPayload({ run_id: 'aa', name: 'base run', status: 'completed' })],
      [
        new RegExp('/api/v1/runs/bb/report$'),
        reportPayload({
          run_id: 'bb',
          name: 'candidate run',
          status: 'completed',
          qps: { avg: 300, failure_rate: 0.02 },
          tps: { avg: 25 },
          latency: { request: { p95_ms: 250 }, transaction: { p99_ms: 300 } },
        }),
      ],
    ],
  });
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /运行对比/);
  assert.match(main.textContent, /基准/);
  assert.match(main.textContent, /候选/);
  assert.match(main.textContent, /改善/);
  assert.match(main.textContent, /回归/);
  assert.match(main.textContent, /aa/);
  assert.match(main.textContent, /bb/);
  assert.ok(document.querySelectorAll('.compare-better').length >= 1);
  assert.ok(document.querySelectorAll('.compare-worse').length >= 1);
  click(document.getElementById('btn-swap-compare'));
  assert.equal(pageCtx.navigations.at(-1)[0], '/compare/bb/aa');
  assert.equal(api.count(new RegExp('/api/v1/runs/aa')), 1);
});

test('compare page requires two run ids', async () => {
  await render({ params: null });
  assert.match(document.getElementById('app-main').textContent, /请选择两个运行/);
  assert.equal(api.calls.length, 0);
  await render({ params: { a: 'aa' } });
  assert.match(document.getElementById('app-main').textContent, /请选择两个运行/);
});

test('compare page shows error for missing reports', async () => {
  await render({
    routes: [
      [new RegExp('/api/v1/runs/aa/report$'), reportPayload({ run_id: 'aa', name: '' })],
      [new RegExp('/api/v1/runs/bb/report$'), {}],
    ],
  });
  assert.match(document.getElementById('app-main').textContent, /不存在或已被删除/);
  await render({
    routes: [
      [new RegExp('/api/v1/runs/aa/report$'), null],
      [new RegExp('/api/v1/runs/bb/report$'), null],
    ],
  });
  assert.match(document.getElementById('app-main').textContent, /不存在或已被删除/);
});

test('compare page falls back to run ids when names are missing', async () => {
  await render({
    routes: [
      [new RegExp('/api/v1/runs/aa/report$'), reportPayload({ run_id: 'aa', name: '' })],
      [new RegExp('/api/v1/runs/bb/report$'), reportPayload({ run_id: 'bb', name: '' })],
    ],
  });
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /aa/);
  assert.match(main.textContent, /bb/);
});

test('compare page retries after a fetch error', async () => {
  await render({
    routes: [
      [new RegExp('/api/v1/runs/aa/report$'), new Error('boom')],
      [new RegExp('/api/v1/runs/bb/report$'), reportPayload({ run_id: 'bb' })],
    ],
  });
  assert.match(document.getElementById('app-main').textContent, /boom/);
  api.setRoutes([
    [new RegExp('/api/v1/runs/aa/report$'), reportPayload({ run_id: 'aa' })],
    [new RegExp('/api/v1/runs/bb/report$'), reportPayload({ run_id: 'bb' })],
  ]);
  const retry = document.querySelector('.state-error .btn');
  assert.ok(retry);
  click(retry);
  await clock.flush();
  assert.match(document.getElementById('app-main').textContent, /运行对比/);
});

test('compare page ignores aborted loads and supports destroy cleanup', async () => {
  await render({
    routes: [
      [new RegExp('/api/v1/runs/aa/report$'), { __abort: true }],
      [new RegExp('/api/v1/runs/bb/report$'), { __abort: true }],
    ],
  });
  assert.doesNotMatch(document.getElementById('app-main').textContent, /boom/);
  if (cleanup) cleanup();
  cleanup = null;
});

test('compare page stops updating after destroy', async () => {
  clock = installClock();
  setupPageDom();
  api = installApi([
    [new RegExp('/api/v1/runs/aa/report$'), reportPayload({ run_id: 'aa' })],
    [new RegExp('/api/v1/runs/bb/report$'), reportPayload({ run_id: 'bb' })],
  ]);
  pageCtx = makeCtx({ path: '/compare/aa/bb', params: { a: 'aa', b: 'bb' } });
  const stop = renderPage(comparePage, document.getElementById('app-main'), pageCtx.ctx);
  if (stop) stop();
  await clock.flush();
  assert.doesNotMatch(document.getElementById('app-main').textContent, /运行对比/);
});
