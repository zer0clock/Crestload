import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setHidden, setupDom, teardownDom } from './helpers/env.js';
import {
  installEventSource,
  installFetch,
  jsonResponse,
  removeEventSource,
} from './helpers/live-fakes.js';
import { flushMicrotasks, tick } from './helpers/timers.js';
import { BaseLive, HostLive, RunLive, isTerminalStatus } from '../static/js/live.js';

function mockTimers(t, apis) {
  t.mock.timers.enable({ apis });
  t.after(() => {
    try {
      t.mock.timers.reset();
    } catch (error) {
      /* already reset */
    }
  });
}

const RUN_SNAPSHOT = {
  run_id: 'r1',
  status: 'running',
  series: [{ t: 1, qps: 5 }],
  config: { users: 10 },
  generator: { state: 'ok' },
};

let clients = [];

beforeEach(() => {
  setupDom();
  clients = [];
});

afterEach(() => {
  for (const client of clients) {
    try {
      client.stop();
    } catch (error) {
      /* already stopped */
    }
  }
  clients = [];
  removeEventSource();
  teardownDom();
});

function track(live) {
  clients.push(live);
  return live;
}

function runLive(...args) {
  return track(new RunLive(...args));
}

function hostLive(...args) {
  return track(new HostLive(...args));
}

function runHandlers(events) {
  return {
    onConnection: (state) => events.push(['connection', state]),
    onSnapshot: (snapshot, meta) => events.push(['snapshot', snapshot, meta]),
    onPoint: (point) => events.push(['point', point]),
    onState: (state) => events.push(['state', state]),
    onWarning: (warning) => events.push(['warning', warning]),
    onDone: (done) => events.push(['done', done]),
    onError: (error) => events.push(['error', error]),
  };
}

function setups(handler) {
  const source = installEventSource();
  const calls = installFetch(handler || (() => jsonResponse(RUN_SNAPSHOT)));
  return { source, calls };
}

test('isTerminalStatus recognises every terminal run status', () => {
  for (const status of ['completed', 'aborted', 'failed', 'interrupted']) {
    assert.equal(isTerminalStatus(status), true);
  }
  for (const status of ['starting', 'running', 'stopping', undefined, null]) {
    assert.equal(isTerminalStatus(status), false);
  }
});

test('BaseLive exposes abstract hooks that subclasses must implement', () => {
  const base = new BaseLive('/stream');
  assert.throws(() => base.bindEvents(), /bindEvents must be implemented/);
  assert.throws(() => base.fetchSnapshot(), /fetchSnapshot must be implemented/);
  assert.throws(() => base.handleSnapshot(), /handleSnapshot must be implemented/);
  base.emitConnection({ state: 'x' });
  base.emitError(new Error('x'));
  assert.equal(base.parseEvent({ data: '{bad' }), null);
  assert.deepEqual(base.parseEvent({ data: '{"a":1}' }), { a: 1 });
});

test('RunLive streams snapshots, points, state, warnings and closes cleanly', async () => {
  const events = [];
  const { source, calls } = setups();
  const live = runLive('r1', runHandlers(events), { backfillSeries: 42 });
  assert.equal(live.url, '/api/v1/runs/r1/stream');
  assert.equal(live.start(), live);
  assert.equal(live.start(), live);
  await tick(5);
  const stream = source.instances[0];
  assert.equal(source.instances.length, 1);
  assert.equal(calls[0].url, '/api/v1/runs/r1?series=42');
  assert.deepEqual(events[0], ['connection', { state: 'connecting' }]);
  const snapshotEvent = events.find((event) => event[0] === 'snapshot');
  assert.equal(snapshotEvent[1].run_id, 'r1');
  assert.deepEqual(snapshotEvent[2], { backfill: true });

  stream.emit('open');
  assert.deepEqual(events[events.length - 1], ['connection', { state: 'live' }]);
  stream.emit('snapshot', { run_id: 'r1', status: 'running' });
  assert.equal(events[events.length - 1][2].live, true);
  stream.emitRaw('point', '{broken');
  stream.emit('point', { t: 2, qps: 9 });
  assert.deepEqual(events[events.length - 1], ['point', { t: 2, qps: 9 }]);
  stream.emit('state', { status: 'running' });
  assert.deepEqual(events[events.length - 1], ['state', { status: 'running' }]);
  stream.emitRaw('warning', 'not-json');
  stream.emit('warning', { message: 'careful' });
  assert.deepEqual(events[events.length - 1], ['warning', { message: 'careful' }]);
  live.stop();
  assert.equal(stream.closed, true);
  assert.deepEqual(events[events.length - 1], ['connection', { state: 'closed' }]);
  stream.emit('point', { t: 3 });
  assert.equal(events.filter((event) => event[0] === 'point').length, 1);
});

