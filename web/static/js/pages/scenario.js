// Graphical multi-protocol scenario builder. Renders a JSON scenario model as
// editable forms; the server remains the authority for scenario validation.

import { api, ApiError } from '../api.js';
import {
  confirmDialog,
  downloadFile,
  escapeHTML,
  qs,
  qsa,
  readFileText,
  setBusy,
  showToast,
  showLoading,
  showError,
} from '../dom.js';
import { fmtDateTime, fmtInt, fmtRelative } from '../format.js';
import { icon } from '../icons.js';
import {
  CONNECTION_KINDS,
  LIMITS,
  PROTOCOL_LABELS,
  PROTOCOLS,
  addConnection,
  addEndpoint,
  addTransaction,
  addTransactionStep,
  insertTransactionStep,
  moveTransactionStepTo,
  createDefaultScenario,
  endpointDetail,
  exportFilename,
  findConnection,
  findEndpoint,
  kindOf,
  moveTransactionStep,
  normalizeScenario,
  parseScenario,
  protocolOf,
  removeConnection,
  removeEndpoint,
  removeTransaction,
  removeTransactionStep,
  renameEndpoint,
  scenarioSummary,
  serializeScenario,
  transactionShares,
} from '../scenario-model.js';
import { validateScenario } from '../scenario-validate.js';

let pendingScenario = null;

function esc(value) {
  return escapeHTML(value === undefined || value === null ? '' : value);
}

function field(label, control) {
  return '<label class="sc-field"><span>' + esc(label) + '</span>' + control + '</label>';
}

function textField(label, path, value, options = {}) {
  const opts = options;
  const type = opts.type || 'text';
  let attrs = ' type="' + type + '" data-set="' + esc(path) + '" value="' + esc(value) + '"';
  if (opts.placeholder) attrs += ' placeholder="' + esc(opts.placeholder) + '"';
  if (opts.min !== undefined) attrs += ' min="' + opts.min + '"';
  if (opts.max !== undefined) attrs += ' max="' + opts.max + '"';
  return field(label, '<input' + attrs + '>');
}

function textareaField(label, path, value, options) {
  const opts = options;
  return field(
    label,
    '<textarea data-set="' + esc(path) + '" rows="' + opts.rows + '" placeholder="' + esc(opts.placeholder || '') + '">' + esc(value) + '</textarea>',
  );
}

function checkField(label, path, checked) {
  return '<label class="sc-check"><input type="checkbox" data-set="' + esc(path) + '"' + (checked ? ' checked' : '') + '> <span>' + esc(label) + '</span></label>';
}

function selectField(label, path, value, options) {
  const items = options
    .map((item) => '<option value="' + esc(item.value) + '"' + (String(item.value) === String(value) ? ' selected' : '') + '>' + esc(item.label) + '</option>')
    .join('');
  return field(label, '<select data-set="' + esc(path) + '">' + items + '</select>');
}

function connectionOptions(model, kind) {
  return model.connections
    .filter((connection) => connection && kindOf(connection) === kind)
    .map((connection) => ({ value: connection.name, label: connection.name || '(未命名连接)' }));
}

function endpointOptions(model) {
  return model.endpoints.map((endpoint) => ({ value: endpoint.name, label: endpoint.name || '(未命名接口)' }));
}

function mapEditor(label, path, value, keyPlaceholder, valuePlaceholder) {
  const object = Object.assign({}, value);
  const rows = Object.entries(object)
    .map((entry, index) => {
      return (
        '<div class="sc-row" data-map-path="' + esc(path) + '" data-map-index="' + index + '">' +
        '<input type="text" data-map-key value="' + esc(entry[0]) + '" placeholder="' + esc(keyPlaceholder) + '">' +
        '<input type="text" data-map-value value="' + esc(entry[1]) + '" placeholder="' + esc(valuePlaceholder) + '">' +
        '<button type="button" class="icon-btn" data-action="delete-map-row" data-path="' + esc(path) + '" data-index="' + index + '" title="删除">' + icon('trash', 14) + '</button>' +
        '</div>'
      );
    })
    .join('');
  return (
    '<div class="sc-map"><div class="sc-map-head"><span>' + esc(label) + '</span>' +
    '<button type="button" class="btn btn-ghost btn-sm" data-action="add-map-row" data-path="' + esc(path) + '">' + icon('plus', 14) + ' 添加</button></div>' +
    rows +
    '</div>'
  );
}

function listEditor(label, path, values, placeholder) {
  const list = values;
  const rows = list
    .map((item, index) => {
      return (
        '<div class="sc-row" data-list-path="' + esc(path) + '" data-list-index="' + index + '">' +
        '<input type="text" data-list-value value="' + esc(item) + '" placeholder="' + esc(placeholder) + '">' +
        '<button type="button" class="icon-btn" data-action="delete-list-row" data-path="' + esc(path) + '" data-index="' + index + '" title="删除">' + icon('trash', 14) + '</button>' +
        '</div>'
      );
    })
    .join('');
  return (
    '<div class="sc-map"><div class="sc-map-head"><span>' + esc(label) + '</span>' +
    '<button type="button" class="btn btn-ghost btn-sm" data-action="add-list-row" data-path="' + esc(path) + '">' + icon('plus', 14) + ' 添加</button></div>' +
    rows +
    '</div>'
  );
}

function extractEditor(label, path, value) {
  const object = value;
  const rows = Object.entries(object)
    .map((entry, index) => {
      const name = entry[0];
      const item = entry[1];
      const kind = item.json !== undefined ? 'json' : item.header !== undefined ? 'header' : item.regex !== undefined ? 'regex' : 'json';
      const expr = item[kind] || '';
      return (
        '<div class="sc-row sc-row-wide" data-extract-path="' + esc(path) + '" data-extract-index="' + index + '">' +
        '<input type="text" data-extract-name value="' + esc(name) + '" placeholder="变量名">' +
        '<select data-extract-kind>' +
        '<option value="json"' + (kind === 'json' ? ' selected' : '') + '>json</option>' +
        '<option value="header"' + (kind === 'header' ? ' selected' : '') + '>header</option>' +
        '<option value="regex"' + (kind === 'regex' ? ' selected' : '') + '>regex</option>' +
        '</select>' +
        '<input type="text" data-extract-expr value="' + esc(expr) + '" placeholder="路径/头/正则">' +
        '<input type="number" data-extract-group value="' + esc(item.group || 0) + '" min="0" title="正则分组">' +
        '<label class="sc-inline-check"><input type="checkbox" data-extract-required' + (item.required === false ? '' : ' checked') + '> 必需</label>' +
        '<button type="button" class="icon-btn" data-action="delete-extract" data-path="' + esc(path) + '" data-index="' + index + '" title="删除">' + icon('trash', 14) + '</button>' +
        '</div>'
      );
    })
    .join('');
  return (
    '<div class="sc-map"><div class="sc-map-head"><span>' + esc(label) + '</span>' +
    '<button type="button" class="btn btn-ghost btn-sm" data-action="add-extract" data-path="' + esc(path) + '">' + icon('plus', 14) + ' 添加提取</button></div>' +
    rows +
    '</div>'
  );
}

function expectEditor(path, expect, allowStatus) {
  const value = expect;
  const status = Array.isArray(value.status) ? value.status.join(',') : value.status !== undefined ? String(value.status) : '';
  let out = '<div class="sc-group"><h4>期望与断言</h4>';
  if (allowStatus) {
    out += '<label class="sc-field"><span>期望状态码</span><input type="text" data-status-path="' + esc(path) + '.status" value="' + esc(status) + '" placeholder="200 或 200,201"></label>';
  }
  out += textField('响应包含文本', path + '.body_contains', value.body_contains || '', { placeholder: 'body_contains' });
  out += mapEditor('JSON 断言', path + '.json', value.json, 'JSON 路径', '期望值');
  out += '</div>';
  return out;
}

