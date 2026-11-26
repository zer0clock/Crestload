// #/scripts - script management: list, create/edit with a line-numbered
// textarea, upload, server-side validation with line numbers and delete.

import { api, ApiError } from '../api.js';
import {
  confirmDialog,
  html,
  mount,
  on,
  qs,
  readFileText,
  setBusy,
  showError,
  showLoading,
  showToast,
} from '../dom.js';
import {
  escapeHTML,
  fmtBytes,
  fmtDateTime,
  fmtScriptType,
  fmtText,
  healthTone,
} from '../format.js';
import { renderScriptsTable, typeBadge } from '../views.js';
import { SCRIPT_SAMPLES, findSample } from '../samples.js';

const EDITOR_LINE_HEIGHT = 20;

function renderSampleCards(samples, action) {
  return html`
    <div class="example-grid">
      ${samples.map(
        (sample) => html`
          <article class="example-card">
            <header class="example-card-head">
              <h3>${sample.name}</h3>
              ${typeBadge(sample.type)}
            </header>
            <p class="example-desc">${sample.description}</p>
            <details class="example-preview">
              <summary>预览模板</summary>
              <pre class="code-block">${sample.content}</pre>
            </details>
            <div class="example-actions">
              ${
                action === 'editor'
                  ? html`<button type="button" class="btn btn-ghost btn-sm" data-action="load-sample" data-sample="${sample.id}">载入编辑器</button>`
                  : html`<a class="btn btn-ghost btn-sm" href="#/scripts/new?sample=${encodeURIComponent(sample.id)}">载入并新建</a>`
              }
            </div>
          </article>`,
      )}
    </div>`;
}

function scriptsListPage(container, ctx) {
  const signal = ctx.signal;
  let destroyed = false;

  mount(
    container,
    html`
      <div class="page scripts-page">
        <div class="page-head">
          <div>
            <h1>脚本管理</h1>
            <p class="page-sub">YAML 场景与 Starlark 脚本统一保存在服务端，每次运行会记录脚本快照与哈希。</p>
          </div>
          <div class="page-head-actions">
            <button type="button" class="btn btn-ghost" data-action="refresh-scripts">刷新</button>
            <a class="btn btn-primary" href="#/scripts/new">新建脚本</a>
          </div>
        </div>
        <div id="list-banner"></div>
        <section class="card">
          <header class="card-head">
            <h2>脚本列表</h2>
            <span class="card-head-hint" id="script-count"></span>
          </header>
          <div id="scripts-table"><div class="state-box"><div class="spinner" aria-hidden="true"></div><p class="state-title">加载脚本…</p></div></div>
        </section>
        <section class="card">
          <header class="card-head">
            <h2>内置示例</h2>
            <span class="card-head-hint">载入编辑器后保存即成为脚本</span>
          </header>
          ${renderSampleCards(SCRIPT_SAMPLES, 'list')}
        </section>
      </div>`,
  );

  const tableHost = qs('#scripts-table', container);
  const countHost = qs('#script-count', container);
  const bannerHost = qs('#list-banner', container);

  async function load() {
    if (destroyed) return;
    showLoading(tableHost, '加载脚本…');
    try {
      const payload = await api.scripts({ limit: 200 }, { signal });
      if (destroyed || signal.aborted) return;
      const items = payload && Array.isArray(payload.items) ? payload.items : [];
      mount(tableHost, renderScriptsTable(items));
      const total = payload && typeof payload.total === 'number' ? payload.total : items.length;
      if (countHost) {
        countHost.textContent =
          '共 ' + total + ' 个脚本' + (total > items.length ? '（当前显示 ' + items.length + ' 个）' : '');
      }
      if (bannerHost) bannerHost.innerHTML = '';
    } catch (error) {
      if (destroyed || (error && error.name === 'AbortError')) return;
      showError(tableHost, error, load);
    }
  }

  async function deleteScript(target) {
    const id = target.getAttribute('data-id') || '';
    const name = target.getAttribute('data-name') || id;
    if (!id) return;
    const ok = await confirmDialog({
      title: '删除脚本',
      message: '确定删除脚本「' + name + '」吗？该操作不可撤销，但不会影响历史运行记录。',
      confirmText: '删除',
      danger: true,
    });
    if (!ok || destroyed) return;
    target.disabled = true;
    try {
      await api.deleteScript(id, { signal });
      showToast('已删除脚本「' + name + '」', 'success');
      await load();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      target.disabled = false;
      showToast('删除失败：' + (error.message || '未知错误'), 'error');
    }
  }

  on(container, 'click', '[data-action="refresh-scripts"]', () => {
    load();
  });
  on(container, 'click', '[data-action="delete-script"]', (event, target) => {
    deleteScript(target);
  });

  load();

  return () => {
    destroyed = true;
  };
}

