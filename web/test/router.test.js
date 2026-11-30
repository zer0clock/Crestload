import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setupDom, teardownDom } from './helpers/env.js';
import { settle } from './helpers/timers.js';
import { Router, matchPattern, notFoundMarkup, parseHash } from '../static/js/router.js';

let originalConsoleError;

beforeEach(() => {
  setupDom();
  originalConsoleError = console.error;
});

afterEach(() => {
  console.error = originalConsoleError;
  teardownDom();
});

test('parseHash normalises hashes and extracts the query', () => {
  assert.equal(parseHash(undefined).path, '/');
  assert.equal(parseHash(null).path, '/');
  assert.equal(parseHash('').path, '/');
  assert.equal(parseHash('#').path, '/');
  const runs = parseHash('#/runs/42?series=5&x=');
  assert.equal(runs.path, '/runs/42');
  assert.equal(runs.query.get('series'), '5');
  assert.equal(runs.query.get('x'), '');
  assert.equal(parseHash('scripts').path, '/scripts');
  assert.equal(parseHash('/scripts/').path, '/scripts');
  assert.equal(parseHash('?a=1').path, '/');
  assert.equal(parseHash('?a=1').query.get('a'), '1');
});

test('matchPattern resolves params and rejects mismatches', () => {
  assert.deepEqual(matchPattern('/runs/:id', '/runs/42'), { id: '42' });
  assert.deepEqual(matchPattern('/scripts', '/scripts'), {});
  assert.equal(matchPattern('/runs/:id', '/runs'), null);
  assert.equal(matchPattern('/runs/:id', '/runs/1/extra'), null);
  assert.equal(matchPattern('/runs/:id', '/reports/1'), null);
  assert.deepEqual(matchPattern('/runs/:id', '/runs/a%2Fb'), { id: 'a/b' });
  assert.deepEqual(matchPattern('/runs/:id', '/runs/%E0%A4%A'), { id: '%E0%A4%A' });
});

test('notFoundMarkup escapes the path', () => {
  const markup = String(notFoundMarkup('/<bad>'));
  assert.match(markup, /页面不存在/);
  assert.match(markup, /&lt;bad&gt;/);
});

test('Router add/findRoute/getContainer keep the expected shape', () => {
  const router = new Router();
  assert.deepEqual(router.routes, []);
  assert.equal(router.current, null);
  const handler = () => {};
  assert.equal(router.add('/a', handler), router);
  assert.equal(router.routes.length, 1);
  const found = router.findRoute('/a');
  assert.equal(found.route.handler, handler);
  assert.deepEqual(found.params, {});
  assert.equal(router.findRoute('/b'), null);
  assert.ok(router.getContainer() instanceof Element);
  const own = document.createElement('div');
  const custom = new Router({ container: own });
  assert.equal(custom.getContainer(), own);
});

