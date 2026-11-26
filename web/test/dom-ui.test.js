import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setupDom, teardownDom } from './helpers/env.js';
import {
  confirmDialog,
  downloadFile,
  readFileText,
  setBusy,
  showEmpty,
  showError,
  showLoading,
  showToast,
} from '../static/js/dom.js';

beforeEach(() => {
  setupDom();
});

afterEach(() => {
  teardownDom();
});

function recentToast() {
  const root = document.getElementById('toast-root');
  const toasts = root.querySelectorAll('.toast');
  return toasts[toasts.length - 1];
}

test('showToast creates a live region when missing and renders roles/text', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  setupDom({ html: '<!doctype html><html><body></body></html>' });
  const remove = showToast('<b>oops</b>', 'error');
  const root = document.getElementById('toast-root');
  assert.ok(root);
  assert.equal(root.getAttribute('aria-live'), 'polite');
  const toast = recentToast();
  assert.equal(toast.className, 'toast toast-error');
  assert.equal(toast.getAttribute('role'), 'alert');
  assert.equal(toast.querySelector('.toast-text').textContent, '<b>oops</b>');
  const close = toast.querySelector('.toast-close');
  assert.equal(close.getAttribute('aria-label'), '关闭提示');
  t.mock.timers.tick(0);
  assert.equal(toast.classList.contains('toast-in'), true);
  remove();
  remove();
  assert.equal(toast.classList.contains('toast-out'), true);
  t.mock.timers.tick(180);
  assert.equal(document.querySelectorAll('.toast').length, 0);
  t.mock.timers.reset();
});

test('showToast reuses an existing root, falls back to info and honours timeouts', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const root = document.getElementById('toast-root');
  showToast(null, 'bogus', 0);
  assert.equal(document.querySelectorAll('#toast-root').length, 1);
  assert.equal(root.querySelectorAll('.toast').length, 1);
  const toast = recentToast();
  assert.equal(toast.className, 'toast toast-info');
  assert.equal(toast.getAttribute('role'), 'status');
  assert.equal(toast.querySelector('.toast-text').textContent, '');
  t.mock.timers.tick(5000);
  assert.equal(root.querySelectorAll('.toast').length, 1);

  showToast('saved', 'success', 100);
  t.mock.timers.tick(99);
  assert.equal(root.querySelectorAll('.toast').length, 2);
  t.mock.timers.tick(1);
  t.mock.timers.tick(180);
  assert.equal(root.querySelectorAll('.toast').length, 1);

  showToast('manual', 'warn', 5000);
  const manual = recentToast();
  manual.querySelector('.toast-close').click();
  t.mock.timers.tick(180);
  assert.equal(root.querySelectorAll('.toast').length, 1);
  assert.equal(manual.isConnected, false);
  t.mock.timers.reset();
});

test('confirmDialog falls back to the open attribute and resolves on actions', async () => {
  window.HTMLDialogElement.prototype.close = function close() {
    this.removeAttribute('open');
  };
  const originalConsoleError = console.error;
  console.error = () => {};
  try {
    const pending = confirmDialog({ title: '<T>', message: '<M>', confirmText: '确定', cancelText: '取消', danger: true });
    const dialog = document.querySelector('dialog.modal');
    assert.equal(dialog.hasAttribute('open'), true);
    assert.match(dialog.innerHTML, /&lt;T&gt;/);
    assert.match(dialog.innerHTML, /&lt;M&gt;/);
    assert.match(dialog.innerHTML, /btn-danger/);
    assert.equal(document.activeElement.getAttribute('data-role'), 'cancel');
    dialog.querySelector('[data-role="confirm"]').click();
    dialog.querySelector('[data-role="cancel"]').click();
    assert.equal(await pending, true);
    assert.equal(document.querySelector('dialog.modal'), null);
  } finally {
    console.error = originalConsoleError;
    delete window.HTMLDialogElement.prototype.close;
  }
});

test('confirmDialog resolves false on cancel clicks and Escape', async () => {
  window.HTMLDialogElement.prototype.close = function close() {
    this.removeAttribute('open');
  };
  const first = confirmDialog();
  const dialog = document.querySelector('dialog.modal');
  assert.match(dialog.textContent, /请确认/);
  dialog.querySelector('[data-role="cancel"]').click();
  assert.equal(await first, false);

  const second = confirmDialog({ title: 'x' });
  const secondDialog = document.querySelector('dialog.modal');
  const cancelEvent = new window.Event('cancel', { cancelable: true });
  secondDialog.dispatchEvent(cancelEvent);
  assert.equal(cancelEvent.defaultPrevented, true);
  assert.equal(await second, false);
  assert.equal(document.querySelector('dialog.modal'), null);
  delete window.HTMLDialogElement.prototype.close;
});