function scriptEditorPage(container, ctx, scriptId) {
  const signal = ctx.signal;
  let destroyed = false;
  const state = {
    id: scriptId || '',
    name: '',
    type: 'yaml',
    content: '',
    original: { name: '', type: 'yaml', content: '' },
    dirty: false,
  };

  showLoading(container, scriptId ? '加载脚本…' : '准备编辑器…');

  async function init() {
    if (scriptId) {
      try {
        const script = await api.script(scriptId, { signal });
        if (destroyed || signal.aborted) return;
        state.id = script.id || scriptId;
        state.name = script.name || '';
        state.type = script.type === 'starlark' ? 'starlark' : 'yaml';
        state.content = script.content || '';
      } catch (error) {
        if (destroyed || (error && error.name === 'AbortError')) return;
        showError(container, error, init);
        return;
      }
    } else {
      const sampleId = ctx.query.get('sample');
      const sample = sampleId ? findSample(sampleId) : null;
      if (sample) {
        state.name = sample.name;
        state.type = sample.type;
        state.content = sample.content;
      }
    }
    state.original = { name: state.name, type: state.type, content: state.content };
    if (destroyed) return;
    render();
  }

  function render() {
    const title = state.id ? '编辑脚本' : '新建脚本';
    mount(
      container,
      html`
        <div class="page scripts-page">
          <div class="page-head">
            <div>
              <a class="back-link" href="#/scripts">← 返回脚本列表</a>
              <h1 id="editor-title">${title}</h1>
              <p class="page-sub" id="editor-sub">${
                state.id
                  ? '脚本 ID：' + state.id
                  : '保存后会生成脚本 ID；可先校验语法再保存。'
              }</p>
            </div>
            <div class="page-head-actions">
              <button type="button" class="btn btn-primary" id="btn-save">保存</button>
              <button type="button" class="btn btn-ghost" id="btn-validate">校验语法</button>
              <label class="btn btn-ghost" for="file-upload">上传文件</label>
              <input id="file-upload" type="file" accept=".yaml,.yml,.json,.star" hidden>
              <a class="btn btn-ghost" href="#/scripts" id="btn-cancel">取消</a>
              ${state.id ? html`<button type="button" class="btn btn-danger-ghost" id="btn-delete">删除</button>` : ''}
            </div>
          </div>
          <div id="editor-banner"></div>
          <div class="layout-2col">
            <section class="card">
              <header class="card-head">
                <h2>脚本内容</h2>
                <span class="card-head-hint" id="editor-meta"></span>
              </header>
              <div class="form-grid compact">
                <div class="field">
                  <label for="script-name">名称</label>
                  <input id="script-name" maxlength="128" autocomplete="off" value="${state.name}" placeholder="脚本名称">
                </div>
                <div class="field">
                  <label for="script-type">类型</label>
                  <select id="script-type">
                    <option value="yaml"${state.type === 'yaml' ? ' selected' : ''}>YAML 场景</option>
                    <option value="starlark"${state.type === 'starlark' ? ' selected' : ''}>Starlark 脚本</option>
                  </select>
                </div>
              </div>
              <div class="editor" id="editor-wrap">
                <div class="editor-gutter" id="editor-gutter" aria-hidden="true"></div>
                <textarea id="editor-input" class="editor-input" spellcheck="false" wrap="off" placeholder="在这里输入脚本内容…">${state.content}</textarea>
              </div>
              <div class="editor-footer">
                <span class="muted" id="editor-stats"></span>
                <span class="help">Ctrl/⌘ + S 保存 · Tab 插入两个空格 · 行号随内容更新</span>
              </div>
            </section>
            <aside class="side-column">
              <section class="card">
                <header class="card-head"><h2>校验结果</h2></header>
                <div id="validation-body" class="empty-inline">点击「校验语法」后显示带行号的错误。</div>
              </section>
              <section class="card">
                <header class="card-head">
                  <h2>内置示例</h2>
                  <span class="card-head-hint">载入后覆盖当前内容</span>
                </header>
                ${renderSampleCards(SCRIPT_SAMPLES, 'editor')}
              </section>
            </aside>
          </div>
        </div>`,
    );
    bind();
  }

  function bind() {
    const input = qs('#editor-input', container);
    const gutter = qs('#editor-gutter', container);
    const stats = qs('#editor-stats', container);
    const nameInput = qs('#script-name', container);
    const typeSelect = qs('#script-type', container);
    const validationBody = qs('#validation-body', container);
    const meta = qs('#editor-meta', container);
    const saveButton = qs('#btn-save', container);
    const validateButton = qs('#btn-validate', container);
    const deleteButton = qs('#btn-delete', container);
    const fileInput = qs('#file-upload', container);
    const banner = qs('#editor-banner', container);

    const beforeUnload = (event) => {
      if (!state.dirty) return;
      event.preventDefault();
      event.returnValue = '';
    };
    window.addEventListener('beforeunload', beforeUnload);

    function updateGutter() {
      const text = input.value;
      const lines = text.split('\n').length;
      gutter.textContent = '';
      const fragment = [];
      for (let i = 1; i <= lines; i += 1) fragment.push(String(i));
      gutter.textContent = fragment.join('\n');
      if (stats) stats.textContent = lines + ' 行 · ' + text.length + ' 字符';
      if (meta) {
        meta.textContent =
          '类型：' +
          fmtScriptType(typeSelect.value) +
          (state.id ? ' · ID：' + state.id : ' · 尚未保存');
      }
    }

    function updateDirty() {
      state.dirty =
        state.original.name !== nameInput.value ||
        state.original.type !== typeSelect.value ||
        state.original.content !== input.value;
    }

    function syncGutterScroll() {
      gutter.scrollTop = input.scrollTop;
    }

    function focusLine(line, column) {
      const lines = input.value.split('\n');
      const index = Math.max(0, Math.min(lines.length - 1, (Number(line) || 1) - 1));
      let offset = 0;
      for (let i = 0; i < index; i += 1) offset += lines[i].length + 1;
      const col = Math.max(0, Math.min(lines[index].length, (Number(column) || 1) - 1));
      input.focus();
      input.setSelectionRange(offset + col, offset + lines[index].length);
      const targetTop = index * EDITOR_LINE_HEIGHT - Math.floor(input.clientHeight / 2);
      input.scrollTop = Math.max(0, targetTop);
      syncGutterScroll();
    }

    function insertText(text) {
      if (typeof input.setRangeText === 'function') {
        input.setRangeText(text, input.selectionStart, input.selectionEnd, 'end');
      } else {
        const start = input.selectionStart;
        const end = input.selectionEnd;
        input.value = input.value.slice(0, start) + text + input.value.slice(end);
        input.selectionStart = input.selectionEnd = start + text.length;
      }
      updateGutter();
      updateDirty();
    }

    function renderValidation(result) {
      if (!result) {
        validationBody.innerHTML = '';
        return;
      }
      const errors = Array.isArray(result.errors) ? result.errors : [];
      const warnings = Array.isArray(result.warnings) ? result.warnings : [];
      const summary = result.summary || {};
      mount(
        validationBody,
        html`
          <div class="validation-summary">
            <span class="badge badge-${result.valid ? 'ok' : 'danger'}">${result.valid ? '校验通过' : '校验失败'}</span>
            <span class="muted">${fmtScriptType(result.type)}</span>
          </div>
          <dl class="kv-list compact">
            <div class="kv-row"><dt>flows</dt><dd class="mono">${summary.flows ?? 0}</dd></div>
            <div class="kv-row"><dt>tasks</dt><dd class="mono">${summary.tasks ?? 0}</dd></div>
            <div class="kv-row"><dt>requests</dt><dd class="mono">${summary.requests ?? 0}</dd></div>
            <div class="kv-row"><dt>transactions</dt><dd class="mono">${summary.transactions ?? 0}</dd></div>
          </dl>
          ${
            errors.length > 0
              ? html`
                  <ul class="validation-errors">
                    ${errors.map(
                      (item) => html`
                        <li>
                          ${
                            item.line
                              ? html`<button type="button" class="line-link mono" data-line="${item.line}" data-column="${item.column || 1}">第 ${item.line} 行</button>`
                              : html`<span class="badge badge-danger">错误</span>`
                          }
                          <span>${fmtText(item.message)}</span>
                          ${item.column ? html`<span class="muted mono">第 ${item.column} 列</span>` : ''}
                        </li>`,
                    )}
                  </ul>`
              : ''
          }
          ${
            warnings.length > 0
              ? html`
                  <ul class="validation-warnings">
                    ${warnings.map((warning) => html`<li>${fmtText(warning)}</li>`)}
                  </ul>`
              : ''
          }`,
      );
      const lineLinks = validationBody.querySelectorAll('[data-line]');
      for (const link of lineLinks) {
        link.addEventListener('click', () => {
          focusLine(link.getAttribute('data-line'), link.getAttribute('data-column'));
        });
      }
    }

    function setEditorBanner(content) {
      if (!banner) return;
      if (!content) {
        banner.innerHTML = '';
        return;
      }
      mount(banner, content);
    }

    async function validate() {
      setBusy(validateButton, true, '校验中…');
      try {
        const result = await api.validateScript({ type: typeSelect.value, content: input.value }, { signal });
        if (destroyed) return;
        renderValidation(result);
        if (result && result.valid) showToast('校验通过', 'success');
        else showToast('校验失败，请查看右侧错误列表', 'error');
      } catch (error) {
        if (error && error.name === 'AbortError') return;
        showToast('校验请求失败：' + (error.message || '未知错误'), 'error');
      } finally {
        setBusy(validateButton, false);
      }
    }

    async function save() {
      const name = nameInput.value.trim();
      const type = typeSelect.value;
      const contentText = input.value;
      if (!name) {
        showToast('请填写脚本名称', 'warn');
        nameInput.focus();
        return;
      }
      if (!contentText.trim()) {
        showToast('脚本内容不能为空', 'warn');
        input.focus();
        return;
      }
      setBusy(saveButton, true, '保存中…');
      try {
        const payload = { name, type, content: contentText };
        const saved = state.id
          ? await api.updateScript(state.id, payload, { signal })
          : await api.createScript(payload, { signal });
        if (destroyed) return;
        const wasNew = !state.id;
        state.id = saved && saved.id ? saved.id : state.id;
        state.original = { name: saved && saved.name ? saved.name : name, type: saved && saved.type ? saved.type : type, content: contentText };
        state.dirty = false;
        updateDirty();
        if (wasNew && state.id) {
          history.replaceState(null, '', '#/scripts/' + encodeURIComponent(state.id));
          setEditorBanner(
            html`<div class="banner banner-info"><span>脚本已保存，可继续编辑或返回列表。</span></div>`,
          );
          const titleNode = qs('#editor-title', container);
          if (titleNode) titleNode.textContent = '编辑脚本';
          const subNode = qs('#editor-sub', container);
          if (subNode) {
            subNode.textContent = '脚本 ID：' + state.id;
          }
          const deleteHost = qs('.page-head-actions', container);
          if (deleteHost && !qs('#btn-delete', container)) {
            const button = document.createElement('button');
            button.type = 'button';
            button.className = 'btn btn-danger-ghost';
            button.id = 'btn-delete';
            button.textContent = '删除';
            button.addEventListener('click', onDelete);
            deleteHost.append(button);
          }
        }
        if (meta) meta.textContent = '类型：' + fmtScriptType(type) + ' · ID：' + state.id;
        if (stats) stats.textContent = input.value.split('\n').length + ' 行 · ' + input.value.length + ' 字符';
        showToast(wasNew ? '脚本已创建' : '脚本已保存', 'success');
      } catch (error) {
        if (error && error.name === 'AbortError') return;
        if (error instanceof ApiError) {
          const details =
            error.payload && error.payload.error && error.payload.error.details
              ? error.payload.error.details
              : null;
          if (details && Array.isArray(details.errors)) {
            renderValidation(details);
            const firstError = details.errors[0];
            showToast(
              '保存失败：' + (firstError && firstError.message ? firstError.message : error.message),
              'error',
            );
            setBusy(saveButton, false);
            return;
          }
        }
        showToast('保存失败：' + (error.message || '未知错误'), 'error');
      } finally {
        setBusy(saveButton, false);
      }
    }

    async function onDelete() {
      if (!state.id) return;
      const ok = await confirmDialog({
        title: '删除脚本',
        message: '确定删除脚本「' + nameInput.value.trim() + '」吗？该操作不可撤销。',
        confirmText: '删除',
        danger: true,
      });
      if (!ok || destroyed) return;
      const button = qs('#btn-delete', container);
      setBusy(button, true, '删除中…');
      try {
        await api.deleteScript(state.id, { signal });
        showToast('脚本已删除', 'success');
        ctx.navigate('/scripts');
      } catch (error) {
        if (error && error.name === 'AbortError') return;
        setBusy(button, false);
        showToast('删除失败：' + (error.message || '未知错误'), 'error');
      }
    }

    function loadSample(sampleId) {
      const sample = findSample(sampleId);
      if (!sample) return;
      if (state.dirty || input.value.trim()) {
        confirmDialog({
          title: '载入内置示例',
          message: '载入示例会覆盖当前编辑器内容，确定继续吗？',
          confirmText: '载入',
          danger: true,
        }).then((ok) => {
          if (!ok || destroyed) return;
          applySample(sample);
        });
      } else {
        applySample(sample);
      }
    }

    function applySample(sample) {
      state.name = sample.name;
      state.type = sample.type;
      nameInput.value = sample.name;
      typeSelect.value = sample.type;
      input.value = sample.content;
      updateGutter();
      updateDirty();
      showToast('已载入示例：' + sample.name, 'success');
    }

    async function onUpload(file) {
      if (!file) return;
      try {
        const text = await readFileText(file);
        if (destroyed) return;
        const lower = file.name.toLowerCase();
        const type = lower.endsWith('.star') ? 'starlark' : 'yaml';
        if (state.dirty || input.value.trim()) {
          const ok = await confirmDialog({
            title: '上传文件',
            message: '上传会覆盖当前编辑器内容，确定继续吗？',
            confirmText: '覆盖',
            danger: true,
          });
          if (!ok || destroyed) return;
        }
        input.value = text;
        typeSelect.value = type;
        if (!nameInput.value.trim()) {
          nameInput.value = file.name.replace(/\.(yaml|yml|json|star)$/i, '');
        }
        updateGutter();
        updateDirty();
        showToast('已载入文件：' + file.name, 'success');
      } catch (error) {
        showToast('读取文件失败：' + (error.message || '未知错误'), 'error');
      } finally {
        if (fileInput) fileInput.value = '';
      }
    }

    input.addEventListener('input', () => {
      updateGutter();
      updateDirty();
    });
    input.addEventListener('scroll', syncGutterScroll);
    input.addEventListener('keydown', (event) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
        event.preventDefault();
        save();
        return;
      }
      if (event.key === 'Tab') {
        event.preventDefault();
        insertText('  ');
      }
    });
    nameInput.addEventListener('input', updateDirty);
    typeSelect.addEventListener('change', () => {
      updateDirty();
      updateGutter();
    });
    saveButton.addEventListener('click', save);
    validateButton.addEventListener('click', validate);
    if (deleteButton) deleteButton.addEventListener('click', onDelete);
    if (fileInput) {
      fileInput.addEventListener('change', () => {
        const file = fileInput.files && fileInput.files[0] ? fileInput.files[0] : null;
        onUpload(file);
      });
    }
    const cancelLink = qs('#btn-cancel', container);
    if (cancelLink) {
      cancelLink.addEventListener('click', (event) => {
        if (!state.dirty) return;
        event.preventDefault();
        confirmDialog({
          title: '放弃修改',
          message: '当前脚本有未保存的修改，确定离开吗？',
          confirmText: '离开',
          danger: true,
        }).then((ok) => {
          if (ok) {
            state.dirty = false;
            window.removeEventListener('beforeunload', beforeUnload);
            ctx.navigate('/scripts');
          }
        });
      });
    }

    on(container, 'click', '[data-action="load-sample"]', (event, target) => {
      loadSample(target.getAttribute('data-sample'));
    });

    updateGutter();
    updateDirty();
    input.focus();
    if (state.content) {
      input.setSelectionRange(0, 0);
      input.scrollTop = 0;
    }

    state.cleanup = () => {
      window.removeEventListener('beforeunload', beforeUnload);
    };

    if (banner) {
      banner.innerHTML = String(
        html`
          ${
            state.id
              ? ''
              : html`<div class="banner banner-info"><span>新脚本尚未保存，保存后会出现在脚本列表中。</span></div>`
          }`,
      );
    }
  }

  init();

  return () => {
    destroyed = true;
    if (state.cleanup) state.cleanup();
  };
}

export function scriptsPage(container, ctx) {
  const id = ctx.params.id || '';
  if (!id) return scriptsListPage(container, ctx);
  return scriptEditorPage(container, ctx, id === 'new' ? null : id);
}