test('handle mounts the not-found page when no route matches', () => {
  const container = document.getElementById('app-main');
  window.history.replaceState(null, '', '#/missing');
  const router = new Router({ container });
  router.handle();
  assert.match(container.textContent, /页面不存在/);
  assert.match(container.innerHTML, /#\/history|返回压测配置|#\//);
  assert.equal(router.current.path, '/missing');
  assert.deepEqual(router.current.params, {});
});

test('handle passes a navigation context and runs cleanup on the next navigation', async () => {
  const container = document.getElementById('app-main');
  const contexts = [];
  const cleanups = [];
  const router = new Router({ container });
  router.add('/runs/:id', (el, ctx) => {
    contexts.push(ctx);
    el.dataset.view = 'run';
    return () => cleanups.push('run');
  });
  window.history.replaceState(null, '', '#/runs/7?tab=errors');
  router.handle();
  assert.equal(contexts.length, 1);
  assert.equal(contexts[0].path, '/runs/7');
  assert.deepEqual(contexts[0].params, { id: '7' });
  assert.equal(contexts[0].query.get('tab'), 'errors');
  assert.ok(contexts[0].signal instanceof AbortSignal);
  assert.equal(typeof contexts[0].navigate, 'function');
  assert.equal(container.dataset.view, 'run');

  window.history.replaceState(null, '', '#/');
  router.handle();
  assert.deepEqual(cleanups, ['run']);
  assert.match(container.textContent, /页面不存在/);
});

test('the route context navigate helper is wired to the router', () => {
  const container = document.getElementById('app-main');
  let context;
  const router = new Router({ container });
  router.add('/a', (el, ctx) => {
    context = ctx;
    return undefined;
  });
  router.add('/b', () => {});
  window.history.replaceState(null, '', '#/a');
  router.handle();
  context.navigate('/b', { replace: true });
  assert.equal(router.current.path, '/b');
  assert.equal(window.location.hash, '#/b');
});

test('replace navigation to the current hash does not re-render', () => {
  const container = document.getElementById('app-main');
  const renders = [];
  const router = new Router({ container });
  router.add('/scripts/:id', (el, ctx) => {
    renders.push(ctx.params.id);
  });
  window.history.replaceState(null, '', '#/scripts/new');
  router.handle();
  assert.deepEqual(renders, ['new']);

  router.navigate('/scripts/new', { replace: true });
  assert.deepEqual(renders, ['new']);
  assert.equal(router.current.path, '/scripts/new');

  router.navigate('/scripts/new');
  assert.deepEqual(renders, ['new', 'new']);
});

test('cleanup failures are logged and navigation continues', () => {
  const errors = [];
  console.error = (...args) => errors.push(args.join(' '));
  const container = document.getElementById('app-main');
  const router = new Router({ container });
  router.add('/', () => () => {
    throw new Error('cleanup boom');
  });
  window.history.replaceState(null, '', '#/');
  router.handle();
  router.handle();
  assert.match(errors.join('\n'), /页面清理失败/);
});

test('sync handler errors render the error state', () => {
  const errors = [];
  console.error = (...args) => errors.push(args.join(' '));
  const container = document.getElementById('app-main');
  const router = new Router({ container });
  router.add('/boom', () => {
    throw new Error('sync boom');
  });
  window.history.replaceState(null, '', '#/boom');
  router.handle();
  assert.match(container.textContent, /页面渲染失败/);
  assert.match(container.textContent, /sync boom/);
  assert.match(errors.join('\n'), /页面渲染失败/);
});

test('async handlers store their cleanup and render rejection errors', async () => {
  const container = document.getElementById('app-main');
  const cleanups = [];
  const router = new Router({ container });
  let resolveView;
  router.add('/slow', () => new Promise((resolve) => {
    resolveView = resolve;
  }));
  router.add('/reject', () => Promise.reject(new Error('async boom')));
  const errors = [];
  console.error = (...args) => errors.push(args.join(' '));

  window.history.replaceState(null, '', '#/slow');
  router.handle();
  resolveView(() => cleanups.push('slow'));
  await settle();
  window.history.replaceState(null, '', '#/');
  router.handle();
  assert.deepEqual(cleanups, ['slow']);

  router.add('/', () => undefined);
  window.history.replaceState(null, '', '#/reject');
  router.handle();
  await settle();
  assert.match(container.textContent, /async boom/);
  assert.match(errors.join('\n'), /页面渲染失败/);

  window.history.replaceState(null, '', '#/slow');
  router.handle();
  resolveView();
  await settle();
  window.history.replaceState(null, '', '#/');
  router.handle();
  assert.deepEqual(cleanups, ['slow']);
});

test('a stale async handler cleanup runs immediately', async () => {
  const container = document.getElementById('app-main');
  const cleanups = [];
  const router = new Router({ container });
  let resolveStale;
  router.add('/stale', () => new Promise((resolve) => {
    resolveStale = resolve;
  }));
  router.add('/', () => {});
  window.history.replaceState(null, '', '#/stale');
  router.handle();
  window.history.replaceState(null, '', '#/');
  router.handle();
  resolveStale(() => cleanups.push('stale'));
  await settle();
  assert.deepEqual(cleanups, ['stale']);
});

test('onNavigate receives the route and its failures are logged', () => {
  const errors = [];
  console.error = (...args) => errors.push(args.join(' '));
  const seen = [];
  const container = document.getElementById('app-main');
  const router = new Router({
    container,
    onNavigate: (current) => {
      seen.push(current.path);
      throw new Error('nav boom');
    },
  });
  router.add('/', () => {});
  window.history.replaceState(null, '', '#/');
  router.handle();
  assert.deepEqual(seen, ['/']);
  assert.match(errors.join('\n'), /导航回调失败/);
});

test('start wires hashchange, replaces empty hashes and destroy detaches', async () => {
  const container = document.getElementById('app-main');
  const router = new Router({ container });
  const rendered = [];
  router.add('/', () => {
    rendered.push('home');
  });
  router.add('/scripts', () => {
    rendered.push('scripts');
  });
  assert.equal(router.start(), router);
  assert.equal(window.location.hash, '#/');
  assert.deepEqual(rendered, ['home']);
  assert.equal(router.start(), router);
  assert.deepEqual(rendered, ['home']);

  router.navigate('/scripts');
  await settle();
  assert.equal(window.location.hash, '#/scripts');
  assert.deepEqual(rendered, ['home', 'scripts']);

  router.navigate('/scripts');
  assert.deepEqual(rendered, ['home', 'scripts', 'scripts']);

  router.navigate('/history', { replace: true });
  assert.equal(window.location.hash, '#/history');
  assert.equal(router.current.path, '/history');

  router.destroy();
  router.destroy();
  assert.equal(router._started, false);
  router.navigate('/scripts');
  await settle();
  assert.deepEqual(rendered, ['home', 'scripts', 'scripts']);
});

test('navigate without a leading slash still produces a hash route', () => {
  const router = new Router({ container: document.getElementById('app-main') });
  router.add('/x', () => {});
  window.location.hash = '#/other';
  router.navigate('x');
  assert.equal(window.location.hash, '#/x');
});

test('reentrant navigation discards and runs the stale sync cleanup', () => {
  const container = document.getElementById('app-main');
  const ran = [];
  const router = new Router({ container });
  window.history.replaceState(null, '', '#/first');
  router.add('/first', () => {
    router.navigate('/second', { replace: true });
    return () => ran.push('first');
  });
  router.add('/second', () => () => ran.push('second'));
  router.handle();
  assert.deepEqual(ran, ['first']);
  assert.equal(router.current.path, '/second');
});

test('non-Error rejection and throw values are stringified in the error state', async () => {
  const container = document.getElementById('app-main');
  const router = new Router({ container });
  const errors = [];
  console.error = (...args) => errors.push(args.join(' '));
  router.add('/reject-string', () => Promise.reject('plain failure'));
  window.history.replaceState(null, '', '#/reject-string');
  router.handle();
  await settle();
  assert.match(container.textContent, /plain failure/);

  router.add('/throw-string', () => {
    throw 'thrown string';
  });
  window.history.replaceState(null, '', '#/throw-string');
  router.handle();
  assert.match(container.textContent, /thrown string/);
  assert.equal(errors.length >= 2, true);
});

test('destroy aborts the active signal and runs a stored cleanup', () => {
  const container = document.getElementById('app-main');
  const ran = [];
  let signal;
  const router = new Router({ container });
  router.add('/', (el, ctx) => {
    signal = ctx.signal;
    return () => ran.push('cleanup');
  });
  window.history.replaceState(null, '', '#/');
  router.handle();
  router.destroy();
  assert.equal(signal.aborted, true);
  assert.deepEqual(ran, ['cleanup']);
});

test('start evaluates the stored-hash check when a hash is present', () => {
  window.location.hash = '#/scripts';
  const router = new Router({ container: document.getElementById('app-main') });
  router.add('/scripts', () => {});
  router.start();
  assert.equal(router.current.path, '/scripts');
  router.destroy();
});

test('handle without a container silently stops after navigation bookkeeping', () => {
  document.getElementById('app-main').remove();
  const seen = [];
  const router = new Router({ onNavigate: (current) => seen.push(current.path) });
  router.add('/', () => {
    throw new Error('must not run');
  });
  window.history.replaceState(null, '', '#/');
  router.handle();
  assert.deepEqual(seen, ['/']);
});
