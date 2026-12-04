import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { installClock, restoreClock } from './helpers/fake-clock.js';
import { installApi, setupPageDom, teardownPage } from './helpers/page-harness.js';
import { ABOUT, HOST, RUNS, SCRIPTS, SYSTEM } from './helpers/fixtures.js';

afterEach(() => {
  teardownPage();
  restoreClock();
});

test('app.js auto-boots in a browser-like environment', async () => {
  const clock = installClock();
  setupPageDom();
  installApi([
    [/\/api\/v1\/about$/, ABOUT],
    [/\/api\/v1\/system$/, SYSTEM],
    [/\/api\/v1\/healthz$/, {}],
    [/\/api\/v1\/host\?window=/, HOST],
    [/\/api\/v1\/scripts(\?|$)/, SCRIPTS],
    [/\/api\/v1\/runs\/active$/, null],
    [/\/api\/v1\/runs\?/, RUNS],
  ]);
  await import('../static/js/app.js');
  await clock.flush();
  assert.equal(window.__crestload.ready, true);
  assert.equal(window.__crestload.router.routes.length, 10);
  assert.equal(document.getElementById('crumb-current').textContent, '概览');
  assert.match(document.getElementById('app-main').textContent, /概览/);
});