test('RunLive backfill uses the default series window and terminal snapshots finish', async () => {
  installEventSource();
  const calls = installFetch(() => jsonResponse({ run_id: 'r1', status: 'completed', series: [] }));
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await tick(5);
  assert.equal(calls[0].url, '/api/v1/runs/r1?series=600');
  const done = events.find((event) => event[0] === 'done');
  assert.deepEqual(done[1], { run_id: 'r1', status: 'completed', snapshot: null });
  assert.equal(live.finalized, true);
  live.connect();
  assert.equal(events.filter((event) => event[0] === 'connection' && event[1].state === 'done').length, 1);
  live.stop();
});

test('RunLive finishes on terminal state and fetches the final snapshot', async () => {
  installEventSource();
  let calls = 0;
  installFetch(() => {
    calls += 1;
    return jsonResponse(calls === 1 ? RUN_SNAPSHOT : { run_id: 'r1', status: 'aborted', series: [{ t: 3 }] });
  });
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await tick(5);
  const stream = globalThis.EventSource && globalThis.__fake;
  live.es.emit('state', { status: 'aborted' });
  await tick(5);
  const finalSnapshot = events.filter((event) => event[0] === 'snapshot' && event[2] && event[2].final);
  assert.equal(finalSnapshot.length, 1);
  assert.equal(finalSnapshot[0][1].status, 'aborted');
  const done = events.find((event) => event[0] === 'done');
  assert.equal(done[1].status, 'aborted');
  assert.equal(done[1].snapshot.status, 'aborted');
  assert.equal(live.finalized, true);
});

test('RunLive done events work and final snapshot failures still resolve', async () => {
  installEventSource();
  let calls = 0;
  installFetch(() => {
    calls += 1;
    if (calls === 1) return jsonResponse(RUN_SNAPSHOT);
    throw new Error('offline');
  });
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await tick(5);
  live.es.emit('done', {});
  await tick(5);
  const done = events.find((event) => event[0] === 'done');
  assert.equal(done[1].status, 'completed');
  assert.equal(done[1].snapshot, null);

  installEventSource();
  let calls2 = 0;
  installFetch(() => {
    calls2 += 1;
    return jsonResponse(calls2 === 1 ? RUN_SNAPSHOT : { run_id: 'r1', status: 'failed' });
  });
  const events2 = [];
  const live2 = runLive('r1', runHandlers(events2));
  live2.start();
  await tick(5);
  live2.es.emit('done', { status: 'failed' });
  await tick(5);
  const done2 = events2.find((event) => event[0] === 'done');
  assert.equal(done2[1].status, 'failed');
  assert.equal(done2[1].snapshot.status, 'failed');
});

test('RunLive reconnects with capped exponential backoff and backfills', async (t) => {
  mockTimers(t, ['setTimeout', 'Date']);
  const { source } = setups();
  const originalRandom = Math.random;
  Math.random = () => 0;
  try {
    const events = [];
    const live = runLive('r1', runHandlers(events));
    live.start();
    await flushMicrotasks();
    const delays = [];
    for (let attempt = 0; attempt < 7; attempt += 1) {
      const current = source.instances[source.instances.length - 1];
      current.fail();
      const reconnecting = events.filter((event) => event[0] === 'connection' && event[1].state === 'reconnecting');
      delays.push(reconnecting[reconnecting.length - 1][1].delay);
      t.mock.timers.tick(delays[delays.length - 1]);
      await flushMicrotasks();
    }
    assert.deepEqual(delays, [1000, 2000, 4000, 8000, 15000, 30000, 30000]);
    assert.equal(source.instances.length, 8);
    const before = events.filter((event) => event[0] === 'snapshot').length;
    source.instances[7].emit('open');
    assert.deepEqual(events[events.length - 1], ['connection', { state: 'live' }]);
    await flushMicrotasks();
    assert.ok(events.filter((event) => event[0] === 'snapshot').length > before);
    live.stop();
  } finally {
    Math.random = originalRandom;
  }
});

