// #/ - run configuration page: system info, script picker, load options and
// POST /runs. Redirects to the live dashboard on success.

import { api, ApiError } from '../api.js';
import { buildRunConfig, initialRunFormValues, randomSeed } from '../config-form.js';
import {
  escapeHTML,
  html,
  mount,
  qs,
  showError,
  showLoading,
  showToast,
  setBusy,
} from '../dom.js';
import {
  fmtBool,
  fmtInt,
  fmtNum,
  fmtScriptType,
  fmtStatus,
  fmtText,
  statusTone,
} from '../format.js';
import { statusBadge, typeBadge } from '../views.js';

function extractPreflight(system) {
  if (!system) return { warnings: [], available: false, fromActive: false };
  for (const key of ['preflight', 'preflight_warnings', 'warnings']) {
    if (Array.isArray(system[key])) {
      return {
        warnings: system[key].filter((item) => item && (item.message || item.code)),
        available: true,
        fromActive: false,
      };
    }
  }
  if (system.active && Array.isArray(system.active.preflight)) {
    return {
      warnings: system.active.preflight.filter((item) => item && (item.message || item.code)),
      available: true,
      fromActive: true,
    };
  }
  return { warnings: [], available: false, fromActive: false };
}

function renderActiveBanner(active) {
  if (!active || !active.run_id) return '';
  return html`
    <div class="banner banner-warn">
      <div class="banner-body">
        <strong>已有压测正在运行</strong>
        <span>同一进程只允许一个活动运行。当前运行：${fmtText(active.name, active.run_id)}（${fmtStatus(active.status)}）</span>
      </div>
      <a class="btn btn-warn btn-sm" href="#/runs/${encodeURIComponent(active.run_id)}">打开实时看板</a>
    </div>`;
}

function renderPreflightMarkup(system) {
  const result = extractPreflight(system);
  const warnings = result.warnings;
  if (!system) {
    return html`<div class="empty-inline">系统信息不可用，无法执行预检。</div>`;
  }
  if (!result.available) {
    return html`<div class="empty-inline muted">系统接口未返回预检数据；启动后可在实时看板的快照中查看预检警告。</div>`;
  }
  if (warnings.length === 0) {
    return html`<div class="empty-inline muted">预检未发现问题。警告不会阻止启动。</div>`;
  }
  return html`
    <ul class="warning-list">
      ${warnings.map((warning) => {
        const level = String(warning.level || 'warn').toLowerCase();
        const tone = level === 'error' || level === 'critical' ? 'danger' : level === 'info' ? 'info' : 'warn';
        return html`
          <li class="warning-item warning-${tone}">
            <span class="badge badge-${tone}">${tone === 'danger' ? '错误' : tone === 'info' ? '提示' : '警告'}</span>
            <span>${fmtText(warning.message || warning.code)}</span>
            ${warning.code ? html`<span class="warning-code mono">${warning.code}</span>` : ''}
          </li>`;
      })}
    </ul>`;
}

function renderResourceInfo(system) {
  if (!system) return html`<div class="empty-inline">暂无资源信息</div>`;
  const limits = system.limits && typeof system.limits === 'object' ? Object.entries(system.limits) : [];
  return html`
    <dl class="kv-list">
      <div class="kv-row"><dt>主机名</dt><dd class="mono">${fmtText(system.hostname)}</dd></div>
      <div class="kv-row"><dt>操作系统</dt><dd class="mono">${fmtText(system.os)} / ${fmtText(system.arch)}</dd></div>
      <div class="kv-row"><dt>CPU</dt><dd class="mono">${fmtInt(system.cpus)} 核</dd></div>
      <div class="kv-row"><dt>内存</dt><dd class="mono">${system.memory_mb ? fmtInt(system.memory_mb) + ' MB' : '—'}</dd></div>
      <div class="kv-row"><dt>Go 版本</dt><dd class="mono">${fmtText(system.go_version)}</dd></div>
      ${limits.map(([key, value]) => html`
        <div class="kv-row"><dt>${key}</dt><dd class="mono">${value}</dd></div>`)}
    </dl>
    ${
      system.max_script_bytes
        ? html`<p class="help">脚本大小上限：${fmtInt(system.max_script_bytes)} 字节</p>`
        : ''
    }`;
}

