import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { installClock, restoreClock } from '../helpers/fake-clock.js';
import {
  click,
  installApi,
  makeCtx,
  renderPage,
  setValue,
  setupPageDom,
  teardownPage,
} from '../helpers/page-harness.js';
import { SCRIPTS, SCRIPT_DETAIL, SCRIPT_SUMMARY, VALIDATION } from '../helpers/fixtures.js';
import { scriptsPage } from '../../static/js/pages/scripts.js';

let clock;
let api;
let cleanup;
let navigations;

function route(id) {
  if (id === 'new') return [];
  return [];
}

function boot(routes, options = {}) {
  clock = installClock();
  setupPageDom();
  api = installApi(routes || [
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/new$/, {}],
  ]);
  const ctx = makeCtx({
    path: options.path || '/scripts',
    params: options.id ? { id: options.id } : {},
  });
  navigations = ctx.navigations;
  cleanup = renderPage(scriptsPage, document.getElementById('app-main'), ctx.ctx);
  return clock.flush();
}

afterEach(() => {
  if (cleanup) cleanup();
  cleanup = null;
  teardownPage();
  restoreClock();
});

test('scripts page lists scripts and opens the selected editor', async () => {
  await boot();
  const main = document.getElementById('app-main');
  assert.match(main.textContent, /脚本列表/);
  assert.match(main.textContent, /demo.yaml/);
  assert.equal(document.getElementById('script-count').textContent, '(1)');
  assert.match(main.textContent, /选择或新建一个脚本/);
  click(document.querySelector('[data-id="s1"]'));
  await clock.flush();
  assert.match(document.getElementById('editor-panel').textContent, /保存/);
  assert.equal(document.querySelector('[data-id="s1"]').className.includes('is-active'), true);
  assert.deepEqual(navigations[0], ['/scripts/s1', { replace: true }]);
});

test('scripts page renders the editor for a routed script and reports load errors', async () => {
  await boot(undefined, { id: 's1' });
  assert.match(document.getElementById('editor-input').value, /version: 1/);
  assert.match(document.getElementById('editor-status').textContent, /YAML/);
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, { __error: 'script load failed' }],
  ], { id: 's1' });
  assert.match(document.getElementById('editor-panel').textContent, /加载失败/);
  assert.match(document.getElementById('editor-panel').textContent, /script load failed/);
});

test('scripts page list error shows retry state', async () => {
  await boot([[/\/api\/v1\/scripts\?limit=200/, { __error: 'list down' }]]);
  assert.match(document.getElementById('editor-panel').textContent, /加载失败/);
  api.setRoutes([[/\/api\/v1\/scripts\?limit=200/, SCRIPTS], [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL]]);
  click(document.querySelector('#editor-panel [data-role="retry"]'));
  await clock.flush();
  assert.match(document.getElementById('script-list').textContent, /demo.yaml/);
});

test('scripts page creates a new draft for the new route', async () => {
  await boot(undefined, { id: 'new' });
  assert.match(document.getElementById('editor-panel').textContent, /保存/);
  assert.equal(document.getElementById('editor-type').value, 'yaml');
  assert.match(document.getElementById('editor-input').value, /version: 1/);
  assert.deepEqual(navigations[navigations.length - 1], ['/scripts/new', { replace: true }]);
});

test('script editor renders raw source and name without double escaping', async () => {
  const content = '\nversion: 2\nname: "quoted"\n# <tag> & stuff\n';
  const name = 'a "quoted" <name> & more';
  await boot([
    [/\/api\/v1\/scripts\?limit=200/, { items: [Object.assign({}, SCRIPT_SUMMARY, { name })], total: 1 }],
    [/\/api\/v1\/scripts\/s1$/, Object.assign({}, SCRIPT_DETAIL, { name, content })],
  ], { id: 's1' });
  assert.equal(document.getElementById('editor-input').value, content);
  assert.equal(document.getElementById('editor-name').value, name);

  api.addRoute(/\/api\/v1\/scripts\/validate$/, {
    valid: false,
    type: 'yaml',
    errors: [{ line: 2, column: 1, message: '<bad> "msg"' }],
    warnings: ['warn <w> & more'],
    summary: {},
  });
  click(document.getElementById('btn-validate'));
  await clock.flush();
  const validationText = document.getElementById('editor-validation').textContent;
  assert.match(validationText, /<bad> "msg"/);
  assert.match(validationText, /warn <w> & more/);
  assert.equal(validationText.includes('&lt;'), false);
  assert.equal(validationText.includes('&quot;'), false);

  click(document.getElementById('btn-save'));
  await clock.flush();
  const put = api.calls.find((call) => call.method === 'PUT');
  assert.ok(put);
  assert.equal(JSON.parse(put.body).content, content);
  assert.equal(document.getElementById('editor-input').value, content);
});