test('event listeners ignore stale and stopped sources', async (t) => {
  mockTimers(t, ['setTimeout', 'Date']);
  const { source } = setups();
  Math.random = () => 0;
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await flushMicrotasks();
  const originalRandom = Math.random;
  t.after(() => {
    Math.random = originalRandom;
  });
  const first = source.instances[0];
  first.fail();
  t.mock.timers.tick(1000);
  await flushMicrotasks();
  const second = source.instances[1];
  first.emit('open');
  const snapshotsBefore = events.filter((event) => event[0] === 'snapshot').length;
  first.emit('point', { t: 9 });
  first.emitRaw('point', 'null');
  first.emit('snapshot', { run_id: 'r1', status: 'running' });
  first.emit('state', { status: 'running' });
  first.emit('warning', { message: 'stale' });
  first.emitRaw('done', 'null');
  assert.equal(events.filter((event) => event[0] === 'point').length, 0);
  assert.equal(events.filter((event) => event[0] === 'snapshot').length, snapshotsBefore);
  assert.equal(second.closed, false);
  live.stop();
  second.emit('snapshot', { run_id: 'r1' });
  second.emit('point', { t: 10 });
  second.emit('state', { status: 'running' });
  second.emit('warning', { message: 'after stop' });
  second.emitRaw('done', 'null');
  assert.equal(events.filter((event) => event[0] === 'point').length, 0);
  assert.equal(events.filter((event) => event[0] === 'state').length, 0);
});

test('EventSource construction failures fall back to reconnect scheduling', async (t) => {
  mockTimers(t, ['setTimeout']);
  const { source } = setups();
  source.FakeEventSource.throwOnConstruct = new Error('nope');
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await flushMicrotasks();
  assert.equal(source.instances.length, 0);
  const reconnecting = events.find((event) => event[0] === 'connection' && event[1].state === 'reconnecting');
  assert.equal(reconnecting[1].reason, '无法创建 EventSource');
  source.FakeEventSource.throwOnConstruct = null;
  live.stop();
});

test('polling mode refreshes on an interval and skips hidden documents', async () => {
  removeEventSource();
  const calls = installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const events = [];
  const live = runLive('r1', runHandlers(events), { pollInterval: 5 });
  live.start();
  await tick(2);
  const pollingEvent = events.find((event) => event[0] === 'connection' && event[1].state === 'polling');
  assert.deepEqual(pollingEvent[1], { state: 'polling', interval: 5 });
  assert.equal(events[0][1].state, 'connecting');
  const initial = calls.length;
  await tick(20);
  assert.ok(calls.length > initial);
  const afterVisible = calls.length;
  setHidden(true);
  await tick(20);
  assert.equal(calls.length, afterVisible);
  setHidden(false);
  live.stop();
  const stoppedLive = runLive('r1', {});
  stoppedLive.startPolling();
  assert.equal(calls.length, afterVisible);
  await tick(20);
  assert.equal(calls.length, afterVisible);
});

test('reconnect falls back to polling when EventSource disappears', async (t) => {
  mockTimers(t, ['setTimeout', 'Date']);
  const { source } = setups();
  const originalRandom = Math.random;
  Math.random = () => 0;
  t.after(() => {
    Math.random = originalRandom;
  });
  const events = [];
  const live = runLive('r1', runHandlers(events), { pollInterval: 5 });
  live.start();
  await flushMicrotasks();
  source.instances[0].fail();
  removeEventSource();
  t.mock.timers.tick(1000);
  await flushMicrotasks();
  const polling = events.find((event) => event[0] === 'connection' && event[1].state === 'polling');
  assert.ok(polling);
  t.mock.timers.tick(5);
  await flushMicrotasks();
  live.stop();
  assert.equal(live.pollTimer, null);
});

test('visibility changes refresh only while the page is active and running', async () => {
  const { calls } = setups();
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await tick(5);
  const before = calls.length;
  document.dispatchEvent(new window.Event('visibilitychange'));
  await tick(5);
  assert.equal(calls.length, before + 1);
  setHidden(true);
  document.dispatchEvent(new window.Event('visibilitychange'));
  await tick(5);
  assert.equal(calls.length, before + 1);
  setHidden(false);
  live.stop();
  document.dispatchEvent(new window.Event('visibilitychange'));
  await tick(5);
  assert.equal(calls.length, before + 1);
});

test('refresh deduplicates concurrent fetches and reports non-abort failures', async () => {
  installEventSource();
  let release;
  const calls = installFetch(() => new Promise((resolve) => {
    release = resolve;
  }));
  const errors = [];
  const live = runLive('r1', { onError: (error) => errors.push(error) });
  live.start();
  await tick(2);
  assert.equal(calls.length, 1);
  const pending = live.refresh();
  assert.equal(calls.length, 1);
  release(jsonResponse(RUN_SNAPSHOT));
  await pending;
  assert.equal(live.refreshing, null);
  live.stop();

  installFetch(() => {
    throw new Error('network down');
  });
  const failing = runLive('r1', { onError: (error) => errors.push(error) });
  failing.start();
  await tick(5);
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /network down/);
  failing.stop();
});