function renderDefaultsInfo(system) {
  const defaults = system && system.defaults ? system.defaults : {};
  const http = defaults.http || {};
  const think = defaults.think_time_ms;
  return html`
    <dl class="kv-list">
      <div class="kv-row"><dt>并发用户</dt><dd class="mono">${fmtInt(defaults.users)}</dd></div>
      <div class="kv-row"><dt>启动速率</dt><dd class="mono">${fmtNum(defaults.spawn_rate, 1)} VU/s</dd></div>
      <div class="kv-row"><dt>持续时间</dt><dd class="mono">${fmtInt(defaults.duration_seconds)} s</dd></div>
      <div class="kv-row"><dt>请求超时</dt><dd class="mono">${fmtInt(http.timeout_ms)} ms</dd></div>
      <div class="kv-row"><dt>连接超时</dt><dd class="mono">${fmtInt(http.connect_timeout_ms)} ms</dd></div>
      <div class="kv-row"><dt>跟随重定向</dt><dd class="mono">${fmtBool(http.follow_redirects)}</dd></div>
      <div class="kv-row"><dt>HTTP/2</dt><dd class="mono">${fmtBool(http.http2)}</dd></div>
      <div class="kv-row"><dt>默认思考时间</dt><dd class="mono">${think ? fmtInt(think.min_ms) + ' – ' + fmtInt(think.max_ms) + ' ms' : '脚本内定义'}</dd></div>
    </dl>`;
}