export function scenarioPage(container, ctx) {
  const routeId = ctx.params && ctx.params.id ? ctx.params.id : '';
  const signal = ctx.signal;
  let destroyed = false;
  let landing = false;
  let model = null;
  let savedScript = null;
  let dirty = false;
  let saving = false;
  let section = 'transactions';
  let selectedEndpoint = 0;
  let selectedConnection = 0;
  let scripts = [];
  let serverValidation = null;
  let clientValidation = { errors: [], warnings: [] };
  let dragPayload = '';

  container.addEventListener('click', onClick);
  container.addEventListener('input', onInput);
  container.addEventListener('change', onChange);
  container.addEventListener('dragstart', onDragStart);
  container.addEventListener('dragover', onDragOver);
  container.addEventListener('dragleave', onDragLeave);
  container.addEventListener('drop', onDrop);
  container.addEventListener('dragend', onDragEnd);

  if (!routeId) {
    landing = true;
    loadLanding();
  } else if (routeId === 'new') {
    startNew();
  } else {
    openScript(routeId);
  }

  return () => {
    destroyed = true;
    container.removeEventListener('click', onClick);
    container.removeEventListener('input', onInput);
    container.removeEventListener('change', onChange);
    container.removeEventListener('dragstart', onDragStart);
    container.removeEventListener('dragover', onDragOver);
    container.removeEventListener('dragleave', onDragLeave);
    container.removeEventListener('drop', onDrop);
    container.removeEventListener('dragend', onDragEnd);
  };

  async function loadLanding() {
    container.innerHTML = '<div class="page"><div class="state-box">正在加载场景…</div></div>';
    try {
      const payload = await api.scripts({ limit: 200 }, { signal });
      if (destroyed || signal.aborted) return;
      scripts = payload && Array.isArray(payload.items) ? payload.items : [];
      renderLanding();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(container, error, loadLanding);
    }
  }

  function renderLanding() {
    const items = scripts.length
      ? scripts
          .map(
            (item) =>
              '<button type="button" class="scenario-list-item" data-action="open" data-id="' + esc(item.id) + '">' +
              '<span class="scenario-list-name">' + esc(item.name) + '</span>' +
              '<span class="scenario-list-meta"><span class="badge badge-muted">' + esc(item.type) + '</span>' +
              '<span>' + esc(fmtRelative(item.updated_at)) + '</span></span></button>',
          )
          .join('')
      : '<p class="empty-inline">还没有场景。新建一个图形化场景，或导入导出的 .scenario.json 文件。</p>';
    container.innerHTML =
      '<div class="page scenario-page">' +
      '<div class="page-head"><div><h1>场景</h1><p class="page-sub">图形化配置接口与事务，支持 HTTP / WebSocket / MySQL / ClickHouse / Kafka。</p></div>' +
      '<div class="page-head-actions">' +
      '<button type="button" class="btn btn-primary" data-action="new">' + icon('plus', 16) + ' 新建场景</button>' +
      '<button type="button" class="btn btn-ghost" data-action="import">' + icon('upload', 16) + ' 导入场景文件</button>' +
      '</div></div>' +
      '<section class="card scenario-landing"><h2>场景列表</h2><div class="scenario-list">' + items + '</div></section>' +
      '<input type="file" id="scenario-import-input" accept=".json,.scenario.json,application/json" hidden>' +
      '</div>';
  }

  function startNew() {
    landing = false;
    model = pendingScenario ? normalizeScenario(pendingScenario) : createDefaultScenario();
    pendingScenario = null;
    savedScript = null;
    dirty = true;
    section = 'transactions';
    selectedEndpoint = 0;
    selectedConnection = 0;
    serverValidation = null;
    renderBuilder();
  }

  async function openScript(id) {
    landing = false;
    container.innerHTML = '<div class="page"><div class="state-box">正在读取场景…</div></div>';
    try {
      const script = await api.script(id, { signal });
      if (destroyed || signal.aborted) return;
      const parsed = parseScenario(script.content);
      if (parsed.error) {
        renderLoadError(script, parsed.error);
        return;
      }
      savedScript = script;
      model = parsed.model;
      dirty = false;
      serverValidation = null;
      section = 'transactions';
      selectedEndpoint = 0;
      selectedConnection = 0;
      renderBuilder();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showError(container, error, () => openScript(id));
    }
  }

  function renderLoadError(script, message) {
    container.innerHTML =
      '<div class="page scenario-page"><div class="page-head"><div><h1>场景</h1><p class="page-sub">' + esc(script.name) + '</p></div>' +
      '<div class="page-head-actions"><button type="button" class="btn btn-ghost" data-action="back">' + icon('arrowLeft', 16) + ' 返回场景列表</button></div></div>' +
      '<div class="state-box state-empty"><p class="state-title">无法用图形化构建器打开</p>' +
      '<p class="state-detail">' + esc(message) + '</p>' +
      '<p><a class="btn btn-ghost btn-sm" href="#/scripts/' + esc(script.id) + '">在脚本源码编辑器中打开</a></p></div></div>';
  }

  function renderBuilder() {
    clientValidation = validateScenario(model);
    const summary = scenarioSummary(model);
    container.innerHTML =
      '<div class="page scenario-page">' +
      renderHead() +
      '<nav class="scenario-tabs" aria-label="场景编辑区">' +
      tabButton('transactions', '事务') +
      tabButton('endpoints', '接口') +
      tabButton('connections', '连接') +
      tabButton('settings', '场景设置') +
      '</nav>' +
      '<div class="scenario-grid">' +
      '<section class="card scenario-main" id="scenario-main">' + renderSection() + '</section>' +
      '<aside class="scenario-side">' + renderPreview(summary) + renderValidation() + '</aside>' +
      '</div>' +
      '<input type="file" id="scenario-import-input" accept=".json,.scenario.json,application/json" hidden>' +
      '</div>';
  }

  function tabButton(id, label) {
    return '<button type="button" class="scenario-tab' + (section === id ? ' is-active' : '') + '" data-action="section" data-section="' + id + '">' + esc(label) + '</button>';
  }

  function renderHead() {
    const badge = dirty ? '<span class="badge badge-warn" id="scenario-dirty">未保存</span>' : '<span class="badge badge-muted" id="scenario-dirty">已保存</span>';
    return (
      '<div class="scenario-head"><div class="scenario-head-top">' +
      '<button type="button" class="btn btn-ghost btn-sm" data-action="back">' + icon('arrowLeft', 16) + ' 场景列表</button>' +
      '<input type="text" class="scenario-name-input" data-set="name" maxlength="' + LIMITS.nameMax + '" value="' + esc(model.name) + '" aria-label="场景名称" placeholder="场景名称">' +
      badge +
      '<span class="spacer"></span>' +
      '<button type="button" class="btn btn-primary btn-sm" data-action="save">' + icon('save', 15) + ' 保存</button>' +
      '<button type="button" class="btn btn-ghost btn-sm" data-action="validate">' + icon('checkCircle', 15) + ' 校验</button>' +
      '<button type="button" class="btn btn-ghost btn-sm" data-action="run">' + icon('play', 15) + ' 保存并压测</button>' +
      '<button type="button" class="btn btn-ghost btn-sm" data-action="export">' + icon('download', 15) + ' 导出</button>' +
      '<button type="button" class="btn btn-ghost btn-sm" data-action="import">' + icon('upload', 15) + ' 导入</button>' +
      (savedScript ? '<button type="button" class="btn btn-danger-ghost btn-sm" data-action="delete">' + icon('trash', 15) + ' 删除</button>' : '') +
      '</div></div>'
    );
  }

  function renderPreview(summary) {
    const shares = transactionShares(model);
    const shareRows = shares
      .map(
        (share) =>
          '<div class="scenario-share-row"><span>' + esc(share.name || '(未命名)') + '</span>' +
          '<span class="scenario-share-bar"><span style="width:' + share.percent.toFixed(1) + '%"></span></span>' +
          '<span class="mono">' + share.percent.toFixed(1) + '%</span></div>',
      )
      .join('');
    return (
      '<section class="card scenario-preview"><h3>场景概览</h3>' +
      '<dl class="sc-kv">' +
      '<div><dt>连接</dt><dd>' + fmtInt(summary.connections) + '</dd></div>' +
      '<div><dt>接口</dt><dd>' + fmtInt(summary.endpoints) + '</dd></div>' +
      '<div><dt>事务</dt><dd>' + fmtInt(summary.transactions) + '</dd></div>' +
      '<div><dt>步骤</dt><dd>' + fmtInt(summary.steps) + '</dd></div>' +
      '<div><dt>总权重</dt><dd>' + fmtInt(summary.totalWeight) + '</dd></div>' +
      '</dl>' +
      (shareRows ? '<div class="scenario-shares">' + shareRows + '</div>' : '') +
      '<details class="scenario-json"><summary>场景 JSON</summary><pre>' + esc(serializeScenario(model)) + '</pre></details>' +
      '</section>'
    );
  }

  function renderValidation() {
    const errors = clientValidation.errors;
    const warnings = clientValidation.warnings;
    const serverErrors = serverValidation && Array.isArray(serverValidation.errors) ? serverValidation.errors : [];
    let rows = '';
    for (const error of errors) rows += '<li class="sc-problem-error">' + esc(error.message) + ' <span class="mono">' + esc(error.path) + '</span></li>';
    for (const warning of warnings) rows += '<li class="sc-problem-warn">' + esc(warning) + '</li>';
    for (const error of serverErrors) rows += '<li class="sc-problem-error">' + esc(error.message) + (error.line ? ' <span class="mono">line ' + error.line + '</span>' : '') + '</li>';
    const serverOk = serverValidation && serverValidation.valid ? '<p class="sc-ok">服务端校验通过</p>' : '';
    return (
      '<section class="card scenario-issues"><h3>校验</h3>' +
      '<p class="muted">客户端预检 ' + (errors.length ? '发现 ' + errors.length + ' 个问题' : '通过') + '</p>' +
      (rows ? '<ul class="sc-problem-list">' + rows + '</ul>' : '') +
      serverOk +
      '</section>'
    );
  }

  function renderSection() {
    if (section === 'transactions') return renderTransactions();
    if (section === 'endpoints') return renderEndpoints();
    if (section === 'connections') return renderConnections();
    return renderSettings();
  }
  function renderTransactions() {
    let out = '<div class="sc-section-head"><div><h2>事务</h2><p class="muted">拖拽接口组件到事务、拖动步骤排序；也可以用下方按钮操作。多个事务按权重混合执行。</p></div>' +
      '<button type="button" class="btn btn-primary btn-sm" data-action="add-transaction">' + icon('plus', 15) + ' 新增事务</button></div>';
    if (!model.transactions.length) {
      out += '<p class="empty-inline">还没有事务。先添加接口，再把接口串成事务。</p>';
      return out;
    }
    if (model.endpoints.length) {
      out += '<div class="sc-palette" aria-label="可拖拽接口组件"><span class="sc-palette-title">' + icon('layers', 14) + ' 拖拽接口到右侧事务</span><div class="sc-palette-items">' +
        model.endpoints.map((endpoint) => {
          const protocol = protocolOf(endpoint);
          return '<button type="button" class="sc-drag-chip" draggable="true" data-drag-endpoint="' + esc(endpoint.name) + '" title="拖拽到事务">' +
            '<span class="badge badge-' + protocolTone(protocol) + '">' + esc(PROTOCOL_LABELS[protocol] || protocol) + '</span>' +
            '<span>' + esc(endpoint.name || '(未命名)') + '</span></button>';
        }).join('') + '</div></div>';
    }
    out += model.transactions
      .map((transaction, txIndex) => {
        const steps = transaction.steps;
        const stepRows = steps.map((step, stepIndex) => renderTransactionStep(transaction, txIndex, step, stepIndex)).join('');
        const selectId = 'add-step-endpoint-' + txIndex;
        return (
          '<section class="card sc-transaction" data-tx="' + txIndex + '">' +
          '<div class="sc-transaction-head">' +
          '<span class="sc-index">#' + (txIndex + 1) + '</span>' +
          '<input type="text" class="sc-inline-name" data-set="transactions.' + txIndex + '.name" value="' + esc(transaction.name) + '" maxlength="' + LIMITS.nameMax + '" placeholder="事务名称">' +
          '<label class="sc-inline-field">权重 <input type="number" data-set="transactions.' + txIndex + '.weight" value="' + esc(transaction.weight) + '" min="1" max="' + LIMITS.weightMax + '"></label>' +
          '<label class="sc-inline-field">思考 min <input type="number" data-set="transactions.' + txIndex + '.wait_ms.min_ms" value="' + esc(transaction.wait_ms && transaction.wait_ms.min_ms) + '" min="0" max="' + LIMITS.waitMax + '"></label>' +
          '<label class="sc-inline-field">max <input type="number" data-set="transactions.' + txIndex + '.wait_ms.max_ms" value="' + esc(transaction.wait_ms && transaction.wait_ms.max_ms) + '" min="0" max="' + LIMITS.waitMax + '"></label>' +
          (checkField('出错继续', 'transactions.' + txIndex + '.continue_on_error', transaction.continue_on_error)) +
          '<span class="spacer"></span>' +
          '<button type="button" class="icon-btn" data-action="delete-transaction" data-index="' + txIndex + '" title="删除事务">' + icon('trash', 15) + '</button>' +
          '</div>' +
          '<div class="sc-steps sc-drop-zone" data-drop-tx="' + txIndex + '">' + (stepRows || '<p class="sc-drop-hint">拖拽接口组件到这里，或用下方按钮添加。</p>') + '</div>' +
          '<div class="sc-step-add">' +
          '<select id="' + selectId + '">' + endpointOptions(model).map((option) => '<option value="' + esc(option.value) + '">' + esc(option.label) + '</option>').join('') + '</select>' +
          '<button type="button" class="btn btn-ghost btn-sm" data-action="add-step" data-index="' + txIndex + '">' + icon('plus', 14) + ' 添加接口</button>' +
          '<button type="button" class="btn btn-ghost btn-sm" data-action="add-sleep" data-index="' + txIndex + '">' + icon('clock', 14) + ' 添加 sleep</button>' +
          '</div></section>'
        );
      })
      .join('');
    return out;
  }

  function renderTransactionStep(transaction, txIndex, step, stepIndex) {
    const controls =
      '<span class="sc-step-handle">' + (stepIndex + 1) + '</span>' +
      '<button type="button" class="icon-btn" data-action="move-step" data-index="' + txIndex + '" data-step="' + stepIndex + '" data-delta="-1" title="上移">' + icon('arrowLeft', 14) + '</button>' +
      '<button type="button" class="icon-btn" data-action="move-step" data-index="' + txIndex + '" data-step="' + stepIndex + '" data-delta="1" title="下移">' + icon('arrowRight', 14) + '</button>' +
      '<button type="button" class="icon-btn" data-action="delete-step" data-index="' + txIndex + '" data-step="' + stepIndex + '" title="删除步骤">' + icon('trash', 14) + '</button>';
    if (step && step.endpoint !== undefined) {
      const options = endpointOptions(model)
        .map((option) => '<option value="' + esc(option.value) + '"' + (option.value === step.endpoint ? ' selected' : '') + '>' + esc(option.label) + '</option>')
        .join('');
      return '<div class="sc-step" draggable="true" data-drag-step-tx="' + txIndex + '" data-drag-step-index="' + stepIndex + '" data-tx="' + txIndex + '" data-step="' + stepIndex + '">' +
        '<span class="sc-drag-handle" title="拖动排序">' + icon('menu', 14) + '</span>' +
        '<span class="badge badge-muted">接口</span>' +
        '<select data-step-endpoint data-tx="' + txIndex + '" data-step="' + stepIndex + '">' + options + '</select>' +
        '<span class="spacer"></span>' + controls + '</div>';
    }
    if (step && step.sleep !== undefined) {
      const sleep = step.sleep;
      return '<div class="sc-step" draggable="true" data-drag-step-tx="' + txIndex + '" data-drag-step-index="' + stepIndex + '" data-tx="' + txIndex + '" data-step="' + stepIndex + '">' +
        '<span class="sc-drag-handle" title="拖动排序">' + icon('menu', 14) + '</span>' +
        '<span class="badge badge-info">sleep</span>' +
        '<label class="sc-inline-field">min <input type="number" data-sleep-tx="' + txIndex + '" data-sleep-step="' + stepIndex + '" data-sleep-field="min_ms" value="' + esc(sleep.min_ms) + '" min="0" max="' + LIMITS.waitMax + '"></label>' +
        '<label class="sc-inline-field">max <input type="number" data-sleep-tx="' + txIndex + '" data-sleep-step="' + stepIndex + '" data-sleep-field="max_ms" value="' + esc(sleep.max_ms) + '" min="0" max="' + LIMITS.waitMax + '"></label>' +
        '<span class="spacer"></span>' + controls + '</div>';
    }
    if (step && step.set !== undefined) {
      const set = step.set;
      return '<div class="sc-step" draggable="true" data-drag-step-tx="' + txIndex + '" data-drag-step-index="' + stepIndex + '" data-tx="' + txIndex + '" data-step="' + stepIndex + '">' +
        '<span class="sc-drag-handle" title="拖动排序">' + icon('menu', 14) + '</span>' +
        '<span class="badge badge-info">set</span>' +
        '<input type="text" data-set="transactions.' + txIndex + '.steps.' + stepIndex + '.set.name" value="' + esc(set.name) + '" placeholder="变量名">' +
        '<input type="text" data-set="transactions.' + txIndex + '.steps.' + stepIndex + '.set.value" value="' + esc(set.value) + '" placeholder="值/模板">' +
        '<span class="spacer"></span>' + controls + '</div>';
    }
    return '<div class="sc-step"><span class="badge badge-danger">无效步骤</span>' + controls + '</div>';
  }

  function renderEndpoints() {
    if (!model.endpoints.length) {
      return '<div class="sc-section-head"><h2>接口</h2>' + renderEndpointAddButtons() + '</div><p class="empty-inline">还没有接口。</p>';
    }
    const list = model.endpoints
      .map((endpoint, index) => {
        const protocol = protocolOf(endpoint);
        return '<button type="button" class="sc-list-item' + (index === selectedEndpoint ? ' is-active' : '') + '" data-action="select-endpoint" data-index="' + index + '">' +
          '<span class="sc-list-title"><span class="badge badge-' + protocolTone(protocol) + '">' + esc(PROTOCOL_LABELS[protocol] || protocol) + '</span>' + esc(endpoint.name || '(未命名)') + '</span>' +
          '<span class="sc-list-detail">' + esc(endpointDetail(endpoint)) + '</span></button>';
      })
      .join('');
    return '<div class="sc-section-head"><div><h2>接口</h2><p class="muted">接口是压测的最小操作单位，按协议配置。</p></div>' + renderEndpointAddButtons() + '</div>' +
      '<div class="sc-split"><div class="sc-list">' + list + '</div><div class="sc-editor">' + renderEndpointEditor(model.endpoints[selectedEndpoint]) + '</div></div>';
  }

  function renderEndpointAddButtons() {
    return '<div class="sc-add-row">' + PROTOCOLS.map((protocol) => '<button type="button" class="btn btn-ghost btn-sm" data-action="add-endpoint" data-protocol="' + protocol + '">' + icon('plus', 14) + ' ' + esc(PROTOCOL_LABELS[protocol]) + '</button>').join('') + '</div>';
  }

  function renderEndpointEditor(endpoint) {
    const protocol = protocolOf(endpoint);
    const base = 'endpoints.' + selectedEndpoint;
    const block = endpoint[protocol];
    let body = '';
    if (protocol === 'http') body = renderHTTPFields(base + '.http', block);
    else if (protocol === 'websocket') body = renderWebSocketFields(base + '.websocket', block);
    else if (protocol === 'mysql') body = renderMySQLFields(base + '.mysql', block);
    else if (protocol === 'clickhouse') body = renderClickHouseFields(base + '.clickhouse', block);
    else if (protocol === 'kafka') body = renderKafkaFields(base + '.kafka', block);
    return '<div class="sc-editor-head"><input type="text" class="sc-inline-name" data-rename-endpoint data-index="' + selectedEndpoint + '" value="' + esc(endpoint.name) + '" maxlength="' + LIMITS.endpointNameMax + '" placeholder="接口名称">' +
      '<span class="badge badge-' + protocolTone(protocol) + '">' + esc(PROTOCOL_LABELS[protocol] || protocol) + '</span><span class="spacer"></span>' +
      '<button type="button" class="btn btn-danger-ghost btn-sm" data-action="delete-endpoint" data-index="' + selectedEndpoint + '">' + icon('trash', 14) + ' 删除</button></div>' + body;
  }

  function renderHTTPFields(path, block) {
    return '<div class="sc-form-grid">' +
      textField('Method', path + '.method', block.method || 'GET', { placeholder: 'GET/POST' }) +
      textField('Path', path + '.path', block.path || '/', { placeholder: '/api/x 或 https://...' }) +
      '</div>' +
      mapEditor('Headers', path + '.headers', block.headers, 'Header 名称', 'Header 值') +
      textareaField('Body', path + '.body', block.body || '', { rows: 4, placeholder: '请求体，支持 {{变量}} 模板' }) +
      expectEditor(path + '.expect', block.expect, true) +
      extractEditor('提取变量', path + '.extract', block.extract) +
      '<div class="sc-form-grid">' + textField('超时（毫秒，0=默认）', path + '.timeout_ms', block.timeout_ms || 0, { type: 'number', min: 0, max: LIMITS.timeoutMax }) + '</div>' +
      checkField('失败后继续', path + '.continue_on_error', block.continue_on_error);
  }

  function renderWebSocketFields(path, block) {
    return '<div class="sc-form-grid">' +
      textField('URL', path + '.url', block.url || '', { placeholder: 'ws://host/ws' }) +
      selectField('发送类型', path + '.send_type', block.send_type || 'text', [{ value: 'text', label: 'text' }, { value: 'binary', label: 'binary' }]) +
      '</div>' +
      mapEditor('Headers', path + '.headers', block.headers, 'Header 名称', 'Header 值') +
      textareaField('发送消息', path + '.send', block.send || '', { rows: 3, placeholder: '支持模板' }) +
      textField('期望消息包含', path + '.expect.body_contains', block.expect && block.expect.body_contains, { placeholder: '例如 pong' }) +
      extractEditor('提取变量', path + '.extract', block.extract) +
      '<div class="sc-form-grid">' + textField('超时（毫秒，0=默认）', path + '.timeout_ms', block.timeout_ms || 0, { type: 'number', min: 0, max: LIMITS.timeoutMax }) + '</div>' +
      checkField('复用每 VU 连接', path + '.reuse', block.reuse) + checkField('失败后继续', path + '.continue_on_error', block.continue_on_error);
  }

  function renderMySQLFields(path, block) {
    return '<div class="sc-form-grid">' +
      selectField('连接', path + '.connection', block.connection || '', [{ value: '', label: '选择 MySQL 连接' }].concat(connectionOptions(model, 'mysql'))) +
      selectField('模式', path + '.mode', block.mode || 'query', [{ value: 'query', label: 'query（读取行）' }, { value: 'exec', label: 'exec（写入）' }]) +
      '</div>' +
      textareaField('SQL', path + '.sql', block.sql || '', { rows: 4, placeholder: 'SELECT ... / UPDATE ...' }) +
      listEditor('参数（? 占位）', path + '.args', block.args, '参数值/模板') +
      textField('最多读取行数', path + '.max_rows', block.max_rows || 100, { type: 'number', min: 1, max: LIMITS.maxRowsMax }) +
      expectEditor(path + '.expect', block.expect, false) +
      extractEditor('提取变量', path + '.extract', block.extract) +
      '<div class="sc-form-grid">' + textField('超时（毫秒，0=默认）', path + '.timeout_ms', block.timeout_ms || 0, { type: 'number', min: 0, max: LIMITS.timeoutMax }) + '</div>' +
      checkField('失败后继续', path + '.continue_on_error', block.continue_on_error);
  }

  function renderClickHouseFields(path, block) {
    return '<div class="sc-form-grid">' +
      selectField('连接', path + '.connection', block.connection || '', [{ value: '', label: '选择 ClickHouse 连接' }].concat(connectionOptions(model, 'clickhouse'))) +
      '</div>' +
      textareaField('查询 SQL', path + '.query', block.query || '', { rows: 5, placeholder: 'SELECT ...（返回 JSON 格式）' }) +
      expectEditor(path + '.expect', block.expect, true) +
      extractEditor('提取变量', path + '.extract', block.extract) +
      '<div class="sc-form-grid">' + textField('超时（毫秒，0=默认）', path + '.timeout_ms', block.timeout_ms || 0, { type: 'number', min: 0, max: LIMITS.timeoutMax }) + '</div>' +
      checkField('失败后继续', path + '.continue_on_error', block.continue_on_error);
  }

  function renderKafkaFields(path, block) {
    const action = block.action || 'produce';
    let actionFields = '';
    if (action === 'produce') {
      actionFields = textField('Topic', path + '.topic', block.topic || '', { placeholder: 'topic 名称，支持模板' }) +
        textField('Key', path + '.key', block.key || '', { placeholder: '消息 key，支持模板' }) +
        textareaField('Value', path + '.value', block.value || '', { rows: 3, placeholder: '消息内容，支持模板' }) +
        mapEditor('消息 Headers', path + '.headers', block.headers, 'Header 名称', 'Header 值');
    } else {
      actionFields = textField('Topic（静态）', path + '.topic', block.topic || '', { placeholder: 'consume topic' }) +
        textField('Consumer Group', path + '.group', block.group || '', { placeholder: '留空=每 VU 唯一' }) +
        selectField('起始位置', path + '.start', block.start || 'latest', [{ value: 'latest', label: 'latest' }, { value: 'earliest', label: 'earliest' }]) +
        textField('最多读取条数', path + '.max_records', block.max_records || 1, { type: 'number', min: 1, max: LIMITS.maxRecordsMax }) +
        textField('最少条数', path + '.min_records', block.min_records || 0, { type: 'number', min: 0, max: LIMITS.maxRecordsMax });
    }
    return '<div class="sc-form-grid">' +
      selectField('连接', path + '.connection', block.connection || '', [{ value: '', label: '选择 Kafka 连接' }].concat(connectionOptions(model, 'kafka'))) +
      selectField('动作', path + '.action', action, [{ value: 'produce', label: 'produce（生产）' }, { value: 'consume', label: 'consume（消费）' }]) +
      '</div>' + actionFields +
      expectEditor(path + '.expect', block.expect, false) +
      extractEditor('提取变量', path + '.extract', block.extract) +
      '<div class="sc-form-grid">' + textField('超时（毫秒，0=默认）', path + '.timeout_ms', block.timeout_ms || 0, { type: 'number', min: 0, max: LIMITS.timeoutMax }) + '</div>' +
      checkField('失败后继续', path + '.continue_on_error', block.continue_on_error);
  }

  function protocolTone(protocol) {
    if (protocol === 'http') return 'info';
    if (protocol === 'websocket') return 'warn';
    if (protocol === 'mysql') return 'ok';
    if (protocol === 'clickhouse') return 'info';
    if (protocol === 'kafka') return 'warn';
    return 'muted';
  }
  function renderConnections() {
    if (!model.connections.length) {
      return '<div class="sc-section-head"><h2>连接</h2>' + renderConnectionAddButtons() + '</div><p class="empty-inline">还没有连接。数据库与 Kafka 接口需要先配置连接。</p>';
    }
    const list = model.connections
      .map((connection, index) => {
        const kind = kindOf(connection);
        return '<button type="button" class="sc-list-item' + (index === selectedConnection ? ' is-active' : '') + '" data-action="select-connection" data-index="' + index + '">' +
          '<span class="sc-list-title"><span class="badge badge-' + protocolTone(kind) + '">' + esc(PROTOCOL_LABELS[kind] || kind) + '</span>' + esc(connection.name || '(未命名)') + '</span>' +
          '<span class="sc-list-detail">' + esc(connectionDetail(connection)) + '</span></button>';
      })
      .join('');
    return '<div class="sc-section-head"><div><h2>连接</h2><p class="muted">run 级共享连接池/客户端；凭据建议使用 {{env.NAME}}。</p></div>' + renderConnectionAddButtons() + '</div>' +
      '<div class="sc-split"><div class="sc-list">' + list + '</div><div class="sc-editor">' + renderConnectionEditor(model.connections[selectedConnection]) + '</div></div>';
  }

  function renderConnectionAddButtons() {
    return '<div class="sc-add-row">' + CONNECTION_KINDS.map((kind) => '<button type="button" class="btn btn-ghost btn-sm" data-action="add-connection" data-kind="' + kind + '">' + icon('plus', 14) + ' ' + esc(PROTOCOL_LABELS[kind]) + '</button>').join('') + '</div>';
  }

  function connectionDetail(connection) {
    const kind = kindOf(connection);
    if (kind === 'mysql') {
      const block = connection.mysql;
      return (block.host || '?') + ':' + (block.port || 3306) + ' / ' + (block.database || '?');
    }
    if (kind === 'clickhouse') return connection.clickhouse.base_url || '未配置 URL';
    if (kind === 'kafka') return connection.kafka.brokers.join(', ');
    return '未配置';
  }

  function renderConnectionEditor(connection) {
    const kind = kindOf(connection);
    const base = 'connections.' + selectedConnection;
    let body = '';
    if (kind === 'mysql') body = renderMySQLConnectionFields(base + '.mysql', connection.mysql);
    else if (kind === 'clickhouse') body = renderClickHouseConnectionFields(base + '.clickhouse', connection.clickhouse);
    else if (kind === 'kafka') body = renderKafkaConnectionFields(base + '.kafka', connection.kafka);
    return '<div class="sc-editor-head"><input type="text" class="sc-inline-name" data-set="' + base + '.name" value="' + esc(connection.name) + '" maxlength="' + LIMITS.nameMax + '" placeholder="连接名称">' +
      '<span class="badge badge-' + protocolTone(kind) + '">' + esc(PROTOCOL_LABELS[kind] || kind) + '</span><span class="spacer"></span>' +
      '<button type="button" class="btn btn-danger-ghost btn-sm" data-action="delete-connection" data-index="' + selectedConnection + '">' + icon('trash', 14) + ' 删除</button></div>' + body;
  }

  function renderMySQLConnectionFields(path, block) {
    return '<div class="sc-form-grid">' +
      textField('Host', path + '.host', block.host || '', { placeholder: '127.0.0.1 或 {{env.DB_HOST}}' }) +
      textField('Port', path + '.port', block.port || 3306, { type: 'number', min: 1, max: 65535 }) +
      textField('User', path + '.user', block.user || '', { placeholder: 'root' }) +
      textField('Password', path + '.password', block.password || '', { type: 'password', placeholder: '建议 {{env.DB_PASSWORD}}' }) +
      textField('Database', path + '.database', block.database || '', { placeholder: 'app' }) +
      selectField('TLS', path + '.tls', block.tls || 'disabled', [{ value: 'disabled', label: 'disabled' }, { value: 'true', label: 'true' }, { value: 'skip-verify', label: 'skip-verify' }]) +
      '</div>' +
      mapEditor('DSN 参数', path + '.params', block.params, '参数名', '参数值') +
      '<div class="sc-form-grid">' +
      textField('max_open', path + '.max_open', block.max_open || 32, { type: 'number', min: 1 }) +
      textField('max_idle', path + '.max_idle', block.max_idle || 8, { type: 'number', min: 0 }) +
      textField('连接最大存活（毫秒）', path + '.conn_max_lifetime_ms', block.conn_max_lifetime_ms || 300000, { type: 'number', min: 0 }) +
      textField('拨号超时（毫秒）', path + '.dial_timeout_ms', block.dial_timeout_ms || 5000, { type: 'number', min: 100, max: LIMITS.timeoutMax }) +
      '</div>';
  }

  function renderClickHouseConnectionFields(path, block) {
    return '<div class="sc-form-grid">' +
      textField('Base URL', path + '.base_url', block.base_url || '', { placeholder: 'http://127.0.0.1:8123' }) +
      textField('Database', path + '.database', block.database || '') +
      textField('Username', path + '.username', block.username || '') +
      textField('Password', path + '.password', block.password || '', { type: 'password', placeholder: '建议 {{env.CLICKHOUSE_PASSWORD}}' }) +
      '</div>' +
      mapEditor('Headers', path + '.headers', block.headers, 'Header 名称', 'Header 值') +
      mapEditor('查询参数', path + '.params', block.params, '参数名', '参数值') +
      checkField('跳过 TLS 证书校验', path + '.tls_skip_verify', block.tls_skip_verify);
  }

  function renderKafkaConnectionFields(path, block) {
    const sasl = block.sasl || null;
    const saslFields = sasl
      ? '<div class="sc-form-grid">' +
        selectField('SASL 机制', path + '.sasl.mechanism', sasl.mechanism || 'plain', [{ value: 'plain', label: 'plain' }, { value: 'scram-sha-256', label: 'scram-sha-256' }, { value: 'scram-sha-512', label: 'scram-sha-512' }]) +
        textField('SASL 用户', path + '.sasl.username', sasl.username || '') +
        textField('SASL 密码', path + '.sasl.password', sasl.password || '', { type: 'password', placeholder: '建议 {{env.KAFKA_PASSWORD}}' }) +
        '</div>'
      : '';
    return listEditor('Brokers', path + '.brokers', block.brokers, 'host:port') +
      '<div class="sc-form-grid">' +
      textField('Client ID', path + '.client_id', block.client_id || 'crestload') +
      selectField('Acks', path + '.acks', block.acks || 'all', [{ value: 'all', label: 'all' }, { value: '1', label: '1' }, { value: '0', label: '0' }]) +
      textField('拨号超时（毫秒）', path + '.dial_timeout_ms', block.dial_timeout_ms || 5000, { type: 'number', min: 100, max: LIMITS.timeoutMax }) +
      '</div>' +
      checkField('跳过 TLS 证书校验', path + '.tls_skip_verify', block.tls_skip_verify) +
      '<label class="sc-check"><input type="checkbox" data-toggle-sasl data-index="' + selectedConnection + '"' + (sasl ? ' checked' : '') + '> <span>启用 SASL</span></label>' + saslFields;
  }

  function renderSettings() {
    return '<div class="sc-section-head"><div><h2>场景设置</h2><p class="muted">base_url、默认 headers、变量与思考时间。</p></div></div>' +
      textareaField('描述', 'description', model.description || '', { rows: 2 }) +
      '<div class="sc-form-grid">' +
      textField('base_url', 'defaults.base_url', model.defaults.base_url || '', { placeholder: '{{env.BASE_URL|http://127.0.0.1:8080}}' }) +
      textField('默认超时（毫秒）', 'defaults.timeout_ms', model.defaults.timeout_ms || 10000, { type: 'number', min: LIMITS.timeoutMin, max: LIMITS.timeoutMax }) +
      '</div>' +
      mapEditor('默认 Headers', 'defaults.headers', model.defaults.headers, 'Header 名称', 'Header 值') +
      mapEditor('场景变量', 'variables', model.variables, '变量名', '变量值/模板');
  }

  function dragEventTarget(event) {
    return event.target.closest('[data-drag-endpoint], [data-drag-step-index]');
  }

  function onDragStart(event) {
    const target = dragEventTarget(event);
    if (!target) return;
    if (target.hasAttribute('data-drag-endpoint')) {
      dragPayload = 'endpoint:' + target.getAttribute('data-drag-endpoint');
    } else {
      dragPayload = 'step:' + target.getAttribute('data-drag-step-tx') + ':' + target.getAttribute('data-drag-step-index');
    }
    if (event.dataTransfer) {
      event.dataTransfer.setData('text/plain', dragPayload);
      event.dataTransfer.effectAllowed = 'copyMove';
    }
    target.classList.add('is-dragging');
  }

  function onDragOver(event) {
    const zone = event.target.closest('[data-drop-tx]');
    if (!zone || !dragPayload) return;
    event.preventDefault();
    if (event.dataTransfer) event.dataTransfer.dropEffect = dragPayload.indexOf('step:') === 0 ? 'move' : 'copy';
    zone.classList.add('is-drop-target');
  }

  function onDragLeave(event) {
    const zone = event.target.closest('[data-drop-tx]');
    if (!zone) return;
    if (event.relatedTarget && zone.contains(event.relatedTarget)) return;
    zone.classList.remove('is-drop-target');
  }

  function readDragPayload(event) {
    if (event.dataTransfer && typeof event.dataTransfer.getData === 'function') {
      const data = event.dataTransfer.getData('text/plain');
      if (data) return data;
    }
    return dragPayload;
  }

  function onDrop(event) {
    const zone = event.target.closest('[data-drop-tx]');
    if (!zone) return;
    event.preventDefault();
    zone.classList.remove('is-drop-target');
    const payload = readDragPayload(event);
    if (!payload) return;
    const txIndex = Number(zone.getAttribute('data-drop-tx'));
    const transaction = model.transactions[txIndex];
    if (!transaction) return;
    const stepNode = event.target.closest('[data-drag-step-index]');
    const stepIndex = stepNode ? Number(stepNode.getAttribute('data-drag-step-index')) : transaction.steps.length;
    if (payload.indexOf('endpoint:') === 0) {
      insertTransactionStep(model, txIndex, stepIndex, payload.slice('endpoint:'.length));
      markDirty();
      renderBuilder();
      showToast('已把接口组件加入事务', 'success');
    } else if (payload.indexOf('step:') === 0) {
      const parts = payload.split(':');
      if (moveTransactionStepTo(model, Number(parts[1]), Number(parts[2]), txIndex, stepIndex)) {
        markDirty();
        renderBuilder();
      }
    }
    dragPayload = '';
  }

  function onDragEnd() {
    dragPayload = '';
    qsa('.is-dragging', container).forEach((node) => node.classList.remove('is-dragging'));
    qsa('.is-drop-target', container).forEach((node) => node.classList.remove('is-drop-target'));
  }

  function onClick(event) {
    const target = event.target.closest('[data-action]');
    if (!target) return;
    const action = target.getAttribute('data-action');
    const index = Number(target.getAttribute('data-index'));
    if (action === 'new') {
      if (ctx.navigate) ctx.navigate('/scenario/new');
      return;
    }
    if (action === 'open') {
      if (ctx.navigate) ctx.navigate('/scenario/' + encodeURIComponent(target.getAttribute('data-id')));
      return;
    }
    if (action === 'back') {
      leaveToList();
      return;
    }
    if (action === 'section') {
      section = target.getAttribute('data-section');
      renderBuilder();
      return;
    }
    if (action === 'save') { doSave(false); return; }
    if (action === 'validate') { doValidate(); return; }
    if (action === 'export') {
      downloadFile(exportFilename(model.name), serializeScenario(model));
      showToast('已导出场景文件', 'success');
      return;
    }
    if (action === 'import') { triggerImport(); return; }
    if (action === 'run') { doSave(true); return; }
    if (action === 'delete') { deleteScenario(); return; }
    if (action === 'add-transaction') {
      addTransaction(model);
      section = 'transactions';
      renderBuilder();
      return;
    }
    if (action === 'delete-transaction') { removeTransactionAndRender(index); return; }
    if (action === 'add-step') { addStepFromSelect(index); return; }
    if (action === 'add-sleep') {
      model.transactions[index].steps.push({ sleep: { min_ms: 10, max_ms: 20 } });
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'move-step') {
      const next = moveTransactionStep(model, index, Number(target.getAttribute('data-step')), Number(target.getAttribute('data-delta')));
      if (next !== Number(target.getAttribute('data-step'))) markDirty();
      renderBuilder();
      return;
    }
    if (action === 'delete-step') {
      removeTransactionStep(model, index, Number(target.getAttribute('data-step')));
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'add-endpoint') {
      const endpoint = addEndpoint(model, target.getAttribute('data-protocol'));
      selectedEndpoint = model.endpoints.indexOf(endpoint);
      section = 'endpoints';
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'select-endpoint') { selectedEndpoint = index; renderBuilder(); return; }
    if (action === 'delete-endpoint') { deleteEndpoint(index); return; }
    if (action === 'add-connection') {
      const connection = addConnection(model, target.getAttribute('data-kind'));
      selectedConnection = model.connections.indexOf(connection);
      section = 'connections';
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'select-connection') { selectedConnection = index; renderBuilder(); return; }
    if (action === 'delete-connection') { deleteConnection(index); return; }
    if (action === 'add-map-row') {
      const path = target.getAttribute('data-path');
      let object = getByPath(model, path);
      if (!object || typeof object !== 'object') {
        object = {};
        setByPath(model, path, object);
      }
      {
        let key = 'key';
        let n = 1;
        while (Object.prototype.hasOwnProperty.call(object, key)) { n += 1; key = 'key' + n; }
        object[key] = '';
      }
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'delete-map-row') {
      const object = getByPath(model, target.getAttribute('data-path'));
      {
        const keys = Object.keys(object);
        const key = keys[Number(target.getAttribute('data-index'))];
        if (key !== undefined) delete object[key];
      }
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'add-list-row') {
      const list = getByPath(model, target.getAttribute('data-path'));
      list.push('');
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'delete-list-row') {
      const list = getByPath(model, target.getAttribute('data-path'));
      list.splice(Number(target.getAttribute('data-index')), 1);
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'add-extract') {
      const object = getByPath(model, target.getAttribute('data-path'));
      {
        let name = 'var';
        let n = 1;
        while (Object.prototype.hasOwnProperty.call(object, name)) { n += 1; name = 'var' + n; }
        object[name] = { json: '' };
      }
      markDirty();
      renderBuilder();
      return;
    }
    if (action === 'delete-extract') {
      const object = getByPath(model, target.getAttribute('data-path'));
      {
        const key = Object.keys(object)[Number(target.getAttribute('data-index'))];
        if (key !== undefined) delete object[key];
      }
      markDirty();
      renderBuilder();
    }
  }

  function onInput(event) {
    const target = event.target;
    if (target.hasAttribute && target.hasAttribute('data-set')) {
      setFromTarget(target);
      return;
    }
  }

  function onChange(event) {
    const target = event.target;
    if (target.id === 'scenario-import-input') {
      handleImportFile(target);
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-set')) {
      setFromTarget(target);
      const path = target.getAttribute('data-set');
      if (path.endsWith('.action') || path === 'version') {
        renderBuilder();
        return;
      }
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-status-path')) {
      setStatusFromTarget(target);
      return;
    }
    if (target.closest && target.closest('[data-map-path]')) { updateMapFromTarget(target); return; }
    if (target.closest && target.closest('[data-list-path]')) { updateListFromTarget(target); return; }
    if (target.closest && target.closest('[data-extract-path]')) { updateExtractFromTarget(target); return; }
    if (target.hasAttribute && target.hasAttribute('data-rename-endpoint')) { renameEndpointFromTarget(target); return; }
    if (target.hasAttribute && target.hasAttribute('data-step-endpoint')) { updateStepEndpoint(target); return; }
    if (target.hasAttribute && target.hasAttribute('data-sleep-tx')) { updateSleep(target); return; }
    if (target.hasAttribute && target.hasAttribute('data-toggle-sasl')) { toggleSasl(target); }
  }

  function setFromTarget(target) {
    const path = target.getAttribute('data-set');
    let value = target.type === 'checkbox' ? target.checked : target.value;
    if (target.type === 'number') value = value === '' ? 0 : Number(value);
    setByPath(model, path, value);
    markDirty();
  }

  function setStatusFromTarget(target) {
    const path = target.getAttribute('data-status-path');
    const parts = String(target.value || '').split(',').map((part) => part.trim()).filter(Boolean);
    setByPath(model, path, parts.map((part) => Number(part)).filter((number) => Number.isFinite(number)));
    markDirty();
  }

  function updateMapFromTarget(target) {
    const row = target.closest('[data-map-path]');
    const object = getByPath(model, row.getAttribute('data-map-path'));
    const keys = Object.keys(object);
    const key = keys[Number(row.getAttribute('data-map-index'))];
    if (target.hasAttribute('data-map-key')) {
      const next = String(target.value || '').trim();
      if (!next || next === key) return;
      const value = object[key];
      delete object[key];
      object[next] = value;
    } else {
      object[key] = target.value;
    }
    markDirty();
  }

  function updateListFromTarget(target) {
    const row = target.closest('[data-list-path]');
    const list = getByPath(model, row.getAttribute('data-list-path'));
    list[Number(row.getAttribute('data-list-index'))] = target.value;
    markDirty();
  }

  function updateExtractFromTarget(target) {
    const row = target.closest('[data-extract-path]');
    const object = getByPath(model, row.getAttribute('data-extract-path'));
    const key = Object.keys(object)[Number(row.getAttribute('data-extract-index'))];
    const item = object[key];
    if (target.hasAttribute('data-extract-name')) {
      const next = String(target.value || '').trim();
      if (!next || next === key) return;
      delete object[key];
      object[next] = item;
    } else if (target.hasAttribute('data-extract-kind')) {
      const expr = item.json || item.header || item.regex || '';
      object[key] = { [target.value]: expr };
      if (target.value === 'regex') object[key].group = item.group || 0;
      object[key].required = item.required !== false;
    } else if (target.hasAttribute('data-extract-expr')) {
      const kind = item.json !== undefined ? 'json' : item.header !== undefined ? 'header' : 'regex';
      item[kind] = target.value;
      object[key] = item;
    } else if (target.hasAttribute('data-extract-group')) {
      item.group = Number(target.value) || 0;
      object[key] = item;
    } else if (target.hasAttribute('data-extract-required')) {
      item.required = target.checked;
      object[key] = item;
    }
    markDirty();
  }

  function renameEndpointFromTarget(target) {
    const index = Number(target.getAttribute('data-index'));
    const endpoint = model.endpoints[index];
    const next = String(target.value || '').trim();
    if (!next || next === endpoint.name) return;
    renameEndpoint(model, endpoint.name, next);
    markDirty();
    renderBuilder();
  }

  function updateStepEndpoint(target) {
    const tx = Number(target.getAttribute('data-tx'));
    const step = Number(target.getAttribute('data-step'));
    const transaction = model.transactions[tx];
    const old = transaction.steps[step].endpoint;
    transaction.steps[step] = { endpoint: target.value };
    if (old !== target.value) markDirty();
  }

  function updateSleep(target) {
    const tx = Number(target.getAttribute('data-sleep-tx'));
    const step = Number(target.getAttribute('data-sleep-step'));
    const field = target.getAttribute('data-sleep-field');
    const transaction = model.transactions[tx];
    transaction.steps[step].sleep[field] = Number(target.value) || 0;
    markDirty();
  }

  function toggleSasl(target) {
    const index = Number(target.getAttribute('data-index'));
    const connection = model.connections[index];
    if (target.checked) connection.kafka.sasl = { mechanism: 'plain', username: '', password: '' };
    else delete connection.kafka.sasl;
    markDirty();
    renderBuilder();
  }

  function markDirty() {
    dirty = true;
    const badge = qs('#scenario-dirty', container);
    if (badge) {
      badge.textContent = '未保存';
      badge.className = 'badge badge-warn';
    }
  }

  async function leaveToList() {
    if (dirty) {
      const ok = await confirmDialog({ title: '放弃未保存的更改？', message: '返回场景列表会丢失当前未保存的修改。', confirmText: '放弃并返回', danger: true });
      if (!ok) return;
    }
    if (ctx.navigate) ctx.navigate('/scenario');
  }

  async function deleteScenario() {
    const ok = await confirmDialog({ title: '删除场景', message: '确定删除「' + savedScript.name + '」吗？该操作不可撤销。', confirmText: '删除', danger: true });
    if (!ok) return;
    try {
      await api.deleteScript(savedScript.id, { signal });
      if (destroyed) return;
      showToast('场景已删除', 'success');
      if (ctx.navigate) ctx.navigate('/scenario');
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showToast('删除失败：' + error.message, 'error');
    }
  }

  function removeTransactionAndRender(index) {
    removeTransaction(model, index);
    markDirty();
    renderBuilder();
  }

  function addStepFromSelect(index) {
    const select = qs('#add-step-endpoint-' + index, container);
    const name = select.value;
    if (!name) {
      showToast('请先添加并选择接口', 'warn');
      return;
    }
    addTransactionStep(model, index, name);
    markDirty();
    renderBuilder();
  }

  async function deleteEndpoint(index) {
    const endpoint = model.endpoints[index];
    const ok = await confirmDialog({ title: '删除接口', message: '删除「' + (endpoint.name || '未命名') + '」会同时移除事务中的引用。', confirmText: '删除', danger: true });
    if (!ok) return;
    removeEndpoint(model, endpoint.name);
    selectedEndpoint = 0;
    markDirty();
    renderBuilder();
  }

  async function deleteConnection(index) {
    const connection = model.connections[index];
    const ok = await confirmDialog({ title: '删除连接', message: '删除「' + (connection.name || '未命名') + '」会清空引用它的接口连接字段。', confirmText: '删除', danger: true });
    if (!ok) return;
    removeConnection(model, connection.name);
    selectedConnection = 0;
    markDirty();
    renderBuilder();
  }

  function triggerImport() {
    const input = qs('#scenario-import-input', container);
    if (input) input.click();
  }

  async function handleImportFile(input) {
    const file = input.files && input.files[0];
    input.value = '';
    if (!file) return;
    let text;
    try {
      text = await readFileText(file);
    } catch (error) {
      showToast('读取文件失败：' + error.message, 'error');
      return;
    }
    const parsed = parseScenario(text);
    if (parsed.error) {
      showToast(parsed.error, 'error');
      return;
    }
    if (dirty) {
      const ok = await confirmDialog({ title: '导入场景', message: '导入会替换当前未保存的内容，继续吗？', confirmText: '导入', danger: true });
      if (!ok) return;
    }
    pendingScenario = parsed.model;
    if (routeId === 'new') {
      startNew();
    } else if (ctx.navigate) {
      ctx.navigate('/scenario/new');
    }
  }

  async function doSave(runAfter) {
    if (saving) return null;
    clientValidation = validateScenario(model);
    if (clientValidation.errors.length > 0) {
      renderBuilder();
      showToast('请先修正 ' + clientValidation.errors.length + ' 个校验问题', 'warn');
      return null;
    }
    const name = String(model.name).trim();
    saving = true;
    const saveButton = qs('[data-action="save"]', container);
    setBusy(saveButton, true, '保存中…');
    let result = null;
    try {
      const payload = { name, type: 'yaml', content: serializeScenario(model) };
      const script = savedScript
        ? await api.updateScript(savedScript.id, payload, { signal })
        : await api.createScript(payload, { signal });
      if (!destroyed) {
        savedScript = script;
        model.name = script.name;
        dirty = false;
        serverValidation = { valid: true, errors: [], warnings: [] };
        renderBuilder();
        showToast('场景已保存', 'success');
        if (runAfter) {
          if (ctx.navigate) ctx.navigate('/?script=' + encodeURIComponent(script.id));
        } else if (routeId !== script.id && ctx.navigate) {
          ctx.navigate('/scenario/' + encodeURIComponent(script.id), { replace: true });
        }
        result = script;
      }
    } catch (error) {
      if (!error || error.name !== 'AbortError') applyApiError(error);
    }
    saving = false;
    setBusy(saveButton, false);
    return result;
  }

  async function doValidate() {
    clientValidation = validateScenario(model);
    if (clientValidation.errors.length > 0) {
      renderBuilder();
      showToast('客户端校验发现 ' + clientValidation.errors.length + ' 个问题', 'warn');
      return;
    }
    try {
      const result = await api.validateScript({ type: 'yaml', content: serializeScenario(model) }, { signal });
      if (destroyed) return;
      serverValidation = result;
      renderBuilder();
      if (result && result.valid) showToast('服务端校验通过', 'success');
      else showToast('服务端校验失败', 'warn');
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showToast('校验请求失败：' + error.message, 'error');
    }
  }

  function applyApiError(error) {
    if (error instanceof ApiError && error.payload && error.payload.error && error.payload.error.details) {
      const details = error.payload.error.details;
      if (details && Array.isArray(details.errors)) {
        serverValidation = details;
        renderBuilder();
      }
    }
    showToast('保存失败：' + error.message, 'error');
  }

  function getByPath(root, path) {
    const parts = String(path).split('.');
    let node = root;
    for (const part of parts) {
      node = node[part];
    }
    return node;
  }

  function setByPath(root, path, value) {
    const parts = String(path).split('.');
    let node = root;
    for (let i = 0; i < parts.length - 1; i += 1) node = node[parts[i]];
    node[parts[parts.length - 1]] = value;
  }
}