test('refresh resolves quietly for aborts, stopped clients and empty payloads', async () => {
  installEventSource();
  installFetch(() => jsonResponse(null));
  const live = runLive('r1', {});
  live.start();
  await tick(5);
  live.stop();
  assert.equal(await live.refresh(), null);

  installEventSource();
  installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const events = [];
  const stopped = runLive('r1', runHandlers(events));
  stopped.start();
  await tick(5);
  const aborted = new Error('aborted');
  aborted.name = 'AbortError';
  installFetch(() => {
    throw aborted;
  });
  assert.equal(await stopped.refresh(), null);
  stopped.stop();

  installEventSource();
  let calls = 0;
  const inFlight = runLive('r1', runHandlers(events));
  installFetch(() => {
    calls += 1;
    return jsonResponse(calls === 1 ? RUN_SNAPSHOT : { run_id: 'r1', status: 'completed' });
  });
  inFlight.start();
  await tick(5);
  const pending = inFlight.refresh();
  inFlight.stop();
  const payload = await pending;
  assert.equal(payload.status, 'completed');
});

test('stop and closeStream tolerate broken streams and missing handlers', () => {
  installEventSource();
  installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const live = runLive('r1');
  live.start();
  live.es.close = () => {
    throw new Error('close boom');
  };
  live.stop();
  live.stop();
  assert.equal(live.es, null);
  const host = hostLive();
  host.stop();
  assert.equal(host.handlers.onConnection, undefined);
  host.emitConnection({ state: 'x' });
  host.emitError(new Error('x'));
});

test('idle watch refreshes stale streams only', async (t) => {
  mockTimers(t, ['setTimeout', 'setInterval', 'Date']);
  const { calls } = setups();
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await flushMicrotasks();
  live.es.emit('open');
  const before = calls.length;
  t.mock.timers.tick(10000);
  await flushMicrotasks();
  assert.equal(calls.length, before);
  t.mock.timers.tick(10000);
  await flushMicrotasks();
  assert.ok(calls.length > before);
  live.stop();
  t.mock.timers.tick(40000);
  await flushMicrotasks();
});

test('RunLive handles the have-snapshot finish path and repeated events', async () => {
  installEventSource();
  installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await tick(5);
  live.es.emit('snapshot', { run_id: 'r1', status: 'completed' });
  const done = events.find((event) => event[0] === 'done');
  assert.deepEqual(done[1], { run_id: 'r1', status: 'completed', snapshot: null });
  live.es && live.es.emit('snapshot', { run_id: 'r1', status: 'running' });
  live.es && live.es.emit('done', {});
  assert.equal(events.filter((event) => event[0] === 'done').length, 1);
  live.handleSnapshot(null);
  live.stop();
});

test('HostLive streams host snapshots and reacts to window switches', async () => {
  const { calls } = setups((call) => jsonResponse({
    current: { health: 'ok', cpu: { total: 0.2 } },
    series: [{ t: 1 }],
    interval_seconds: 1,
  }));
  const events = [];
  const live = hostLive(
    {
      onConnection: (state) => events.push(['connection', state]),
      onSnapshot: (host, meta) => events.push(['snapshot', host, meta]),
      onHost: (payload, meta) => events.push(['host', payload, meta]),
    },
    { window: 60 },
  );
  assert.equal(live.url, '/api/v1/host/stream');
  assert.equal(live.window, 60);
  live.start();
  await tick(5);
  assert.equal(events[0][0], 'connection');
  const snapshot = events.find((event) => event[0] === 'snapshot');
  assert.equal(snapshot[1].current.health, 'ok');
  const host = events.find((event) => event[0] === 'host');
  assert.deepEqual(host[1], { current: { health: 'ok', cpu: { total: 0.2 } }, point: null });

  live.setWindow('bad');
  assert.equal(live.window, 60);
  live.setWindow(0);
  assert.equal(live.window, 60);
  live.setWindow(120);
  assert.equal(live.window, 120);
  await tick(5);
  assert.equal(calls.length >= 2, true);

  live.es.emit('host', { current: { health: 'warn' }, point: { t: 2 } });
  assert.equal(events[events.length - 1][2].live, true);
  live.es.emitRaw('host', 'null');
  live.handleSnapshot(null);
  live.stop();
  live.setWindow(300);
  assert.equal(live.window, 300);
});


