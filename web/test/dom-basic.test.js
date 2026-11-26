import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setupDom, teardownDom } from './helpers/env.js';
import { SafeHTML, raw } from '../static/js/format.js';
import {
  debounce,
  formatError,
  h,
  isAbortError,
  mount,
  on,
  qs,
  qsa,
  setHidden,
  setHTML,
  setText,
} from '../static/js/dom.js';

beforeEach(() => {
  setupDom();
});

afterEach(() => {
  teardownDom();
});

test('qs/qsa query a root or the document and tolerate a null root', () => {
  document.body.innerHTML = '<div id="x" class="row"></div><div class="row"></div>';
  assert.equal(qs('#x').id, 'x');
  assert.equal(qs('.missing'), null);
  assert.equal(qs('.missing', null), null);
  assert.equal(qsa('.row').length, 2);
  assert.deepEqual(qsa('.row', null), []);
  const scope = document.getElementById('x');
  assert.equal(qsa('.row', scope).length, 0);
});

test('h builds elements with props, listeners, dataset and text', () => {
  const clicks = [];
  const el = h('button', { class: 'btn', 'data-role': 'go', text: 'click', onClick: () => clicks.push('hit'), disabled: false, hidden: null }, null, undefined, false);
  assert.equal(el.tagName, 'BUTTON');
  assert.equal(el.className, 'btn');
  assert.equal(el.getAttribute('data-role'), 'go');
  assert.equal(el.textContent, 'click');
  el.click();
  assert.deepEqual(clicks, ['hit']);
  assert.equal(el.hasAttribute('disabled'), false);
  assert.equal(el.hasAttribute('hidden'), false);

  const withDataSet = h('div', { dataset: { runId: '42' }, className: 'alias' });
  assert.equal(withDataSet.className, 'alias');
  assert.equal(withDataSet.dataset.runId, '42');
  const stringDataSet = h('div', { dataset: 'raw' });
  assert.equal(stringDataSet.getAttribute('dataset'), 'raw');
});

test('h treats non-object props as children and flattens nested arrays', () => {
  const text = h('p', 'hello', [' world', [h('b', 'bold')]], 0);
  assert.equal(text.textContent, 'hello worldbold0');
  assert.equal(text.firstChild.nodeType, 3);
  assert.equal(text.querySelector('b').textContent, 'bold');
  assert.ok(text.querySelector('b') instanceof Node);
  assert.equal(h('p', null).textContent, '');
  assert.equal(h('p').tagName, 'P');
  const safeProp = h('div', raw('<b>x</b>'));
  assert.equal(safeProp.textContent, '<b>x</b>');
});

test('mount accepts SafeHTML, Node, null and plain values', () => {
  const container = document.createElement('div');
  assert.equal(mount(null, 'x'), null);
  mount(container, raw('<b>safe</b>'));
  assert.equal(container.innerHTML, '<b>safe</b>');
  const child = document.createElement('span');
  child.textContent = 'node';
  mount(container, child);
  assert.equal(container.childNodes.length, 1);
  assert.equal(container.firstChild, child);
  mount(container, null);
  assert.equal(container.childNodes.length, 0);
  mount(container, undefined);
  assert.equal(container.childNodes.length, 0);
  mount(container, 42);
  assert.equal(container.textContent, '42');
  assert.equal(mount(container, { toString: () => 'obj' }), container);
});

test('setText/setHTML/setHidden support ids, elements and missing targets', () => {
  document.body.innerHTML = '<div id="a"></div>';
  setText('a', 'text');
  assert.equal(document.getElementById('a').textContent, 'text');
  setText('a', null);
  assert.equal(document.getElementById('a').textContent, '');
  setText('missing', 'x');
  const el = document.createElement('span');
  setText(el, 7);
  assert.equal(el.textContent, '7');

  setHTML('a', raw('<b>safe</b>'));
  assert.equal(document.getElementById('a').innerHTML, '<b>safe</b>');
  setHTML('a', '<i>raw</i>');
  assert.equal(document.getElementById('a').innerHTML, '<i>raw</i>');
  setHTML('a', null);
  assert.equal(document.getElementById('a').innerHTML, '');
  setHTML('missing', 'x');
  const span = document.createElement('span');
  setHTML(span, raw('<u>u</u>'));
  assert.equal(span.innerHTML, '<u>u</u>');

  setHidden('a', 1);
  assert.equal(document.getElementById('a').hidden, true);
  setHidden('a', 0);
  assert.equal(document.getElementById('a').hidden, false);
  setHidden('missing', true);
  const div = document.createElement('div');
  setHidden(div, '');
  assert.equal(div.hidden, false);
});

test('on delegates events and returns an unsubscribe function', () => {
  document.body.innerHTML = '<div id="root"><button data-role="go"><span>go</span></button><em>other</em></div>';
  const root = document.getElementById('root');
  const seen = [];
  const off = on(root, 'click', '[data-role]', (event, target) => seen.push([event.type, target.dataset.role]));
  root.querySelector('span').click();
  assert.deepEqual(seen, [['click', 'go']]);
  root.querySelector('em').click();
  assert.equal(seen.length, 1);
  const textNode = root.querySelector('em').firstChild;
  textNode.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  assert.equal(seen.length, 1);
  off();
  root.querySelector('span').click();
  assert.equal(seen.length, 1);

  const noop = on(null, 'click', '[data-role]', () => {});
  assert.equal(typeof noop, 'function');
  noop();
});

test('isAbortError and formatError describe failures', () => {
  assert.equal(isAbortError(null), false);
  assert.equal(isAbortError(undefined), false);
  assert.equal(isAbortError({ name: 'AbortError' }), true);
  assert.equal(isAbortError({ code: 'ABORTED' }), true);
  assert.equal(isAbortError(new Error('x')), false);
  assert.equal(formatError(null), '未知错误');
  assert.equal(formatError('plain'), 'plain');
  assert.equal(formatError(new Error('boom')), 'boom');
  assert.equal(formatError({}), '[object Object]');
});

test('debounce coalesces calls, exposes cancel and can fire again later', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls = [];
  const fn = debounce((value) => calls.push(value), 120);
  fn(1);
  fn(2);
  fn(3);
  t.mock.timers.tick(119);
  assert.deepEqual(calls, []);
  t.mock.timers.tick(1);
  assert.deepEqual(calls, [3]);
  fn(4);
  fn.cancel();
  t.mock.timers.tick(200);
  assert.deepEqual(calls, [3]);
  fn(5);
  t.mock.timers.tick(120);
  assert.deepEqual(calls, [3, 5]);
  t.mock.timers.reset();
});