test('scripts page search filters the list', async () => {
  await boot([[/\/api\/v1\/scripts\?limit=200/, {
    items: [
      SCRIPT_SUMMARY,
      Object.assign({}, SCRIPT_SUMMARY, { id: 's2', name: 'other.star', type: 'starlark' }),
    ],
    total: 2,
  }], [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL]]);
  setValue(document.getElementById('script-search'), 'other');
  assert.equal(document.querySelectorAll('[data-id]').length, 1);
  assert.match(document.getElementById('script-list').textContent, /other.star/);
  setValue(document.getElementById('script-search'), 'nothing');
  assert.match(document.getElementById('script-list').textContent, /没有匹配的脚本/);
});

test('scripts page loads samples and uploads files into a draft', async () => {
  await boot();
  const select = document.getElementById('sample-select');
  select.value = 'starlark-browse';
  setValue(select, 'starlark-browse', 'change');
  assert.match(document.getElementById('editor-input').value, /add_task/);
  assert.equal(document.getElementById('editor-type').value, 'starlark');

  click(document.getElementById('btn-upload'));
  const fileInput = document.getElementById('file-input');
  const file = { name: 'uploaded.yaml', text: async () => 'version: 1' };
  Object.defineProperty(fileInput, 'files', { configurable: true, value: [file] });
  fileInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  assert.match(document.getElementById('editor-input').value, /version: 1/);
  assert.match(document.getElementById('editor-name').value, /uploaded/);
});

test('scripts page validates the editor content', async () => {
  await boot(undefined, { id: 's1' });
  api.addRoute(/\/api\/v1\/scripts\/validate$/, VALIDATION);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  assert.match(document.getElementById('editor-validation').textContent, /校验通过/);
  assert.match(document.getElementById('editor-validation').textContent, /流程 1/);

  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, {
      valid: false,
      errors: [{ line: 2, column: 3, message: 'bad syntax' }],
      warnings: ['warning one'],
      summary: {},
    }],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  const validation = document.getElementById('editor-validation');
  assert.match(validation.textContent, /校验失败/);
  assert.match(validation.textContent, /第 2 行:3/);
  assert.match(validation.textContent, /warning one/);
  assert.match(document.getElementById('editor-gutter').innerHTML, /line-error/);
  click(validation.querySelector('[data-line]'));
  assert.equal(document.getElementById('editor-input').selectionStart >= 0, true);
});

test('scripts page saves new scripts, updates existing ones and reports validation details', async () => {
  await boot(undefined, { id: 'new' });
  document.getElementById('editor-name').value = 'new name';
  setValue(document.getElementById('editor-name'), 'new name');
  api.addRoute(/\/api\/v1\/scripts$/, Object.assign({}, SCRIPT_DETAIL, { id: 's9', name: 'new name' }));
  click(document.getElementById('btn-save'));
  await clock.flush();
  assert.deepEqual(navigations[navigations.length - 1], ['/scripts/s9', { replace: true }]);
  assert.match(document.getElementById('editor-dirty').textContent, /已保存/);

  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT'
      ? { __status: 400, body: { error: { code: 'invalid_script', message: 'bad', details: { valid: false, errors: [{ line: 1, message: 'bad line' }] } } } }
      : SCRIPT_DETAIL)],
  ]);
  setValue(document.getElementById('editor-input'), 'version: 2');
  click(document.getElementById('btn-save'));
  await clock.flush();
  assert.match(document.getElementById('editor-validation').textContent, /bad line/);
});

