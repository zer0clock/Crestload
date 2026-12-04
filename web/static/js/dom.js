// Small DOM helpers: element builder, delegated events, toasts, dialogs and
// loading/empty/error states. Every dynamic text path goes through escapeHTML.

import { escapeHTML, html, raw, SafeHTML } from './format.js';

export { escapeHTML, html, raw, SafeHTML };

export function qs(selector, root = document) {
  return root ? root.querySelector(selector) : null;
}

export function qsa(selector, root = document) {
  return root ? Array.from(root.querySelectorAll(selector)) : [];
}

function isPropsObject(value) {
  return (
    value !== null &&
    typeof value === 'object' &&
    !(value instanceof Node) &&
    !(value instanceof SafeHTML) &&
    !Array.isArray(value)
  );
}

/** Create an element. Safe for untrusted text children: they become text nodes. */
export function h(tag, props, ...children) {
  const el = document.createElement(tag);
  if (isPropsObject(props)) {
    for (const [key, value] of Object.entries(props)) {
      if (value === null || value === undefined || value === false) continue;
      if (key === 'class' || key === 'className') {
        el.className = String(value);
      } else if (key === 'dataset' && typeof value === 'object') {
        Object.assign(el.dataset, value);
      } else if (key === 'text') {
        el.textContent = String(value);
      } else if (key.startsWith('on') && typeof value === 'function') {
        el.addEventListener(key.slice(2).toLowerCase(), value);
      } else {
        el.setAttribute(key, String(value));
      }
    }
  } else if (props !== null && props !== undefined) {
    children.unshift(props);
  }
  for (const child of children.flat(Infinity)) {
    if (child === null || child === undefined || child === false) continue;
    el.append(child instanceof Node ? child : document.createTextNode(String(child)));
  }
  return el;
}

/** Replace a container's content with SafeHTML or a Node. */
export function mount(container, content) {
  if (!container) return container;
  if (content instanceof SafeHTML) {
    container.innerHTML = content.value;
  } else if (content instanceof Node) {
    container.replaceChildren(content);
  } else if (content === null || content === undefined) {
    container.replaceChildren();
  } else {
    container.textContent = String(content);
  }
  return container;
}

export function setText(target, text) {
  const el = typeof target === 'string' ? document.getElementById(target) : target;
  if (el) el.textContent = text === null || text === undefined ? '' : String(text);
}

export function setHTML(target, content) {
  const el = typeof target === 'string' ? document.getElementById(target) : target;
  if (el) el.innerHTML = content instanceof SafeHTML ? content.value : String(content ?? '');
}

export function setHidden(target, hidden) {
  const el = typeof target === 'string' ? document.getElementById(target) : target;
  if (el) el.hidden = Boolean(hidden);
}

/** Delegated event listener; returns an unsubscribe function. */
export function on(root, type, selector, handler) {
  if (!root) return () => {};
  const listener = (event) => {
    const target = event.target instanceof Element ? event.target.closest(selector) : null;
    if (target && root.contains(target)) handler(event, target);
  };
  root.addEventListener(type, listener);
  return () => root.removeEventListener(type, listener);
}

export function isAbortError(error) {
  return Boolean(error) && (error.name === 'AbortError' || error.code === 'ABORTED');
}

export function formatError(error) {
  if (!error) return '未知错误';
  if (typeof error === 'string') return error;
  return error.message || String(error);
}

let toastRoot = null;

function ensureToastRoot() {
  if (toastRoot && document.body.contains(toastRoot)) return toastRoot;
  toastRoot = document.getElementById('toast-root');
  if (!toastRoot) {
    toastRoot = document.createElement('div');
    toastRoot.id = 'toast-root';
    toastRoot.className = 'toast-root';
    toastRoot.setAttribute('aria-live', 'polite');
    document.body.append(toastRoot);
  }
  return toastRoot;
}

/** Show a transient toast. Returns a dismiss function. */
export function showToast(message, type = 'info', timeout = 4200) {
  const root = ensureToastRoot();
  const allowed = ['info', 'success', 'warn', 'error'];
  const toast = document.createElement('div');
  toast.className = 'toast toast-' + (allowed.includes(type) ? type : 'info');
  toast.setAttribute('role', type === 'error' ? 'alert' : 'status');

  const text = document.createElement('div');
  text.className = 'toast-text';
  text.textContent = message === null || message === undefined ? '' : String(message);

  const close = document.createElement('button');
  close.type = 'button';
  close.className = 'toast-close';
  close.setAttribute('aria-label', '关闭提示');
  close.textContent = '×';

  toast.append(text, close);
  root.append(toast);
  requestAnimationFrame(() => toast.classList.add('toast-in'));

  let timer = null;
  let removed = false;
  const remove = () => {
    if (removed) return;
    removed = true;
    if (timer) clearTimeout(timer);
    timer = null;
    toast.classList.remove('toast-in');
    toast.classList.add('toast-out');
    setTimeout(() => toast.remove(), 180);
  };
  close.addEventListener('click', remove);
  if (timeout > 0) timer = setTimeout(remove, timeout);
  return remove;
}

