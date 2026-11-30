// Hash router for the zero-build UI: #/path?query -> page render function.
// Each page receives an AbortSignal that fires when the route is left.

import { mount, html } from './dom.js';

/** Parse a location hash into { path, query }. */
export function parseHash(hash) {
  let raw = String(hash === undefined || hash === null ? '' : hash);
  if (raw.startsWith('#')) raw = raw.slice(1);
  if (!raw) raw = '/';
  if (!raw.startsWith('/')) raw = '/' + raw;
  const queryIndex = raw.indexOf('?');
  const pathPart = queryIndex >= 0 ? raw.slice(0, queryIndex) : raw;
  const queryPart = queryIndex >= 0 ? raw.slice(queryIndex + 1) : '';
  let path = pathPart;
  if (path.length > 1) path = path.replace(/\/+$/, '');
  return { path, query: new URLSearchParams(queryPart) };
}

function safeDecode(value) {
  try {
    return decodeURIComponent(value);
  } catch (error) {
    return value;
  }
}

/** Match a path against a pattern such as /runs/:id. Returns params or null. */
export function matchPattern(pattern, path) {
  if (pattern === path) return {};
  const patternParts = pattern.split('/').filter(Boolean);
  const pathParts = path.split('/').filter(Boolean);
  if (patternParts.length !== pathParts.length) return null;
  const params = {};
  for (let i = 0; i < patternParts.length; i += 1) {
    const expected = patternParts[i];
    const actual = pathParts[i];
    if (expected.startsWith(':')) {
      params[expected.slice(1)] = safeDecode(actual);
    } else if (expected !== actual) {
      return null;
    }
  }
  return params;
}

export function notFoundMarkup(path) {
  return html`
    <div class="page">
      <div class="state-box state-empty">
        <p class="state-title">页面不存在</p>
        <p class="state-detail">找不到路由 ${path}，请从顶部导航重新进入。</p>
        <p><a class="btn btn-ghost btn-sm" href="#/">返回压测配置</a></p>
      </div>
    </div>`;
}

export class Router {
  constructor(options = {}) {
    this.routes = [];
    this.onNavigate = options.onNavigate || null;
    this.container = options.container || null;
    this._navToken = 0;
    this._controller = null;
    this._cleanup = null;
    this._started = false;
    this._onHashChange = () => this.handle();
    this.current = null;
  }

  add(pattern, handler) {
    this.routes.push({ pattern, handler });
    return this;
  }

  start() {
    if (this._started) return this;
    this._started = true;
    window.addEventListener('hashchange', this._onHashChange);
    if (!window.location.hash) {
      history.replaceState(null, '', '#/');
    }
    this.handle();
    return this;
  }

  navigate(path, options = {}) {
    const target = '#' + (String(path).startsWith('/') ? String(path) : '/' + String(path));
    if (options.replace) {
      if (window.location.hash === target) return;
      history.replaceState(null, '', target);
      this.handle();
      return;
    }
    if (window.location.hash === target) {
      this.handle();
      return;
    }
    window.location.hash = target;
  }

  getContainer() {
    return this.container || document.getElementById('app-main');
  }

  findRoute(path) {
    for (const route of this.routes) {
      const params = matchPattern(route.pattern, path);
      if (params) return { route, params };
    }
    return null;
  }

  handle() {
    const token = (this._navToken += 1);
    const { path, query } = parseHash(window.location.hash);

    if (this._controller) {
      this._controller.abort();
      this._controller = null;
    }
    if (this._cleanup) {
      try {
        this._cleanup();
      } catch (error) {
        console.error('页面清理失败', error);
      }
      this._cleanup = null;
    }

    const controller = new AbortController();
    this._controller = controller;
    const matched = this.findRoute(path);
    this.current = { path, query, params: matched ? matched.params : {} };
    if (typeof this.onNavigate === 'function') {
      try {
        this.onNavigate(this.current);
      } catch (error) {
        console.error('导航回调失败', error);
      }
    }

    const container = this.getContainer();
    if (!container) return;
    container.innerHTML = '';
    window.scrollTo(0, 0);

    if (!matched) {
      mount(container, notFoundMarkup(path));
      return;
    }

    const ctx = {
      params: matched.params,
      query,
      path,
      signal: controller.signal,
      navigate: (target, options) => this.navigate(target, options),
    };
    try {
      const result = matched.route.handler(container, ctx);
      if (typeof result === 'function') {
        if (token !== this._navToken) result();
        else this._cleanup = result;
      } else if (result && typeof result.then === 'function') {
        result
          .then((cleanup) => {
            if (typeof cleanup !== 'function') return;
            if (token !== this._navToken) cleanup();
            else this._cleanup = cleanup;
          })
          .catch((error) => {
            console.error('页面渲染失败', error);
            mount(
              container,
              html`<div class="state-box state-error"><p class="state-title">页面渲染失败</p><p class="state-detail">${error && error.message ? error.message : String(error)}</p></div>`,
            );
          });
      }
    } catch (error) {
      console.error('页面渲染失败', error);
      mount(
        container,
        html`<div class="state-box state-error"><p class="state-title">页面渲染失败</p><p class="state-detail">${error && error.message ? error.message : String(error)}</p></div>`,
      );
    }
  }

  destroy() {
    window.removeEventListener('hashchange', this._onHashChange);
    if (this._controller) this._controller.abort();
    if (this._cleanup) this._cleanup();
    this._controller = null;
    this._cleanup = null;
    this._started = false;
  }
}