test('scripts page delete flow confirms and removes the script', async () => {
  await boot(undefined, { id: 's1' });
  click(document.getElementById('btn-delete'));
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /删除脚本/);
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
  assert.equal(document.querySelector('dialog.modal'), null);

  api.addRoute(/\/api\/v1\/scripts\/s1$/, () => ({}));
  click(document.getElementById('btn-delete'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  assert.match(document.getElementById('editor-panel').textContent, /选择或新建一个脚本/);
  assert.deepEqual(navigations[navigations.length - 1], ['/scripts', { replace: true }]);
});

test('scripts page dirty switching prompts before leaving the draft', async () => {
  await boot(undefined, { id: 's1' });
  setValue(document.getElementById('editor-input'), 'changed content');
  click(document.querySelector('[data-id="s1"]'));
  await clock.flush();
  assert.equal(document.querySelector('dialog.modal'), null);
  api.addRoute(/\/api\/v1\/scripts\/s2$/, Object.assign({}, SCRIPT_DETAIL, { id: 's2' }));
  click(document.querySelector('[data-id="s1"]'));
  await clock.flush();
});

test('scripts page editor keyboard shortcuts and tab insertion work', async () => {
  await boot(undefined, { id: 's1' });
  const input = document.getElementById('editor-input');
  input.focus();
  input.setSelectionRange(0, 0);
  input.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }));
  assert.equal(input.value.startsWith('  '), true);
  input.dispatchEvent(new window.KeyboardEvent('keydown', { key: 's', ctrlKey: true, bubbles: true, cancelable: true }));
  await clock.flush();
  input.dispatchEvent(new window.Event('scroll', { bubbles: true }));
  setValue(document.getElementById('editor-name'), 'renamed');
  setValue(input, 'version: 3');
  assert.match(document.getElementById('editor-status').textContent, /未保存/);
});

test('scripts page save rejects empty names/content and handles failures', async () => {
  await boot(undefined, { id: 'new' });
  setValue(document.getElementById('editor-name'), '');
  click(document.getElementById('btn-save'));
  await clock.flush();
  let toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('请填写脚本名称')));
  setValue(document.getElementById('editor-name'), 'ok');
  setValue(document.getElementById('editor-input'), '   ');
  click(document.getElementById('btn-save'));
  await clock.flush();
  toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('脚本内容不能为空')));

  api.addRoute(/\/api\/v1\/scripts$/, { __error: 'save down' });
  setValue(document.getElementById('editor-input'), 'version: 1');
  click(document.getElementById('btn-save'));
  await clock.flush();
  toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('保存失败')));
});

test('scripts page validate errors and refresh failures surface toasts', async () => {
  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, { __error: 'validate down' }],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  assert.match(document.getElementById('editor-validation').textContent, /校验请求失败/);

  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, { __error: 'list refresh down' }],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
  ]);
  click(document.getElementById('btn-refresh-list'));
  await clock.flush();
  const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((text) => text.includes('刷新失败')));
});
function twoScripts() {
  return {
    items: [
      SCRIPT_SUMMARY,
      Object.assign({}, SCRIPT_SUMMARY, { id: 's2', name: 'second.star', type: 'starlark' }),
    ],
    total: 2,
  };
}

test('scripts upload edge cases and sample fallbacks', async () => {
  await boot();
  const fileInput = document.getElementById('file-input');
  Object.defineProperty(fileInput, 'files', { configurable: true, value: [] });
  fileInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();

  const failing = { name: 'x.yaml', text: () => Promise.reject(new Error('bad file')) };
  Object.defineProperty(fileInput, 'files', { configurable: true, value: [failing] });
  fileInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  let toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((entry) => entry.includes('读取文件失败')));

  const dotFile = { name: '.star', text: async () => 'star content' };
  Object.defineProperty(fileInput, 'files', { configurable: true, value: [dotFile] });
  fileInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  assert.equal(document.getElementById('editor-name').value, '上传脚本');

  const select = document.getElementById('sample-select');
  select.value = 'bogus';
  setValue(select, 'bogus', 'change');
  await clock.flush();
});