/** Modal confirmation dialog. Resolves true only when the user confirms. */
export function confirmDialog(options = {}) {
  const title = options.title || '请确认';
  const message = options.message || '';
  const confirmText = options.confirmText || '确认';
  const cancelText = options.cancelText || '取消';
  const danger = Boolean(options.danger);

  return new Promise((resolve) => {
    const dialog = document.createElement('dialog');
    dialog.className = 'modal';
    dialog.innerHTML = String(html`
      <form method="dialog" class="modal-form" aria-labelledby="modal-title">
        <h2 class="modal-title" id="modal-title">${title}</h2>
        <p class="modal-message">${message}</p>
        <div class="modal-actions">
          <button type="button" class="btn btn-ghost" data-role="cancel">${cancelText}</button>
          <button type="button" class="btn ${danger ? 'btn-danger' : 'btn-primary'}" data-role="confirm">${confirmText}</button>
        </div>
      </form>`);

    document.body.append(dialog);
    let settled = false;
    const finish = (value) => {
      if (settled) return;
      settled = true;
      resolve(value);
      if (dialog.open) dialog.close();
      dialog.remove();
    };
    dialog.querySelector('[data-role="cancel"]').addEventListener('click', () => finish(false));
    dialog.querySelector('[data-role="confirm"]').addEventListener('click', () => finish(true));
    dialog.addEventListener('cancel', (event) => {
      event.preventDefault();
      finish(false);
    });
    if (typeof dialog.showModal === 'function') {
      dialog.showModal();
    } else {
      dialog.setAttribute('open', '');
    }
    dialog.querySelector('[data-role="cancel"]').focus();
  });
}

/** Toggle a button into a disabled busy state, restoring its label afterwards. */
export function setBusy(button, busy, busyText = '处理中…') {
  if (!button) return;
  if (busy) {
    if (button.dataset.originalLabel === undefined) button.dataset.originalLabel = button.textContent;
    button.disabled = true;
    button.classList.add('is-busy');
    button.textContent = busyText;
  } else {
    button.disabled = false;
    button.classList.remove('is-busy');
    if (button.dataset.originalLabel !== undefined) {
      button.textContent = button.dataset.originalLabel;
      delete button.dataset.originalLabel;
    }
  }
}

export function showLoading(container, text = '加载中…', detail = '') {
  mount(
    container,
    html`
      <div class="state-box" role="status">
        <div class="spinner" aria-hidden="true"></div>
        <p class="state-title">${text}</p>
        ${detail ? html`<p class="state-detail">${detail}</p>` : ''}
      </div>`,
  );
}

export function showEmpty(container, title = '暂无数据', detail = '') {
  mount(
    container,
    html`
      <div class="state-box state-empty">
        <p class="state-title">${title}</p>
        ${detail ? html`<p class="state-detail">${detail}</p>` : ''}
      </div>`,
  );
}

/** Render an error state with an optional retry button. */
export function showError(container, error, onRetry) {
  mount(
    container,
    html`
      <div class="state-box state-error" role="alert">
        <p class="state-title">加载失败</p>
        <p class="state-detail">${formatError(error)}</p>
        ${onRetry ? raw('<button type="button" class="btn btn-ghost btn-sm" data-role="retry">重试</button>') : ''}
      </div>`,
  );
  if (onRetry) {
    const button = container.querySelector('[data-role="retry"]');
    if (button) button.addEventListener('click', onRetry);
  }
}

export function readFileText(file) {
  if (file && typeof file.text === 'function') return file.text();
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ''));
    reader.onerror = () => reject(reader.error || new Error('读取文件失败'));
    reader.readAsText(file);
  });
}

export function debounce(fn, wait = 120) {
  let timer = null;
  const wrapped = (...args) => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      fn(...args);
    }, wait);
  };
  wrapped.cancel = () => {
    if (timer) clearTimeout(timer);
    timer = null;
  };
  return wrapped;
}
/** Start a browser download for a direct URL via a transient anchor. */
export function downloadUrl(url) {
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = '';
  anchor.rel = 'noopener';
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
}

export function downloadFile(name, content, mime = 'application/json') {
  const blob = new Blob([String(content ?? '')], { type: mime });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = name;
  anchor.rel = 'noopener';
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
}
