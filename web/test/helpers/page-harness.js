// Page-level test harness: jsdom shell + API router + ECharts/EventSource stubs.

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { setupDom, teardownDom } from './env.js';
import { installEcharts, removeEcharts } from './echarts.js';
import { installEventSource, removeEventSource } from './live-fakes.js';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');

export function loadShellHtml() {
  return fs.readFileSync(path.join(root, 'web/static/index.html'), 'utf8');
}

export function makeResponse(payload, status = 200) {
  if (payload instanceof Response) return payload;
  if (payload && payload.__text !== undefined) {
    return new Response(payload.__text, { status, headers: { 'content-type': 'text/plain' } });
  }
  return new Response(JSON.stringify(payload === undefined ? null : payload), {
    status,
    headers: { 'content-type': 'application/json' },
  });
}

function matches(matcher, url) {
  if (matcher instanceof RegExp) return matcher.test(url);
  return url.startsWith(matcher);
}

/**
 * Install a fetch router. routes is an array of [matcher, respond]: matcher is
 * a RegExp (tested against the URL) or a string prefix; respond is a payload, a
 * Response, an Error, or a function(call). Special payloads: { __error },
 * { __status, body }, { __abort }.
 */
export function installApi(routes = []) {
  const calls = [];
  let table = routes;
  globalThis.fetch = async (url, init = {}) => {
    const call = {
      url: String(url),
      method: init.method || 'GET',
      body: init.body,
      headers: init.headers || {},
    };
    calls.push(call);
    for (const [matcher, respond] of table) {
      if (!matches(matcher, call.url)) continue;
      const value = typeof respond === 'function' ? await respond(call) : respond;
      if (value instanceof Error) throw value;
      if (value instanceof Response) return value;
      if (value && value.__error) throw new Error(value.__error);
      if (value && value.__abort) {
        const error = new Error('aborted');
        error.name = 'AbortError';
        throw error;
      }
      if (value && typeof value.__status === 'number') return makeResponse(value.body, value.__status);
      return makeResponse(value);
    }
    return makeResponse({});
  };
  return {
    calls,
    setRoutes(next) {
      table = next;
    },
    addRoute(matcher, respond) {
      table = table.concat([[matcher, respond]]);
    },
    count(matcher) {
      return calls.filter((call) => matches(matcher, call.url)).length;
    },
    urls(matcher) {
      return calls.filter((call) => matches(matcher, call.url)).map((call) => call.url);
    },
  };
}

export function setupPageDom(html) {
  const dom = setupDom({ html: html || loadShellHtml(), url: 'http://localhost/' });
  const echarts = installEcharts();
  if (window.HTMLDialogElement && !window.HTMLDialogElement.prototype.close) {
    window.HTMLDialogElement.prototype.close = function close() {
      this.removeAttribute('open');
    };
  }
  return { dom, echarts };
}

export function teardownPage() {
  removeEventSource();
  removeEcharts();
  teardownDom();
}

export function makeCtx(options = {}) {
  const controller = new AbortController();
  const navigations = [];
  const ctx = {
    params: options.params || {},
    query: new URLSearchParams(options.query || ''),
    path: options.path || '/',
    signal: controller.signal,
    navigate: (target, navOptions) => {
      navigations.push([target, navOptions]);
    },
  };
  return {
    ctx,
    controller,
    navigations,
    abort() {
      controller.abort();
    },
  };
}

/** Run a page factory and always return a cleanup function. */
export function renderPage(factory, container, ctx) {
  const cleanup = factory(container, ctx);
  return typeof cleanup === 'function' ? cleanup : () => {};
}

export function click(node) {
  node.dispatchEvent(new node.ownerDocument.defaultView.MouseEvent('click', { bubbles: true }));
}

export function setValue(node, value, eventName = 'input') {
  if (node.type === 'checkbox') node.checked = Boolean(value);
  else node.value = value;
  node.dispatchEvent(new node.ownerDocument.defaultView.Event(eventName, { bubbles: true }));
}

export function submit(form) {
  form.dispatchEvent(new form.ownerDocument.defaultView.Event('submit', { bubbles: true, cancelable: true }));
}

export function installSources() {
  return installEventSource();
}