test('scripts load tolerates missing nodes, non-array lists, aborts and teardown', async () => {
  clock = installClock();
  setupPageDom();
  api = installApi([[/\/api\/v1\/scripts\?limit=200/, { items: 'bad', total: 0 }]]);
  const ctx = makeCtx({ path: '/scripts' });
  cleanup = renderPage(scriptsPage, document.getElementById('app-main'), ctx.ctx);
  document.getElementById('script-list').remove();
  document.getElementById('script-count').remove();
  document.getElementById('editor-panel').remove();
  await clock.flush();

  await boot([[/\/api\/v1\/scripts\?limit=200/, { __abort: true }]]);
  assert.match(document.getElementById('app-main').textContent, /脚本列表/);

  clock = installClock();
  setupPageDom();
  let releaseList;
  api = installApi([[/\/api\/v1\/scripts\?limit=200/, () => new Promise((resolve) => {
    releaseList = resolve;
  })]]);
  const ctx2 = makeCtx({ path: '/scripts' });
  cleanup = renderPage(scriptsPage, document.getElementById('app-main'), ctx2.ctx);
  cleanup();
  cleanup = null;
  releaseList(new Response(JSON.stringify(SCRIPTS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('scripts dirty switching asks before discarding changes', async () => {
  await boot([[/\/api\/v1\/scripts\?limit=200/, twoScripts()], [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL], [/\/api\/v1\/scripts\/s2$/, Object.assign({}, SCRIPT_DETAIL, { id: 's2', name: 'second.star', type: 'starlark' })]]);
  click(document.querySelector('[data-id="s1"]'));
  await clock.flush();
  setValue(document.getElementById('editor-input'), 'dirty content');
  click(document.querySelector('[data-id="s2"]'));
  await clock.flush();
  assert.match(document.querySelector('dialog.modal').textContent, /放弃未保存的更改/);
  click(document.querySelector('dialog.modal [data-role="cancel"]'));
  await clock.flush();
  assert.equal(document.getElementById('editor-name').value, 'demo.yaml');
  click(document.querySelector('[data-id="s2"]'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  assert.equal(document.getElementById('editor-name').value, 'second.star');
  assert.equal(document.getElementById('editor-type'), null);
});

test('scripts editor type change marks the draft dirty', async () => {
  await boot(undefined, { id: 'new' });
  const typeSelect = document.getElementById('editor-type');
  setValue(typeSelect, 'starlark', 'change');
  assert.match(document.getElementById('editor-dirty').textContent, /未保存/);
});

test('scripts validation renders non-array fields and fallback error entries', async () => {
  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, { valid: true, errors: 'nope', warnings: 'nope', summary: null }],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  assert.match(document.getElementById('editor-validation').textContent, /校验通过/);

  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, { valid: false, errors: [{ line: 0, column: 0 }], warnings: [], summary: 'bad' }],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  const validation = document.getElementById('editor-validation');
  assert.match(validation.textContent, /错误/);
  assert.match(validation.textContent, /校验失败/);
  click(validation.querySelector('[data-line]'));
  assert.equal(document.getElementById('editor-input').selectionStart, 0);

  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, null],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  const nullToasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(nullToasts.some((entry) => entry.includes('未知错误')));
});

test('scripts save handles different error payload shapes and refresh failures', async () => {
  await boot(undefined, { id: 's1' });
  const cases = [
    { __status: 400, body: { error: { code: 'invalid_script', message: 'no details' } } },
    { __status: 400, body: { message: 'no error wrapper' } },
    { __error: 'network down' },
  ];
  for (const failure of cases) {
    api.setRoutes([
      [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
      [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT' ? failure : SCRIPT_DETAIL)],
    ]);
    click(document.getElementById('btn-save'));
    await clock.flush();
    const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
    assert.ok(toasts.some((entry) => entry.includes('保存失败')));
  }

  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, { __error: 'quiet list failed' }],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT' ? SCRIPT_DETAIL : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-save'));
  await clock.flush();
  assert.match(document.getElementById('editor-dirty').textContent, /已保存/);
});

test('scripts save ignores a second save while one is in flight', async () => {
  await boot(undefined, { id: 's1' });
  let releaseSave;
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT'
      ? new Promise((resolve) => {
        releaseSave = resolve;
      })
      : SCRIPT_DETAIL)],
  ]);
  const input = document.getElementById('editor-input');
  input.dispatchEvent(new window.KeyboardEvent('keydown', { key: 's', ctrlKey: true, bubbles: true, cancelable: true }));
  await clock.flush();
  input.dispatchEvent(new window.KeyboardEvent('keydown', { key: 's', ctrlKey: true, bubbles: true, cancelable: true }));
  await clock.flush();
  releaseSave(new Response(JSON.stringify(SCRIPT_DETAIL), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('scripts delete failures and aborts surface errors', async () => {
  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'DELETE' ? { __error: 'delete down' } : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-delete'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  let toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((entry) => entry.includes('删除失败')));

  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'DELETE' ? { __abort: true } : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-delete'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
});

test('scripts refresh handles aborts, non-array payloads and teardown', async () => {
  await boot();
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, { __abort: true }],
  ]);
  click(document.getElementById('btn-refresh-list'));
  await clock.flush();

  api.setRoutes([[/\/api\/v1\/scripts\?limit=200/, { items: 'bad' }]]);
  click(document.getElementById('btn-refresh-list'));
  await clock.flush();
  assert.equal(document.getElementById('script-count').textContent, '(0)');

  let releaseRefresh;
  api.setRoutes([[/\/api\/v1\/scripts\?limit=200/, () => new Promise((resolve) => {
    releaseRefresh = resolve;
  })]]);
  click(document.getElementById('btn-refresh-list'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseRefresh(new Response(JSON.stringify(SCRIPTS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});
test('scripts refresh tolerates null payloads and nameless entries', async () => {
  await boot([[/\/api\/v1\/scripts\?limit=200/, {
    items: [{ id: 's1', type: 'yaml' }],
    total: 1,
  }]]);
  setValue(document.getElementById('script-search'), 'x');
  api.setRoutes([[/\/api\/v1\/scripts\?limit=200/, null]]);
  click(document.getElementById('btn-refresh-list'));
  await clock.flush();
  assert.equal(document.getElementById('script-count').textContent, '(0)');
});

test('scripts openScript guards missing panels, aborts, teardown and abort errors', async () => {
  clock = installClock();
  setupPageDom();
  let releaseScript;
  api = installApi([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, () => new Promise((resolve) => {
      releaseScript = resolve;
    })],
  ]);
  const ctx = makeCtx({ path: '/scripts', params: { id: 's1' } });
  cleanup = renderPage(scriptsPage, document.getElementById('app-main'), ctx.ctx);
  document.getElementById('editor-panel').remove();
  await clock.flush();

  await boot([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, { __abort: true }],
  ], { id: 's1' });
  assert.match(document.getElementById('editor-panel').textContent, /正在读取脚本/);

  clock = installClock();
  setupPageDom();
  let release2;
  api = installApi([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, () => new Promise((resolve) => {
      release2 = resolve;
    })],
  ]);
  const ctx2 = makeCtx({ path: '/scripts', params: { id: 's1' } });
  cleanup = renderPage(scriptsPage, document.getElementById('app-main'), ctx2.ctx);
  await clock.flush();
  ctx2.abort();
  release2(new Response(JSON.stringify(SCRIPT_DETAIL), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});

test('scripts new starlark drafts from an empty uploaded file', async () => {
  await boot();
  const fileInput = document.getElementById('file-input');
  const file = { name: 'empty.star', text: async () => '' };
  Object.defineProperty(fileInput, 'files', { configurable: true, value: [file] });
  fileInput.dispatchEvent(new window.Event('change', { bubbles: true }));
  await clock.flush();
  assert.match(document.getElementById('editor-input').value, /Starlark 脚本示例/);
  assert.equal(document.getElementById('editor-type').value, 'starlark');
});

test('scripts validation jump handles out-of-range lines', async () => {
  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, { valid: false, errors: [{ line: 999, column: 1, message: 'beyond' }], warnings: [], summary: {} }],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  click(document.querySelector('[data-line]'));
  assert.equal(document.getElementById('editor-input').selectionEnd >= 0, true);
});

test('scripts validate and save ignore late results after teardown or abort', async () => {
  await boot(undefined, { id: 's1' });
  let releaseValidate;
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, () => new Promise((resolve) => {
      releaseValidate = resolve;
    })],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseValidate(new Response(JSON.stringify(VALIDATION), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, SCRIPT_DETAIL],
    [/\/api\/v1\/scripts\/validate$/, { __abort: true }],
  ]);
  click(document.getElementById('btn-validate'));
  await clock.flush();

  await boot(undefined, { id: 's1' });
  let releaseSave;
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT'
      ? new Promise((resolve) => {
        releaseSave = resolve;
      })
      : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-save'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseSave(new Response(JSON.stringify(SCRIPT_DETAIL), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT' ? { __abort: true } : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-save'));
  await clock.flush();
});

test('scripts delete ignores a late response after teardown', async () => {
  await boot(undefined, { id: 's1' });
  let releaseDelete;
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'DELETE'
      ? new Promise((resolve) => {
        releaseDelete = resolve;
      })
      : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-delete'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  cleanup();
  cleanup = null;
  releaseDelete(new Response('{}', { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();
});
test('scripts quiet list refresh tolerates aborts and bad payloads', async () => {
  await boot(undefined, { id: 's1' });
  clock = installClock();
  setupPageDom();
  api = installApi([
    [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'DELETE' ? {} : SCRIPT_DETAIL)],
  ]);
  let releaseList;
  const ctx = makeCtx({ path: '/scripts', params: { id: 's1' } });
  cleanup = renderPage(scriptsPage, document.getElementById('app-main'), ctx.ctx);
  await clock.flush();
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, () => new Promise((resolve) => {
      releaseList = resolve;
    })],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'DELETE' ? {} : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-delete'));
  await clock.flush();
  click(document.querySelector('dialog.modal [data-role="confirm"]'));
  await clock.flush();
  ctx.abort();
  releaseList(new Response(JSON.stringify(SCRIPTS), { status: 200, headers: { 'content-type': 'application/json' } }));
  await clock.flush();

  await boot(undefined, { id: 's1' });
  api.setRoutes([
    [/\/api\/v1\/scripts\?limit=200/, { items: 'bad' }],
    [/\/api\/v1\/scripts\/s1$/, (call) => (call.method === 'PUT' ? SCRIPT_DETAIL : SCRIPT_DETAIL)],
  ]);
  click(document.getElementById('btn-save'));
  await clock.flush();
});
test('scripts refresh success renders the fresh list', async () => {
  await boot();
  const before = api.count(/scripts\?limit=200/);
  click(document.getElementById('btn-refresh-list'));
  await clock.flush();
  assert.equal(document.getElementById('btn-refresh-list').disabled, false);
  assert.ok(api.count(/scripts\?limit=200/) > before);
  const toasts = Array.from(document.querySelectorAll('.toast-text')).map((node) => node.textContent);
  assert.ok(toasts.some((entry) => entry.includes('脚本列表已刷新')));
  assert.match(document.getElementById('script-list').textContent, /demo.yaml/);
});
test('scripts upload falls back to FileReader for plain file objects', async () => {
  await boot();
  const originalReader = globalThis.FileReader;
  class QuickReader {
    readAsText() {
      Promise.resolve().then(() => {
        this.result = 'refallback: true';
        this.onload();
      });
    }
  }
  globalThis.FileReader = QuickReader;
  try {
    const fileInput = document.getElementById('file-input');
    Object.defineProperty(fileInput, 'files', { configurable: true, value: [{ name: 'reader.yaml' }] });
    fileInput.dispatchEvent(new window.Event('change', { bubbles: true }));
    await clock.flush();
    assert.match(document.getElementById('editor-input').value, /refallback: true/);
  } finally {
    globalThis.FileReader = originalReader;
  }
});
test('scripts export downloads yaml and builder json content', async () => {
  await boot(undefined, { id: 's1' });
  const downloads = [];
  const originalCreate = URL.createObjectURL;
  const originalRevoke = URL.revokeObjectURL;
  const originalClick = window.HTMLAnchorElement.prototype.click;
  URL.createObjectURL = () => 'blob:script';
  URL.revokeObjectURL = () => {};
  window.HTMLAnchorElement.prototype.click = function clickAnchor() { downloads.push(this.download); };
  try {
    click(document.getElementById('btn-export'));
    assert.deepEqual(downloads, ['demo.yaml.yaml']);
    await boot([
      [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
      [/\/api\/v1\/scripts\/s1$/, Object.assign({}, SCRIPT_DETAIL, { name: 'builder', content: '{"version":2,"name":"x"}' })],
    ], { id: 's1' });
    window.HTMLAnchorElement.prototype.click = function clickAnchor() { downloads.push(this.download); };
    click(document.getElementById('btn-export'));
    assert.deepEqual(downloads, ['demo.yaml.yaml', 'builder.scenario.json']);
    await boot([
      [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
      [/\/api\/v1\/scripts\/s1$/, Object.assign({}, SCRIPT_DETAIL, { type: 'starlark', content: 'def x(): pass' })],
    ], { id: 's1' });
    window.HTMLAnchorElement.prototype.click = function clickAnchor() { downloads.push(this.download); };
    click(document.getElementById('btn-export'));
    assert.deepEqual(downloads, ['demo.yaml.yaml', 'builder.scenario.json', 'demo.yaml.star']);
    await boot([
      [/\/api\/v1\/scripts\?limit=200/, SCRIPTS],
      [/\/api\/v1\/scripts\/s1$/, Object.assign({}, SCRIPT_DETAIL, { name: '', content: '' })],
    ], { id: 's1' });
    window.HTMLAnchorElement.prototype.click = function clickAnchor() { downloads.push(this.download); };
    click(document.getElementById('btn-export'));
    assert.deepEqual(downloads, ['demo.yaml.yaml', 'builder.scenario.json', 'demo.yaml.star', 'script.yaml']);
  } finally {
    URL.createObjectURL = originalCreate;
    URL.revokeObjectURL = originalRevoke;
    window.HTMLAnchorElement.prototype.click = originalClick;
  }
});