test('transport guards ignore stale sources and finalized runs', async () => {
  const { source } = setups();
  const events = [];
  const live = runLive('r1', runHandlers(events));
  live.start();
  await tick(5);
  const current = live.es;
  current.emitRaw('snapshot', 'null');
  current.emitRaw('state', '{bad');
  current.emit('state', {});
  current.emitRaw('warning', 'null');
  live.handleSnapshot({ status: 'running' });
  assert.equal(events.filter((event) => event[0] === 'state').length, 2);
  current.emitRaw('done', 'null');
  await tick(5);
  assert.equal(live.finalized, true);
  const doneCount = events.filter((event) => event[0] === 'done').length;
  live.finish('completed', true);
  assert.equal(events.filter((event) => event[0] === 'done').length, doneCount);
  current.emit('snapshot', { run_id: 'r1' });
  current.emit('point', { t: 1 });
  current.emit('state', { status: 'running' });
  current.emit('warning', { message: 'late' });
  current.emitRaw('done', 'null');
  current.fail();
  live.scheduleReconnect('finalized');
  live.stop();
  live.scheduleReconnect('stopped');
  assert.equal(events.filter((event) => event[0] === 'connection' && event[1].state === 'reconnecting').length, 0);
});

test('HostLive finishes guards for stale sources and missing meta', async () => {
  const { source } = setups(() => jsonResponse({ current: { health: 'ok' }, series: [] }));
  const events = [];
  const live = hostLive({ onHost: (payload, meta) => events.push([payload, meta]) });
  live.start();
  await tick(5);
  live.handleSnapshot({ current: { health: 'warn' } });
  assert.deepEqual(events[events.length - 1][1], {});
  const first = live.es;
  live.stop();
  first.emit('host', { current: { health: 'bad' } });
  first.emitRaw('host', 'null');
  assert.equal(events.length, 2);
});

test('polling and idle watchers tolerate duplicate start and finalized state', async (t) => {
  mockTimers(t, ['setTimeout', 'setInterval', 'Date']);
  removeEventSource();
  installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const live = runLive('r1', {});
  live.stopped = false;
  live.startPolling();
  live.startPolling();
  live.startIdleWatch();
  live.startIdleWatch();
  t.mock.timers.tick(5);
  await flushMicrotasks();
  live.stopped = true;
  live.finalized = false;
  t.mock.timers.tick(10000);
  await flushMicrotasks();
  live.stopped = false;
  live.finalized = true;
  t.mock.timers.tick(10000);
  await flushMicrotasks();
  live.stopped = true;
  live.finalized = true;
  t.mock.timers.tick(10000);
  await flushMicrotasks();
  live.stopped = false;
  live.finalized = false;
  t.mock.timers.tick(10000);
  await flushMicrotasks();
  live.finalized = true;
  live.clearTimers();
});

test('refresh ignores rejections after finalization and reconnect timers after stop', async (t) => {
  mockTimers(t, ['setTimeout', 'Date']);
  installEventSource();
  let rejectFetch;
  installFetch(() => new Promise((resolve, reject) => {
    rejectFetch = reject;
  }));
  const errors = [];
  const live = runLive('r1', { onError: (error) => errors.push(error) });
  live.start();
  await flushMicrotasks();
  live.finish('completed', true);
  rejectFetch(new Error('late failure'));
  await flushMicrotasks();
  assert.equal(errors.length, 0);

  installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const reconnect = runLive('r1', {});
  reconnect.start();
  await flushMicrotasks();
  reconnect.es.fail();
  reconnect.stop();
  t.mock.timers.tick(30000);
  await flushMicrotasks();
  installFetch(() => jsonResponse(RUN_SNAPSHOT));
  const late = runLive('r1', {});
  late.start();
  await flushMicrotasks();
  late.es.fail();
  late.finalized = true;
  late.stopped = false;
  t.mock.timers.tick(1000);
  await flushMicrotasks();
});

test('HostLive handles snapshots without a current sample', async () => {
  installEventSource();
  installFetch(() => jsonResponse({ series: [] }));
  const events = [];
  const live = hostLive({ onSnapshot: (host, meta) => events.push([host, meta]) });
  live.start();
  await tick(5);
  assert.equal(events.length, 1);
  assert.deepEqual(events[0][1], { backfill: true });
  live.handleSnapshot({ current: null });
  live.stop();
});