// Shared jsdom environment for the zero-build UI unit tests.
// Installs a real DOM from jsdom plus small, controllable browser APIs
// (requestAnimationFrame, ResizeObserver) on the Node global object.

import { JSDOM } from 'jsdom';

const DEFAULT_HTML =
  '<!doctype html><html lang="zh-CN" data-theme="dark"><head>' +
  '<meta name="theme-color" content="#070B12"></head><body>' +
  '<div id="toast-root" class="toast-root"></div>' +
  '<main id="app-main"></main></body></html>';

const DOM_GLOBALS = [
  'Node',
  'Element',
  'HTMLElement',
  'SVGElement',
  'DocumentFragment',
  'Event',
  'CustomEvent',
  'EventTarget',
  'Blob',
  'File',
  'FileReader',
  'HTMLDialogElement',
  'URLSearchParams',
  'MutationObserver',
];

let currentDom = null;
let originalFetch = globalThis.fetch;

function define(name, value) {
  Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
}

export function setupDom(options = {}) {
  teardownDom();
  const dom = new JSDOM(options.html || DEFAULT_HTML, {
    url: options.url || 'http://localhost/',
    pretendToBeVisual: true,
  });
  currentDom = dom;
  const { window } = dom;
  window.scrollTo = () => {};
  window.print = () => {
    window.__printed = (window.__printed || 0) + 1;
  };
  define('window', window);
  define('document', window.document);
  define('navigator', window.navigator);
  define('location', window.location);
  define('history', window.history);
  define('localStorage', window.localStorage);
  define('getComputedStyle', window.getComputedStyle.bind(window));
  for (const name of DOM_GLOBALS) define(name, window[name]);
  define('requestAnimationFrame', (callback) => setTimeout(() => callback(Date.now()), 0));
  define('cancelAnimationFrame', (handle) => clearTimeout(handle));
  installResizeObserver();
  window.__crestload = { charts: [] };
  return dom;
}

export function teardownDom() {
  if (currentDom) {
    currentDom.window.close();
    currentDom = null;
  }
  globalThis.fetch = originalFetch;
}

export function getWindow() {
  return currentDom ? currentDom.window : null;
}

export function setHidden(hidden) {
  Object.defineProperty(globalThis.document, 'hidden', {
    value: Boolean(hidden),
    configurable: true,
  });
}

export function installResizeObserver() {
  const instances = [];
  class FakeResizeObserver {
    constructor(callback) {
      this.callback = callback;
      this.observed = [];
      instances.push(this);
    }
    observe(target) {
      this.observed.push(target);
    }
    disconnect() {
      this.disconnected = true;
    }
  }
  define('ResizeObserver', FakeResizeObserver);
  define('__resizeObservers', instances);
  return instances;
}

export function removeResizeObserver() {
  delete globalThis.ResizeObserver;
  delete globalThis.__resizeObservers;
}

export function resizeObservers() {
  return globalThis.__resizeObservers || [];
}