export function homePage(container, ctx) {
  const signal = ctx.signal;
  let destroyed = false;
  let initialValues = initialRunFormValues(null);
  let scriptsCache = [];
  let systemCache = null;

  showLoading(container, '正在读取系统信息…');
  load();

  async function load() {
    if (destroyed) return;
    showLoading(container, '正在读取系统信息…');
    const results = await Promise.allSettled([
      api.system({ signal }),
      api.scripts({ limit: 200 }, { signal }),
    ]);
    if (destroyed || signal.aborted) return;
    const systemResult = results[0];
    const scriptsResult = results[1];
    if (systemResult.status === 'rejected' && scriptsResult.status === 'rejected') {
      const reason = systemResult.reason;
      if (reason && reason.name === 'AbortError') return;
      showError(container, reason, load);
      return;
    }
    const system = systemResult.status === 'fulfilled' ? systemResult.value : null;
    const scriptsPayload = scriptsResult.status === 'fulfilled' ? scriptsResult.value : null;
    const scripts = scriptsPayload && Array.isArray(scriptsPayload.items) ? scriptsPayload.items : [];
    const failures = [];
    if (systemResult.status === 'rejected') failures.push('系统信息：' + (systemResult.reason && systemResult.reason.message ? systemResult.reason.message : '加载失败'));
    if (scriptsResult.status === 'rejected') failures.push('脚本列表：' + (scriptsResult.reason && scriptsResult.reason.message ? scriptsResult.reason.message : '加载失败'));
    render(system, scripts, failures);
  }

  function bind(scripts) {
    const form = qs('#run-form', container);
    if (!form) return;
    const thinkToggle = qs('#f-think-enabled', container);
    const thinkGrid = qs('#think-grid', container);
    const errorsBox = qs('#form-errors', container);
    const scriptSelect = qs('#f-script', container);
    const scriptHint = qs('#script-hint', container);
    const conflictBox = qs('#active-conflict', container);

    const updateScriptHint = () => {
      const selected = scripts.find((item) => item.id === scriptSelect.value);
      if (scriptHint) {
        scriptHint.textContent = selected
          ? '已选择：' + selected.name + ' · ' + fmtScriptType(selected.type) + ' · 更新于 ' + fmtText(selected.updated_at).slice(0, 19).replace('T', ' ')
          : '请选择要运行的脚本；如果列表为空，请先到脚本管理创建。';
      }
    };

    const updateThinkVisibility = () => {
      if (thinkGrid) thinkGrid.hidden = !thinkToggle.checked;
    };

    const showFormErrors = (errors) => {
      if (!errorsBox) return;
      if (!errors || errors.length === 0) {
        errorsBox.hidden = true;
        errorsBox.innerHTML = '';
        return;
      }
      errorsBox.innerHTML = String(
        html`<ul>${errors.map((message) => html`<li>${message}</li>`)}</ul>`,
      );
      errorsBox.hidden = false;
    };

    const showConflict = async (message) => {
      if (!conflictBox) return;
      let activeId = '';
      try {
        const active = await api.activeRun({ signal });
        if (active && active.run_id) activeId = active.run_id;
      } catch (error) {
        /* ignore */
      }
      if (destroyed) return;
      conflictBox.innerHTML = String(
        html`
          <div class="banner-body">
            <strong>启动失败：${message}</strong>
            <span>同一进程只允许一个活动运行，请先停止或中止当前运行。</span>
          </div>
          ${activeId ? html`<a class="btn btn-warn btn-sm" href="#/runs/${encodeURIComponent(activeId)}">查看当前运行</a>` : ''}`,
      );
      conflictBox.hidden = false;
    };

    thinkToggle.addEventListener('change', updateThinkVisibility);
    scriptSelect.addEventListener('change', updateScriptHint);
    updateScriptHint();
    updateThinkVisibility();

    const randomButton = qs('#btn-random-seed', container);
    if (randomButton) {
      randomButton.addEventListener('click', () => {
        const seedInput = qs('#f-seed', container);
        if (seedInput) seedInput.value = randomSeed();
      });
    }

    const resetButton = qs('#btn-reset', container);
    if (resetButton) {
      resetButton.addEventListener('click', () => {
        applyValues(initialValues);
        showFormErrors([]);
        if (conflictBox) conflictBox.hidden = true;
        showToast('已恢复默认值', 'info');
      });
    }

    const refreshButton = qs('#btn-refresh-scripts', container);
    if (refreshButton) {
      refreshButton.addEventListener('click', async () => {
        setBusy(refreshButton, true, '刷新中…');
        try {
          const payload = await api.scripts({ limit: 200 }, { signal });
          if (destroyed) return;
          const items = payload && Array.isArray(payload.items) ? payload.items : [];
          scripts = items;
          scriptsCache = items;
          const previous = scriptSelect.value;
          renderScriptOptions(scriptSelect, items, previous);
          const hintNode = qs('#script-hint', container);
          if (hintNode) hintNode.textContent = items.length ? '脚本列表已刷新' : '暂无脚本，请先创建脚本。';
          showToast('脚本列表已刷新', 'success');
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          showToast('刷新脚本失败：' + (error.message || '未知错误'), 'error');
        } finally {
          setBusy(refreshButton, false);
        }
      });
    }

    form.addEventListener('submit', async (event) => {
      event.preventDefault();
      if (conflictBox) conflictBox.hidden = true;
      const values = readValues();
      const built = buildRunConfig(values);
      if (built.errors.length > 0) {
        showFormErrors(built.errors);
        showToast('请检查配置：' + built.errors[0], 'warn');
        return;
      }
      showFormErrors([]);
      const startButton = qs('#btn-start', container);
      setBusy(startButton, true, '启动中…');
      try {
        const snapshot = await api.startRun(built.config, { signal });
        if (destroyed) return;
        const runId = snapshot && snapshot.run_id ? snapshot.run_id : '';
        showToast('压测已启动', 'success');
        if (runId) ctx.navigate('/runs/' + encodeURIComponent(runId));
        else ctx.navigate('/history');
      } catch (error) {
        if (error && error.name === 'AbortError') return;
        if (error instanceof ApiError && error.status === 409) {
          await showConflict(error.message || '已有运行在进行中');
          showToast('已有运行进行中', 'warn');
        } else {
          showFormErrors(['启动失败：' + (error.message || '未知错误')]);
          showToast('启动失败：' + (error.message || '未知错误'), 'error');
        }
      } finally {
        setBusy(startButton, false);
      }
    });

    return { scripts, form };
  }

  function readValues() {
    const get = (selector) => {
      const el = qs(selector, container);
      return el ? el.value : '';
    };
    const checked = (selector) => {
      const el = qs(selector, container);
      return el ? el.checked : false;
    };
    return {
      name: get('#f-name'),
      scriptId: get('#f-script'),
      baseUrl: get('#f-base-url'),
      users: get('#f-users'),
      spawnRate: get('#f-spawn-rate'),
      durationSeconds: get('#f-duration'),
      thinkEnabled: checked('#f-think-enabled'),
      thinkMin: get('#f-think-min'),
      thinkMax: get('#f-think-max'),
      timeoutMs: get('#f-timeout'),
      connectTimeoutMs: get('#f-connect-timeout'),
      maxConns: get('#f-max-conns'),
      followRedirects: checked('#f-follow'),
      http2: checked('#f-http2'),
      tlsSkip: checked('#f-tls'),
      headersText: get('#f-headers'),
      variablesText: get('#f-variables'),
      seed: get('#f-seed'),
    };
  }

  function applyValues(values) {
    const set = (selector, value) => {
      const el = qs(selector, container);
      if (!el) return;
      if (el.type === 'checkbox') el.checked = Boolean(value);
      else el.value = value === null || value === undefined ? '' : String(value);
    };
    set('#f-name', values.name);
    set('#f-script', values.scriptId);
    set('#f-base-url', values.baseUrl);
    set('#f-users', values.users);
    set('#f-spawn-rate', values.spawnRate);
    set('#f-duration', values.durationSeconds);
    set('#f-think-enabled', values.thinkEnabled);
    set('#f-think-min', values.thinkMin);
    set('#f-think-max', values.thinkMax);
    set('#f-timeout', values.timeoutMs);
    set('#f-connect-timeout', values.connectTimeoutMs);
    set('#f-max-conns', values.maxConns);
    set('#f-follow', values.followRedirects);
    set('#f-http2', values.http2);
    set('#f-tls', values.tlsSkip);
    set('#f-headers', values.headersText);
    set('#f-variables', values.variablesText);
    set('#f-seed', values.seed);
    const thinkGrid = qs('#think-grid', container);
    if (thinkGrid) thinkGrid.hidden = !values.thinkEnabled;
  }

  function renderScriptOptions(select, scripts, selectedId) {
    if (!select) return;
    select.innerHTML = String(
      html`
        ${
          scripts.length === 0
            ? html`<option value="">（暂无脚本，请先创建）</option>`
            : scripts.map(
                (item) => html`<option value="${item.id}">${item.name} · ${fmtScriptType(item.type)}</option>`,
              )
        }`,
    );
    if (selectedId && scripts.some((item) => item.id === selectedId)) select.value = selectedId;
    else if (scripts.length > 0) select.value = scripts[0].id;
  }

  function render(system, scripts, failures) {
    systemCache = system;
    scriptsCache = scripts;
    initialValues = initialRunFormValues(system && system.defaults);
    initialValues.scriptId = scripts.length > 0 ? scripts[0].id : '';
    const active = system && system.active ? system.active : null;
    const systemUnavailable = !system;

    mount(
      container,
      html`
        <div class="page config-page">
          <div class="page-head">
            <div>
              <h1>压测配置</h1>
              <p class="page-sub">选择脚本、配置负载与 HTTP 选项，然后启动一次压测。</p>
            </div>
            <div class="page-head-actions">
              <a class="btn btn-ghost" href="#/scripts">脚本管理</a>
              <a class="btn btn-ghost" href="#/history">历史记录</a>
            </div>
          </div>

          ${failures.map((failure) => html`<div class="banner banner-warn"><span>${failure}</span></div>`)}
          ${renderActiveBanner(active)}

          <div class="layout-2col">
            <section class="card">
              <header class="card-head">
                <h2>运行配置</h2>
                <span class="card-head-hint">所有选项最终转换为 POST /api/v1/runs 的 RunConfig</span>
              </header>
              <form id="run-form" class="form" novalidate>
                <div class="banner banner-danger" id="active-conflict" hidden></div>
                <div class="form-errors" id="form-errors" hidden></div>

                <div class="form-grid">
                  <div class="field span-2">
                    <label for="f-name">运行名称 <span class="muted">（可选）</span></label>
                    <input id="f-name" name="name" maxlength="120" autocomplete="off" placeholder="例如：首页读压测 - 100VU">
                  </div>

                  <div class="field span-2">
                    <label for="f-script">脚本 <span class="req">*</span></label>
                    <div class="input-row">
                      <select id="f-script" name="scriptId" class="grow"></select>
                      <button type="button" class="btn btn-ghost btn-sm" id="btn-refresh-scripts">刷新</button>
                      <a class="btn btn-ghost btn-sm" href="#/scripts/new">新建脚本</a>
                    </div>
                    <p class="help" id="script-hint"></p>
                  </div>

                  <div class="field span-2">
                    <label for="f-base-url">目标 base_url</label>
                    <input id="f-base-url" name="baseUrl" spellcheck="false" autocomplete="off" placeholder="http://localhost:8080">
                    <p class="help">场景/脚本使用相对路径时必填；留空则沿用脚本中定义的地址。</p>
                  </div>

                  <div class="field">
                    <label for="f-users">并发用户 users</label>
                    <input id="f-users" name="users" type="number" min="1" step="1">
                    <p class="help">1 – 1,000,000</p>
                  </div>
                  <div class="field">
                    <label for="f-spawn-rate">启动速率 spawn_rate（VU/s）</label>
                    <input id="f-spawn-rate" name="spawnRate" type="number" min="0.1" step="0.1">
                    <p class="help">每秒生成的虚拟用户数</p>
                  </div>
                  <div class="field">
                    <label for="f-duration">持续时间 duration_seconds</label>
                    <input id="f-duration" name="durationSeconds" type="number" min="0" step="1">
                    <p class="help">0 表示手动停止，最长 14400 秒</p>
                  </div>
                  <div class="field">
                    <label for="f-seed">随机种子 seed</label>
                    <div class="input-row">
                      <input id="f-seed" name="seed" inputmode="numeric" autocomplete="off" placeholder="留空自动生成" class="grow">
                      <button type="button" class="btn btn-ghost btn-sm" id="btn-random-seed">随机</button>
                    </div>
                    <p class="help">相同脚本 + 配置 + seed 可复现运行</p>
                  </div>
                </div>

                <div class="check-row">
                  <label class="check"><input type="checkbox" id="f-think-enabled"> 覆盖思考时间</label>
                  <span class="help">启用后覆盖脚本内的 wait_min / wait_max</span>
                </div>
                <div class="form-grid" id="think-grid" hidden>
                  <div class="field">
                    <label for="f-think-min">思考时间最小（ms）</label>
                    <input id="f-think-min" type="number" min="0" step="1">
                  </div>
                  <div class="field">
                    <label for="f-think-max">思考时间最大（ms）</label>
                    <input id="f-think-max" type="number" min="0" step="1">
                  </div>
                </div>

                <details class="advanced">
                  <summary>高级 HTTP 选项</summary>
                  <div class="form-grid">
                    <div class="field">
                      <label for="f-timeout">请求超时 timeout_ms</label>
                      <input id="f-timeout" type="number" min="100" step="100">
                    </div>
                    <div class="field">
                      <label for="f-connect-timeout">连接超时 connect_timeout_ms</label>
                      <input id="f-connect-timeout" type="number" min="100" step="100">
                    </div>
                    <div class="field">
                      <label for="f-max-conns">每主机最大连接 max_conns_per_host</label>
                      <input id="f-max-conns" type="number" min="1" step="1" placeholder="留空 = users">
                    </div>
                    <div class="field span-2 check-stack">
                      <label class="check"><input type="checkbox" id="f-follow"> 跟随重定向 follow_redirects</label>
                      <label class="check"><input type="checkbox" id="f-http2"> 启用 HTTP/2</label>
                      <label class="check"><input type="checkbox" id="f-tls"> 跳过 TLS 证书校验 <span class="badge badge-warn">不安全</span></label>
                    </div>
                    <div class="field span-2">
                      <label for="f-headers">自定义 Headers（JSON 对象）</label>
                      <textarea id="f-headers" rows="4" spellcheck="false" placeholder='{"X-Token": "abc"}'></textarea>
                      <p class="help">例如 {"Authorization": "Bearer ..."}；敏感 header 在服务端会被脱敏存储。</p>
                    </div>
                  </div>
                </details>

                <details class="advanced">
                  <summary>变量 variables</summary>
                  <div class="field">
                    <textarea id="f-variables" rows="4" spellcheck="false" placeholder="host=example.com&#10;token=abc"></textarea>
                    <p class="help">每行一个 key=value；# 开头的行会被忽略。</p>
                  </div>
                </details>

                <div class="form-actions">
                  <button type="submit" class="btn btn-primary" id="btn-start">启动压测</button>
                  <button type="button" class="btn btn-ghost" id="btn-reset">重置默认值</button>
                  <span class="muted">启动后同一进程内只能存在一个运行。</span>
                </div>
              </form>
            </section>

            <aside class="side-column">
              <section class="card">
                <header class="card-head"><h2>系统资源</h2></header>
                ${renderResourceInfo(system)}
              </section>
              <section class="card">
                <header class="card-head"><h2>预检</h2><span class="card-head-hint">不阻止运行</span></header>
                ${renderPreflightMarkup(system)}
              </section>
              <section class="card">
                <header class="card-head"><h2>默认值</h2></header>
                ${renderDefaultsInfo(system)}
              </section>
            </aside>
          </div>
        </div>`,
    );

    if (systemUnavailable) {
      const formErrors = qs('#form-errors', container);
      if (formErrors) {
        formErrors.hidden = false;
        formErrors.innerHTML = String(
          html`<ul><li>系统接口不可用，表单使用内置默认值；启动前请确认参数。</li></ul>`,
        );
      }
    }

    renderScriptOptions(qs('#f-script', container), scripts, initialValues.scriptId);
    applyValues(initialValues);
    bind(scripts);
  }

  return () => {
    destroyed = true;
  };
}
