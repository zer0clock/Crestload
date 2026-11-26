// #/scripts and #/scripts/{id} — script library plus line-numbered editor with
// server-side validation errors mapped to source lines.

import { api, ApiError } from '../api.js';
import {
  confirmDialog,
  downloadFile,
  escapeHTML,
  html,
  mount,
  qs,
  readFileText,
  setBusy,
  showEmpty,
  showError,
  showLoading,
  showToast,
} from '../dom.js';
import {
  fmtBytes,
  fmtDateTime,
  fmtInt,
  fmtRelative,
  fmtScriptType,
  fmtShortHash,
} from '../format.js';
import { icon } from '../icons.js';
import { SCRIPT_SAMPLES } from '../samples.js';
import { typeBadge } from '../views.js';

const UPLOAD_ACCEPT = '.yaml,.yml,.star,.starlark,.json,.scenario.json';

export function scriptsPage(container, ctx) {
  const signal = ctx.signal;
  const routeId = ctx.params && ctx.params.id ? ctx.params.id : '';
  let destroyed = false;
  let scripts = [];
  let search = '';
  let selectedId = '';
  let draft = null; // { name, type, content }
  let savedScript = null;
  let dirty = false;
  let validation = null;
  let validationError = '';
  let saving = false;
  let editorEls = null;

  mount(
    container,
    html`
      <div class="page page-scripts">
        <div class="page-head">
          <div>
            <h1>脚本</h1>
            <p class="page-sub">YAML 声明式场景或 Starlark 脚本。保存与校验都调用服务端编译器，错误会定位到行号。</p>
          </div>
          <div class="page-head-actions">
            <button type="button" class="btn btn-primary" id="btn-new">${icon('plus', 16)} 新建脚本</button>
            <button type="button" class="btn btn-ghost" id="btn-upload">${icon('upload', 16)} 上传文件</button>
            <input type="file" id="file-input" accept="${UPLOAD_ACCEPT}" hidden>
            <select id="sample-select" aria-label="载入示例">
              <option value="">载入示例…</option>
              ${SCRIPT_SAMPLES.map((sample) => html`<option value="${sample.id}">${sample.name}</option>`)}
            </select>
          </div>
        </div>
        <div class="scripts-layout">
          <aside class="scripts-list-panel">
            <div class="scripts-list-head">
              <h2>脚本列表 <span class="muted" id="script-count"></span></h2>
              <button type="button" class="icon-btn" id="btn-refresh-list" aria-label="刷新脚本列表" title="刷新">${icon('refresh', 16)}</button>
            </div>
            <input type="search" id="script-search" placeholder="搜索脚本名称…" autocomplete="off">
            <ul class="script-list" id="script-list"></ul>
          </aside>
          <section class="editor-panel" id="editor-panel"></section>
        </div>
      </div>`,
  );

  bindPageControls();
  loadScripts();

  async function loadScripts() {
    try {
      const payload = await api.scripts({ limit: 200 }, { signal });
      if (destroyed || signal.aborted) return;
      scripts = payload && Array.isArray(payload.items) ? payload.items : [];
      renderScriptList();
      if (routeId && routeId !== 'new') {
        await openScript(routeId);
      } else if (routeId === 'new') {
        startNewDraft('');
      } else {
        renderEditor();
      }
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(qs('#editor-panel', container), error, loadScripts);
    }
  }

  function bindPageControls() {
    const newButton = qs('#btn-new', container);
    if (newButton) newButton.addEventListener('click', () => startNewDraft(''));
    const uploadButton = qs('#btn-upload', container);
    const fileInput = qs('#file-input', container);
    if (uploadButton && fileInput) {
      uploadButton.addEventListener('click', () => fileInput.click());
      fileInput.addEventListener('change', async () => {
        const file = fileInput.files && fileInput.files[0];
        fileInput.value = '';
        if (!file) return;
        try {
          const content = await readFileText(file);
          const name = file.name.replace(/\.[^.]+$/, '') || '上传脚本';
          const type = /\.(star|starlark)$/i.test(file.name) ? 'starlark' : 'yaml';
          startNewDraft(name, content, type);
          showToast('已载入文件内容，保存后才会写入服务端', 'info');
        } catch (error) {
          showToast('读取文件失败：' + error.message, 'error');
        }
      });
    }
    const sampleSelect = qs('#sample-select', container);
    if (sampleSelect) {
      sampleSelect.addEventListener('change', () => {
        const sample = SCRIPT_SAMPLES.find((item) => item.id === sampleSelect.value);
        sampleSelect.value = '';
        if (!sample) return;
        startNewDraft(sample.name, sample.content, sample.type);
        showToast('已载入示例，保存后才会写入服务端', 'info');
      });
    }
    const searchInput = qs('#script-search', container);
    if (searchInput) {
      searchInput.addEventListener('input', () => {
        search = searchInput.value.trim().toLowerCase();
        renderScriptList();
      });
    }
    const refreshButton = qs('#btn-refresh-list', container);
    if (refreshButton) {
      refreshButton.addEventListener('click', async () => {
        setBusy(refreshButton, true);
        try {
          const payload = await api.scripts({ limit: 200 }, { signal });
          if (destroyed) return;
          scripts = payload && Array.isArray(payload.items) ? payload.items : [];
          renderScriptList();
          showToast('脚本列表已刷新', 'success');
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          showToast('刷新失败：' + error.message, 'error');
        } finally {
          setBusy(refreshButton, false);
        }
      });
    }
  }

  function renderScriptList() {
    const listNode = qs('#script-list', container);
    const countNode = qs('#script-count', container);
    if (!listNode) return;
    const filtered = search
      ? scripts.filter((item) => String(item.name || '').toLowerCase().includes(search))
      : scripts;
    if (countNode) countNode.textContent = '(' + fmtInt(scripts.length) + ')';
    if (filtered.length === 0) {
      listNode.innerHTML = String(
        html`<li class="empty-inline">${scripts.length === 0 ? '还没有脚本，点击「新建脚本」或载入示例。' : '没有匹配的脚本'}</li>`,
      );
      return;
    }
    listNode.innerHTML = String(
      html`${filtered.map(
        (item) => html`
          <li>
            <button type="button" class="script-item ${item.id === selectedId ? 'is-active' : ''}" data-id="${item.id}">
              <span class="script-item-top">
                <span class="script-item-name">${item.name}</span>
                ${typeBadge(item.type)}
              </span>
              <span class="script-item-meta">
                <span>${fmtBytes(item.size)}</span>
                <span>${fmtRelative(item.updated_at)}</span>
                <span class="mono">${fmtShortHash(item.hash, 8)}</span>
              </span>
            </button>
          </li>`,
      )}`,
    );
    listNode.querySelectorAll('[data-id]').forEach((button) => {
      button.addEventListener('click', () => selectScript(button.getAttribute('data-id')));
    });
  }

  async function selectScript(id) {
    if (!id || id === selectedId) return;
    if (dirty) {
      const ok = await confirmDialog({
        title: '放弃未保存的更改？',
        message: '当前编辑器有未保存内容，切换脚本会丢失这些更改。',
        confirmText: '放弃并切换',
        danger: true,
      });
      if (!ok) return;
    }
    await openScript(id);
  }

  async function openScript(id) {
    const panel = qs('#editor-panel', container);
    if (!panel) return;
    if (id !== selectedId) showLoading(panel, '正在读取脚本…');
    try {
      const script = await api.script(id, { signal });
      if (destroyed || signal.aborted) return;
      selectedId = script.id;
      savedScript = script;
      draft = { name: script.name, type: script.type, content: script.content };
      dirty = false;
      validation = null;
      validationError = '';
      renderScriptList();
      renderEditor();
      if (ctx.navigate && routeId !== id) ctx.navigate('/scripts/' + encodeURIComponent(id), { replace: true });
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(panel, error, () => openScript(id));
    }
  }

  function startNewDraft(name, content = '', type = 'yaml') {
    selectedId = '';
    savedScript = null;
    draft = {
      name: name || '',
      type,
      content:
        content ||
        (type === 'starlark'
          ? '# Starlark 脚本示例\ndef default(ctx):\n    http.get(ctx, "/", name="GET /", expect_status=[200])\n'
          : 'version: 1\nname: new-scenario\nflows:\n  - name: default\n    steps:\n      - request:\n          name: GET /\n          method: GET\n          path: /\n          expect: {status: 200}\n'),
    };
    dirty = true;
    validation = null;
    validationError = '';
    renderScriptList();
    renderEditor();
    if (ctx.navigate) ctx.navigate('/scripts/new', { replace: true });
  }

  function renderEditor() {
    const panel = qs('#editor-panel', container);
    if (!panel) return;
    if (!draft) {
      showEmpty(panel, '选择或新建一个脚本', '左侧列表中选择脚本进行编辑；也可以上传 .yaml / .star 文件或载入内置示例。');
      return;
    }
    const isNew = !savedScript;
    panel.innerHTML = String(
      html`
        <div class="editor-head">
          <input type="text" class="editor-title-input" id="editor-name" maxlength="120" placeholder="脚本名称" value="${escapeHTML(draft.name)}" aria-label="脚本名称">
          ${isNew
            ? html`<select id="editor-type" aria-label="脚本类型">
                <option value="yaml" ${draft.type === 'yaml' ? 'selected' : ''}>YAML 场景</option>
                <option value="starlark" ${draft.type === 'starlark' ? 'selected' : ''}>Starlark 脚本</option>
              </select>`
            : typeBadge(draft.type)}
          <span class="badge ${dirty ? 'badge-warn' : 'badge-muted'}" id="editor-dirty">${dirty ? '未保存' : '已保存'}</span>
        </div>
        <div class="editor-toolbar">
          <button type="button" class="btn btn-primary btn-sm" id="btn-save">${icon('save', 15)} 保存</button>
          <button type="button" class="btn btn-ghost btn-sm" id="btn-validate">${icon('checkCircle', 15)} 校验</button>
          <button type="button" class="btn btn-ghost btn-sm" id="btn-export">${icon('download', 15)} 导出</button>
          <span class="spacer"></span>
          ${!isNew ? html`<button type="button" class="btn btn-danger-ghost btn-sm" id="btn-delete">${icon('trash', 15)} 删除</button>` : ''}
        </div>
        <div class="editor-wrap">
          <div class="editor-gutter" id="editor-gutter" aria-hidden="true"></div>
          <textarea class="editor-input" id="editor-input" spellcheck="false" wrap="off" aria-label="脚本内容">${escapeHTML(draft.content)}</textarea>
        </div>
        <div class="editor-status" id="editor-status"></div>
        <div id="editor-validation"></div>`,
    );
    editorEls = {
      name: qs('#editor-name', container),
      type: qs('#editor-type', container),
      dirty: qs('#editor-dirty', container),
      gutter: qs('#editor-gutter', container),
      input: qs('#editor-input', container),
      status: qs('#editor-status', container),
      validationBox: qs('#editor-validation', container),
    };
    bindEditor();
    refreshGutter();
    renderStatus();
    renderValidation();
  }

  function bindEditor() {
    const input = editorEls.input;
    input.addEventListener('input', () => {
      draft.content = input.value;
      markDirty();
      refreshGutter();
      renderStatus();
    });
    input.addEventListener('scroll', () => {
      if (editorEls.gutter) editorEls.gutter.scrollTop = input.scrollTop;
    });
    input.addEventListener('keydown', (event) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
        event.preventDefault();
        save();
        return;
      }
      if (event.key === 'Tab') {
        event.preventDefault();
        const start = input.selectionStart;
        const end = input.selectionEnd;
        input.setRangeText('  ', start, end, 'end');
        input.dispatchEvent(new Event('input'));
      }
    });
    if (editorEls.name) {
      editorEls.name.addEventListener('input', () => {
        draft.name = editorEls.name.value;
        markDirty();
        renderStatus();
      });
    }
    if (editorEls.type) {
      editorEls.type.addEventListener('change', () => {
        draft.type = editorEls.type.value;
        markDirty();
      });
    }
    const saveButton = qs('#btn-save', container);
    if (saveButton) saveButton.addEventListener('click', save);
    const validateButton = qs('#btn-validate', container);
    if (validateButton) validateButton.addEventListener('click', validate);
    const exportButton = qs('#btn-export', container);
    if (exportButton) exportButton.addEventListener('click', exportDraft);
    const deleteButton = qs('#btn-delete', container);
    if (deleteButton) deleteButton.addEventListener('click', remove);
  }

  function markDirty() {
    dirty = true;
    if (editorEls && editorEls.dirty) {
      editorEls.dirty.textContent = '未保存';
      editorEls.dirty.className = 'badge badge-warn';
    }
  }

  function refreshGutter() {
    const lines = editorEls.input.value.split('\n').length;
    const errorLines = new Set();
    if (validation && Array.isArray(validation.errors)) {
      for (const error of validation.errors) {
        if (Number.isFinite(error.line) && error.line > 0) errorLines.add(error.line);
      }
    }
    const parts = [];
    for (let i = 1; i <= lines; i += 1) {
      parts.push('<div class="' + (errorLines.has(i) ? 'line-error' : '') + '">' + i + '</div>');
    }
    editorEls.gutter.innerHTML = parts.join('');
    editorEls.gutter.scrollTop = editorEls.input.scrollTop;
  }

  function renderStatus() {
    const bytes = new Blob([draft.content]).size;
    const items = [
      html`<span class="badge badge-${draft.type === 'starlark' ? 'info' : 'muted'}">${fmtScriptType(draft.type)}</span>`,
      html`<span>${fmtBytes(bytes)}</span>`,
      html`<span>${draft.content.split('\n').length} 行</span>`,
    ];
    if (savedScript) {
      items.push(html`<span>更新于 ${fmtDateTime(savedScript.updated_at)}</span>`);
      items.push(html`<span class="mono">${fmtShortHash(savedScript.hash, 10)}</span>`);
    }
    if (dirty) items.push(html`<span class="badge badge-warn">未保存更改</span>`);
    items.push(html`<span class="editor-hint">Ctrl/⌘ + S 保存 · Tab 插入缩进</span>`);
    editorEls.status.innerHTML = String(html`${items}`);
  }

  function renderValidation() {
    if (validationError) {
      editorEls.validationBox.innerHTML = String(
        html`<div class="editor-errors"><div class="editor-error-item">${escapeHTML(validationError)}</div></div>`,
      );
      return;
    }
    if (!validation) {
      editorEls.validationBox.innerHTML = '';
      return;
    }
    const errors = Array.isArray(validation.errors) ? validation.errors : [];
    const warnings = Array.isArray(validation.warnings) ? validation.warnings : [];
    const summary = validation.summary || {};
    const summaryItems = [
      ['flows', '流程'],
      ['tasks', '任务'],
      ['requests', '请求'],
      ['transactions', '事务'],
    ]
      .filter(([key]) => Number.isFinite(Number(summary[key])) && Number(summary[key]) > 0)
      .map(([key, label]) => html`<span class="badge badge-muted">${label} ${fmtInt(summary[key])}</span>`);
    let body = html`
      <div class="validation-summary">
        <span class="badge badge-${validation.valid ? 'ok' : 'danger'}">${validation.valid ? '校验通过' : '校验失败'}</span>
        ${summaryItems}
      </div>`;
    if (errors.length > 0) {
      body = html`
        ${body}
        <div class="editor-errors" role="alert">
          ${errors.map(
            (error) => html`
              <button type="button" class="editor-error-item" data-line="${error.line || 0}" data-column="${error.column || 0}">
                <span class="editor-error-line">${error.line ? '第 ' + error.line + ' 行' + (error.column ? ':' + error.column : '') : '错误'}</span>
                <span>${escapeHTML(error.message || '校验失败')}</span>
              </button>`,
          )}
        </div>`;
    }
    if (warnings.length > 0) {
      body = html`
        ${body}
        <ul class="note-list">${warnings.map((warning) => html`<li>${escapeHTML(warning)}</li>`)}</ul>`;
    }
    editorEls.validationBox.innerHTML = String(body);
    editorEls.validationBox.querySelectorAll('[data-line]').forEach((button) => {
      button.addEventListener('click', () => jumpToLine(Number(button.getAttribute('data-line')) || 1));
    });
    refreshGutter();
  }

  function jumpToLine(line) {
    const input = editorEls.input;
    const lines = input.value.split('\n');
    let offset = 0;
    for (let i = 0; i < Math.min(line - 1, lines.length); i += 1) offset += lines[i].length + 1;
    input.focus();
    input.setSelectionRange(offset, offset + (lines[line - 1] ? lines[line - 1].length : 0));
    const lineHeight = 20;
    input.scrollTop = Math.max(0, (line - 3) * lineHeight);
    if (editorEls.gutter) editorEls.gutter.scrollTop = input.scrollTop;
  }

  async function validate() {
    const button = qs('#btn-validate', container);
    setBusy(button, true, '校验中…');
    try {
      const result = await api.validateScript({ type: draft.type, content: draft.content }, { signal });
      if (destroyed) return;
      validation = result;
      validationError = '';
      if (result && result.valid) showToast('脚本校验通过', 'success');
      else showToast('脚本校验失败：' + ((result && result.errors && result.errors[0] && result.errors[0].message) || '未知错误'), 'warn');
      renderValidation();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      validationError = '校验请求失败：' + error.message;
      showToast(validationError, 'error');
      renderValidation();
    } finally {
      setBusy(button, false);
    }
  }

  async function save() {
    if (!draft || saving) return;
    if (!draft.name.trim()) {
      showToast('请填写脚本名称', 'warn');
      if (editorEls && editorEls.name) editorEls.name.focus();
      return;
    }
    if (!draft.content.trim()) {
      showToast('脚本内容不能为空', 'warn');
      return;
    }
    saving = true;
    const saveButton = qs('#btn-save', container);
    setBusy(saveButton, true, '保存中…');
    validationError = '';
    try {
      const payload = { name: draft.name.trim(), type: draft.type, content: draft.content };
      const script = savedScript ? await api.updateScript(savedScript.id, payload, { signal }) : await api.createScript(payload, { signal });
      if (destroyed) return;
      savedScript = script;
      selectedId = script.id;
      draft = { name: script.name, type: script.type, content: script.content };
      dirty = false;
      validation = { valid: true, type: script.type, errors: [], warnings: [], summary: {} };
      showToast('脚本已保存', 'success');
      await refreshListQuietly();
      renderEditor();
      if (ctx.navigate) ctx.navigate('/scripts/' + encodeURIComponent(script.id), { replace: true });
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      if (error instanceof ApiError && error.payload && error.payload.error && error.payload.error.details) {
        const details = error.payload.error.details;
        if (details && Array.isArray(details.errors)) {
          validation = details;
          renderValidation();
        }
      }
      showToast('保存失败：' + error.message, 'error');
    } finally {
      saving = false;
      setBusy(saveButton, false);
    }
  }

  function exportDraft() {
    let extension = '.yaml';
    if (draft.type === 'starlark') extension = '.star';
    else if (draft.content.trim().startsWith('{')) extension = '.scenario.json';
    const baseName = draft.name.trim() || 'script';
    downloadFile(baseName + extension, draft.content, 'text/plain');
    showToast('已导出脚本文件', 'success');
  }

  async function remove() {
    const ok = await confirmDialog({
      title: '删除脚本',
      message: '确定删除脚本「' + savedScript.name + '」吗？该操作不可撤销。',
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.deleteScript(savedScript.id, { signal });
      if (destroyed) return;
      showToast('脚本已删除', 'success');
      savedScript = null;
      selectedId = '';
      draft = null;
      dirty = false;
      await refreshListQuietly();
      renderScriptList();
      renderEditor();
      if (ctx.navigate) ctx.navigate('/scripts', { replace: true });
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showToast('删除失败：' + error.message, 'error');
    }
  }

  async function refreshListQuietly() {
    try {
      const payload = await api.scripts({ limit: 200 }, { signal });
      if (destroyed || signal.aborted) return;
      scripts = payload && Array.isArray(payload.items) ? payload.items : [];
      renderScriptList();
    } catch (error) {
      /* list refresh is best-effort */
    }
  }

  return () => {
    destroyed = true;
  };
}