test('confirmDialog uses showModal/close when the platform supports it', async () => {
  const calls = [];
  window.HTMLDialogElement.prototype.showModal = function showModal() {
    calls.push('showModal');
    this.setAttribute('open', '');
  };
  window.HTMLDialogElement.prototype.close = function close() {
    calls.push('close');
    this.removeAttribute('open');
  };
  try {
    const pending = confirmDialog({ title: 'native' });
    const dialog = document.querySelector('dialog.modal');
    assert.deepEqual(calls, ['showModal']);
    assert.equal(dialog.hasAttribute('open'), true);
    dialog.querySelector('[data-role="confirm"]').click();
    assert.equal(await pending, true);
    assert.deepEqual(calls, ['showModal', 'close']);
  } finally {
    delete window.HTMLDialogElement.prototype.showModal;
    delete window.HTMLDialogElement.prototype.close;
  }
});

test('setBusy toggles disabled/busy state and restores the original label', () => {
  setBusy(null, true);
  const button = document.createElement('button');
  button.textContent = '保存';
  setBusy(button, true, '保存中…');
  assert.equal(button.disabled, true);
  assert.equal(button.classList.contains('is-busy'), true);
  assert.equal(button.textContent, '保存中…');
  assert.equal(button.dataset.originalLabel, '保存');
  setBusy(button, true);
  assert.equal(button.dataset.originalLabel, '保存');
  assert.equal(button.textContent, '处理中…');
  setBusy(button, false);
  assert.equal(button.disabled, false);
  assert.equal(button.classList.contains('is-busy'), false);
  assert.equal(button.textContent, '保存');
  assert.equal('originalLabel' in button.dataset, false);
  setBusy(button, false);
  assert.equal(button.disabled, false);
});

test('loading/empty/error states render markup, details and retry handlers', () => {
  const container = document.createElement('div');
  showLoading(container, '加载中', '细节');
  assert.match(container.innerHTML, /spinner/);
  assert.match(container.textContent, /加载中/);
  assert.match(container.textContent, /细节/);
  showLoading(container);
  assert.match(container.textContent, /加载中…/);
  assert.doesNotMatch(container.innerHTML, /state-detail/);

  showEmpty(container, '空空', '说明');
  assert.match(container.textContent, /空空/);
  assert.match(container.textContent, /说明/);
  showEmpty(container);
  assert.match(container.textContent, /暂无数据/);
  assert.doesNotMatch(container.innerHTML, /state-detail/);

  showError(container, '断开');
  assert.match(container.textContent, /加载失败/);
  assert.match(container.textContent, /断开/);
  assert.equal(container.querySelector('[data-role="retry"]'), null);

  const retried = [];
  showError(container, new Error('<broken>'), () => retried.push('retry'));
  assert.match(container.textContent, /<broken>/);
  assert.match(container.innerHTML, /&lt;broken&gt;/);
  container.querySelector('[data-role="retry"]').click();
  assert.deepEqual(retried, ['retry']);
});

test('readFileText prefers File.text() and falls back to FileReader', async () => {
  const fake = {
    text: async () => 'file text',
  };
  assert.equal(await readFileText(fake), 'file text');
  const file = new window.File(['hello world'], 'demo.yaml', { type: 'text/yaml' });
  assert.equal(await readFileText(file), 'hello world');
});

test('readFileText rejects when FileReader fails', async () => {
  const original = globalThis.FileReader;
  class FailingReader {
    readAsText() {
      this.error = new Error('read failed');
      this.onerror();
    }
  }
  globalThis.FileReader = FailingReader;
  try {
    await assert.rejects(readFileText({ name: 'x.yaml' }), /read failed/);
    class SilentReader {
      readAsText() {
        this.onerror();
      }
    }
    globalThis.FileReader = SilentReader;
    await assert.rejects(readFileText({ name: 'x.yaml' }), /读取文件失败/);
    class EmptyReader {
      readAsText() {
        this.result = null;
        this.onload();
      }
    }
    globalThis.FileReader = EmptyReader;
    assert.equal(await readFileText({ name: 'x.yaml' }), '');
  } finally {
    globalThis.FileReader = original;
  }
});
test('downloadFile creates a blob link and tolerates missing revokeObjectURL', async () => {
  const originalCreate = URL.createObjectURL;
  const originalRevoke = URL.revokeObjectURL;
  const originalClick = window.HTMLAnchorElement.prototype.click;
  const downloads = [];
  URL.createObjectURL = () => 'blob:download';
  URL.revokeObjectURL = () => {};
  window.HTMLAnchorElement.prototype.click = function clickAnchor() { downloads.push(this.download); };
  try {
    downloadFile('a.txt', 'hello', 'text/plain');
    assert.deepEqual(downloads, ['a.txt']);
    URL.revokeObjectURL = undefined;
    downloadFile('b.txt', 'world');
    downloadFile('c.txt', null);
    assert.deepEqual(downloads, ['a.txt', 'b.txt', 'c.txt']);
    await new Promise((resolve) => setTimeout(resolve, 5));
  } finally {
    URL.createObjectURL = originalCreate;
    URL.revokeObjectURL = originalRevoke;
    window.HTMLAnchorElement.prototype.click = originalClick;
  }
});
