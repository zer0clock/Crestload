import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { teardownDom, setupDom } from './helpers/env.js';
import { THEMES, getTheme, initTheme, onThemeChange, setTheme, toggleTheme } from '../static/js/theme.js';

let originalConsoleError;

beforeEach(() => {
  setupDom();
  originalConsoleError = console.error;
});

afterEach(() => {
  console.error = originalConsoleError;
  teardownDom();
});

test('getTheme normalises the data-theme attribute', () => {
  assert.equal(getTheme(), 'dark');
  document.documentElement.setAttribute('data-theme', 'light');
  assert.equal(getTheme(), 'light');
  document.documentElement.setAttribute('data-theme', 'weird');
  assert.equal(getTheme(), 'dark');
  document.documentElement.removeAttribute('data-theme');
  assert.equal(getTheme(), 'dark');
});

test('setTheme applies DOM state, persists and notifies listeners', () => {
  const seen = [];
  const unsubscribe = onThemeChange((theme) => seen.push(theme));
  assert.equal(setTheme('light'), 'light');
  assert.equal(document.documentElement.getAttribute('data-theme'), 'light');
  assert.equal(document.documentElement.style.colorScheme, 'light');
  assert.equal(document.querySelector('meta[name="theme-color"]').getAttribute('content'), '#F5F7FA');
  assert.equal(window.localStorage.getItem('crestload.theme'), 'light');
  assert.deepEqual(seen, ['light']);

  assert.equal(setTheme('weird'), 'dark');
  assert.equal(document.documentElement.style.colorScheme, 'dark');
  assert.equal(document.querySelector('meta[name="theme-color"]').getAttribute('content'), '#070B12');
  assert.deepEqual(seen, ['light', 'dark']);

  assert.equal(setTheme('light', { persist: false }), 'light');
  assert.equal(window.localStorage.getItem('crestload.theme'), 'dark');
  unsubscribe();
  setTheme('dark');
  assert.deepEqual(seen, ['light', 'dark', 'light']);
  assert.deepEqual(THEMES, ['dark', 'light']);
});

test('setTheme tolerates storage and listener failures', () => {
  const errors = [];
  console.error = (...args) => errors.push(args.join(' '));
  const storage = window.localStorage;
  Object.defineProperty(window, 'localStorage', {
    configurable: true,
    value: {
      getItem: () => null,
      setItem: () => {
        throw new Error('quota');
      },
    },
  });
  const off = onThemeChange(() => {
    throw new Error('listener boom');
  });
  assert.equal(setTheme('light'), 'light');
  assert.equal(document.documentElement.getAttribute('data-theme'), 'light');
  assert.match(errors.join('\n'), /theme listener failed/);
  off();
  Object.defineProperty(window, 'localStorage', { configurable: true, value: storage });
});

test('setTheme skips the theme-color meta when it is absent', () => {
  setupDom({ html: '<!doctype html><html data-theme="dark"><head></head><body></body></html>' });
  assert.equal(setTheme('light'), 'light');
  assert.equal(document.querySelector('meta[name="theme-color"]'), null);
});

test('toggleTheme flips dark/light and initTheme reapplies the current value', () => {
  assert.equal(toggleTheme(), 'light');
  assert.equal(toggleTheme(), 'dark');
  document.documentElement.setAttribute('data-theme', 'light');
  assert.equal(initTheme(), 'light');
  assert.equal(document.documentElement.style.colorScheme, 'light');
});

test('onThemeChange ignores non-functions', () => {
  const off = onThemeChange('nope');
  assert.equal(typeof off, 'function');
  off();
});

test('theme-init classic script applies the stored theme and exposes its test hook', async () => {
  setupDom({ html: '<!doctype html><html><head></head><body></body></html>' });
  window.localStorage.setItem('crestload.theme', 'light');
  await import('../static/js/theme-init.js');
  assert.equal(document.documentElement.getAttribute('data-theme'), 'light');
  const hook = window.__crestloadThemeInit;
  assert.ok(hook);
  assert.deepEqual(hook.themes, ['light', 'dark']);
  assert.equal(hook.resolveTheme('light'), 'light');
  assert.equal(hook.resolveTheme('dark'), 'dark');
  assert.equal(hook.resolveTheme('other'), 'dark');
  assert.equal(hook.resolveTheme(undefined), 'dark');
  assert.equal(hook.applyInitialTheme('dark'), 'dark');
  assert.equal(document.documentElement.getAttribute('data-theme'), 'dark');
  assert.equal(hook.readStoredTheme(), 'light');
  const storage = window.localStorage;
  Object.defineProperty(window, 'localStorage', {
    configurable: true,
    get() {
      throw new Error('private mode');
    },
  });
  assert.equal(hook.readStoredTheme(), 'dark');
  Object.defineProperty(window, 'localStorage', { configurable: true, value: storage });
});
