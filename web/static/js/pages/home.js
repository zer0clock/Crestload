// #/ — overview: launch a run, watch the generator host and recent runs.

import { api, ApiError } from '../api.js';
import { buildRunConfig, initialRunFormValues, randomSeed } from '../config-form.js';
import { hostRows } from '../chart-data.js';
import { ChartGroup, LineChart } from '../chart.js';
import {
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
  fmtDuration,
  fmtInt,
  fmtMB,
  fmtMount,
  fmtNum,
  fmtPct,
  fmtPctShort,
  fmtRelative,
  fmtScriptType,
  fmtStatus,
  fmtText,
  fmtUptime,
  statusTone,
} from '../format.js';
import { icon } from '../icons.js';
import { statusBadge, typeBadge } from '../views.js';

const HOST_POLL_MS = 3000;

export function homePage(container, ctx) {
  const signal = ctx.signal;
  let destroyed = false;
  let hostTimer = null;
  let hostReady = false;
  let hostCharts = null;
  let hostData = null;
  let scripts = [];
  let system = null;
  let initialValues = initialRunFormValues(null);
  let lastHostError = null;

  showLoading(container, '正在加载概览…');
  load();

  async function load() {
    const results = await Promise.allSettled([
      api.system({ signal }),
      api.scripts({ limit: 200 }, { signal }),
      api.runs({ limit: 8 }, { signal }),
      api.host(60, { signal }),
    ]);
    if (destroyed || signal.aborted) return;
    const systemResult = results[0];
    const scriptsResult = results[1];
    const runsResult = results[2];
    const hostResult = results[3];
    if (systemResult.status === 'rejected' && scriptsResult.status === 'rejected' && runsResult.status === 'rejected') {
      const reason = systemResult.reason;
      if (reason && reason.name === 'AbortError') return;
      showError(container, reason, load);
      return;
    }
    system = systemResult.status === 'fulfilled' ? systemResult.value : null;
    scripts = scriptsResult.status === 'fulfilled' && scriptsResult.value && Array.isArray(scriptsResult.value.items)
      ? scriptsResult.value.items
      : [];
    const runs = runsResult.status === 'fulfilled' && runsResult.value && Array.isArray(runsResult.value.items)
      ? runsResult.value.items
      : [];
    hostData = hostResult.status === 'fulfilled' ? hostResult.value : null;
    lastHostError = hostResult.status === 'rejected' ? hostResult.reason : null;

    initialValues = initialRunFormValues(system && system.defaults);
    initialValues.scriptId = scripts.length ? scripts[0].id : '';
    const wantedScript = ctx.query.get('script') || '';
    if (wantedScript) {
      const match = scripts.find((item) => item && item.id === wantedScript);
      if (match) initialValues.scriptId = match.id;
    }

    render(system, scripts, runs);
    if (!destroyed) {
      bindForm(scripts);
      applyValues(initialValues);
      startHostPolling();
    }
  }

  function render(systemInfo, scriptList, runs) {
    const active = systemInfo && systemInfo.active ? systemInfo.active : null;
    const failures = [];
    if (!systemInfo) failures.push('系统信息不可用，表单使用内置默认值');
    if (scriptList.length === 0) failures.push('还没有脚本，请先在「脚本」页创建');

    mount(
      container,
      html`
        <div class="page page-home">
          <div class="page-head">
            <div>
              <h1>概览</h1>
              <p class="page-sub">配置并启动一次压测，同时观察压测机自身的资源水位，避免把压测机瓶颈误判为服务端瓶颈。</p>
            </div>
            <div class="page-head-actions">
              <a class="btn btn-ghost" href="#/scripts">${icon('scripts', 16)} 脚本管理</a>
              <a class="btn btn-ghost" href="#/history">${icon('history', 16)} 历史记录</a>
            </div>
          </div>

          ${active ? html`
            <div class="banner banner-warn">
              <div class="banner-body">
                <strong>已有压测正在运行</strong>
                <span>当前运行：${fmtText(active.name, active.run_id)}（${fmtStatus(active.status)}）· 同一进程只允许一个活动运行</span>
              </div>
              <a class="btn btn-warn btn-sm" href="#/runs/${encodeURIComponent(active.run_id)}">打开实时看板</a>
            </div>` : ''}

          ${failures.map((failure) => html`<div class="banner banner-info"><span>${failure}</span></div>`)}

          <div class="home-layout">
            <section class="card config-card">
              <header class="card-head">
                <div>
                  <h2>新建压测</h2>
                  <span class="card-head-hint">转换为 POST /api/v1/runs 的 RunConfig</span>
                </div>
                <span class="badge badge-muted">单活动运行</span>
              </header>
              <form id="run-form" class="form" novalidate>
                <div class="banner banner-danger banner-compact" id="active-conflict" hidden></div>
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
                    <label for="f-base-url">目标 base_url（HTTP）</label>
                    <input id="f-base-url" name="baseUrl" spellcheck="false" autocomplete="off" placeholder="http://localhost:8080">
                    <p class="help">脚本使用相对路径时必填；留空沿用脚本内定义的地址。</p>
                  </div>
                  <div class="field span-2">
                    <label for="f-ws-base-url">目标 ws_base_url（WebSocket）</label>
                    <input id="f-ws-base-url" name="wsBaseUrl" spellcheck="false" autocomplete="off" placeholder="ws://localhost:8080">
                    <p class="help">设置后覆盖脚本内 WebSocket 地址的 origin（scheme/host/port），path/query 仍取脚本；留空保持原样。</p>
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
                    <label for="f-duration">持续时间 duration（秒）</label>
                    <input id="f-duration" name="durationSeconds" type="number" min="0" step="1">
                    <p class="help">0 表示手动停止，最长 14400 秒</p>
                  </div>
                  <div class="field">
                    <label for="f-seed">随机种子 seed</label>
                    <div class="input-row">
                      <input id="f-seed" name="seed" inputmode="numeric" autocomplete="off" placeholder="留空自动生成" class="grow">
                      <button type="button" class="btn btn-ghost btn-sm" id="btn-random-seed">随机</button>
                    </div>
                    <p class="help">相同脚本 + 配置 + seed 可复现</p>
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
                      <textarea id="f-headers" rows="3" spellcheck="false" placeholder='{"X-Token": "abc"}'></textarea>
                      <p class="help">敏感 header 在服务端会被脱敏存储。</p>
                    </div>
                  </div>
                </details>

                <details class="advanced">
                  <summary>变量 variables</summary>
                  <div class="field">
                    <textarea id="f-variables" rows="3" spellcheck="false" placeholder="host=example.com&#10;token=abc"></textarea>
                    <p class="help">每行一个 key=value；# 开头的行会被忽略。</p>
                  </div>
                </details>

                <details class="advanced">
                  <summary>阈值 thresholds（门禁）</summary>
                  <div class="form-grid">
                    <div class="field span-2">
                      <label for="f-thresholds">每条一行：stat op value [abort]</label>
                      <textarea id="f-thresholds" rows="3" spellcheck="false" placeholder="latency_request_p95 &lt; 300&#10;failure_rate &lt;= 0.01 abort"></textarea>
                      <p class="help">全局统计量：qps / tps / failure_rate / latency_request_p95 / latency_transaction_p99 等；带作用域写成 request:name.p95 &lt; 300 或 transaction:checkout.p95 &lt; 500。</p>
                    </div>
                    <div class="field">
                      <label for="f-warmup">预热 warmup_seconds</label>
                      <input id="f-warmup" type="number" min="0" step="1" placeholder="0">
                      <p class="help">排除开头若干秒，用于稳定状态视图。</p>
                    </div>
                  </div>
                </details>

                <details class="advanced">
                  <summary>负载模型 profile（可选）</summary>
                  <div class="form-grid">
                    <div class="field">
                      <label for="f-executor">执行器 executor</label>
                      <select id="f-executor">
                        <option value="">使用 users/spawn_rate/duration</option>
                        <option value="constant-vus">constant-vus</option>
                        <option value="ramping-vus">ramping-vus</option>
                        <option value="constant-arrival-rate">constant-arrival-rate</option>
                        <option value="ramping-arrival-rate">ramping-arrival-rate</option>
                      </select>
                    </div>
                    <div class="field span-2">
                      <label for="f-stages">阶段 stages（target,duration_seconds 每行一个）</label>
                      <textarea id="f-stages" rows="3" spellcheck="false" placeholder="5,60&#10;20,120&#10;0,30"></textarea>
                      <p class="help">VU 执行器 target 为并发数；到达率执行器 target 为每秒迭代数（支持小数）。</p>
                    </div>
                    <div class="field">
                      <label for="f-prealloc">预分配 VU pre_allocated_vus</label>
                      <input id="f-prealloc" type="number" min="1" step="1" placeholder="仅到达率模型">
                    </div>
                    <div class="field">
                      <label for="f-graceful">优雅停止 graceful_stop_seconds</label>
                      <input id="f-graceful" type="number" min="0" step="1" placeholder="默认 30">
                    </div>
                  </div>
                </details>

                <div class="form-actions">
                  <button type="submit" class="btn btn-primary btn-lg" id="btn-start">${icon('play', 16)} 启动压测</button>
                  <button type="button" class="btn btn-ghost" id="btn-reset">重置默认值</button>
                  <span class="muted">启动后同一进程内只能存在一个运行。</span>
                </div>
              </form>
            </section>

            <aside class="home-side">
              <section class="card host-card" id="home-host-card">
                ${renderHostCardShell(hostData, lastHostError)}
              </section>
            </aside>
          </div>

          <section class="card recent-card">
            <header class="card-head">
              <div>
                <h2>最近运行</h2>
                <span class="card-head-hint">最近 8 条运行记录</span>
              </div>
              <a class="btn btn-ghost btn-sm" href="#/history">查看全部</a>
            </header>
            <div id="recent-runs">${renderRecentRuns(runs)}</div>
          </section>
        </div>`,
    );

    const systemUnavailable = !systemInfo;
    if (systemUnavailable) {
      const box = qs('#form-errors', container);
      if (box) {
        box.hidden = false;
        box.innerHTML = String(html`<ul><li>系统接口不可用，表单使用内置默认值；启动前请确认参数。</li></ul>`);
      }
    }

    renderScriptOptions(qs('#f-script', container), scripts, initialValues.scriptId);
    applyValues(initialValues);
    if (!systemInfo && scriptList.length === 0) {
      const startBtn = qs('#btn-start', container);
      if (startBtn) startBtn.disabled = true;
    }

    // Charts are created after the host card markup is in the DOM.
    mountHostCharts(hostData, lastHostError);
  }

  function renderHostCardShell(host, error) {
    if (error || !host) {
      return html`
        <header class="card-head">
          <div>
            <h2>压测机实时</h2>
            <span class="card-head-hint">GET /host?window=60 · 每 3 秒刷新</span>
          </div>
          <span class="badge badge-muted">离线</span>
        </header>
        <div class="host-unavailable">
          <p class="state-title">压测机监控暂不可用</p>
          <p class="state-detail">${error ? error.message : '等待首个采样点…'}</p>
          <p class="help">后端 host API 就绪后会自动恢复。</p>
        </div>`;
    }
    return renderHostCardMarkup(host);
  }

  function renderHostCardMarkup(host) {
    const current = host.current || {};
    const environment = host.environment || {};
    const cpu = current.cpu || {};
    const memory = current.memory || {};
    const dataDisk = current.data_disk || {};
    const processInfo = current.process || {};
    return html`
      <header class="card-head">
        <div>
          <h2>压测机实时</h2>
          <span class="card-head-hint">GET /host?window=60 · 每 3 秒刷新</span>
        </div>
        <span id="host-health">${healthPill(current.health)}</span>
      </header>
      <div class="host-id">
        <span class="host-id-name">${icon('host', 16)} ${fmtText(environment.hostname, '本机')}</span>
        <span class="host-id-os">${fmtText(environment.os, '')} ${fmtText(environment.arch, '')}</span>
      </div>
      <div class="mini-chart-grid">
        <div class="mini-chart">
          <div class="mini-chart-head">
            <span class="mini-label">CPU</span>
            <b class="mini-value" id="home-cpu-value">${fmtPctShort(cpu.total)}</b>
          </div>
          <div class="chart-canvas mini-canvas" id="home-cpu-chart" role="img" aria-label="CPU 使用率趋势"></div>
        </div>
        <div class="mini-chart">
          <div class="mini-chart-head">
            <span class="mini-label">内存</span>
            <b class="mini-value" id="home-mem-value">${fmtPctShort(memory.used_percent)}</b>
          </div>
          <div class="chart-canvas mini-canvas" id="home-mem-chart" role="img" aria-label="内存使用率趋势"></div>
        </div>
      </div>
      <dl class="kv-list compact host-meta">
        <div class="kv-row"><dt>CPU</dt><dd class="mono">${fmtText(environment.cpu_model, '—')} · ${fmtInt(environment.cpus ?? environment.cpu_cores)} 核</dd></div>
        <div class="kv-row"><dt>内存</dt><dd class="mono">${fmtMB(memory.used_mb)} / ${fmtMB(memory.total_mb)}</dd></div>
        <div class="kv-row"><dt>数据盘</dt><dd class="mono" title="${fmtText(dataDisk.mount, '')}">${fmtMount(dataDisk.mount)} · ${fmtPctShort(dataDisk.used_percent)} 已用</dd></div>
        <div class="kv-row"><dt>进程 RSS</dt><dd class="mono">${fmtMB(processInfo.rss_mb)} · ${fmtInt(processInfo.goroutines)} goroutines</dd></div>
        <div class="kv-row"><dt>Uptime</dt><dd class="mono">${fmtUptime(environment.uptime_seconds)}</dd></div>
        <div class="kv-row"><dt>采样</dt><dd class="mono" id="home-host-sampled">${fmtRelative(current.sampled_at)}</dd></div>
      </dl>
      <a class="host-more" href="#/host">查看压测机详情 ${icon('arrowRight', 14)}</a>`;
  }

  function healthPill(state) {
    const tone = state === 'critical' ? 'danger' : state === 'warn' ? 'warn' : state === 'ok' ? 'ok' : 'muted';
    const label = state === 'critical' ? '临界' : state === 'warn' ? '警告' : state === 'ok' ? '健康' : '未知';
    return html`<span class="badge badge-${tone}"><span class="badge-dot" aria-hidden="true"></span>${label}</span>`;
  }

  function mountHostCharts(host, error) {
    hostReady = false;
    if (!host || error) return;
    const cpuHost = qs('#home-cpu-chart', container);
    const memHost = qs('#home-mem-chart', container);
    hostCharts = new ChartGroup();
    hostCharts.add(new LineChart(cpuHost, {
      unit: 'pct',
      xMode: 'wall',
      yMax: 100,
      yMin: 0,
      maxPoints: 120,
      series: [{ key: 'cpu', label: 'CPU', color: 'accent', area: true }],
      emptyText: '等待采样',
      ariaLabel: 'CPU 使用率趋势',
    }));
    hostCharts.add(new LineChart(memHost, {
      unit: 'pct',
      xMode: 'wall',
      yMax: 100,
      yMin: 0,
      maxPoints: 120,
      series: [{ key: 'mem', label: '内存', color: 'accent2', area: true }],
      emptyText: '等待采样',
      ariaLabel: '内存使用率趋势',
    }));
    const rows = hostRows(host.series);
    hostCharts.charts[0].setRows(rows);
    hostCharts.charts[1].setRows(rows);
    hostReady = true;
  }

  function startHostPolling() {
    hostTimer = setInterval(pollHost, HOST_POLL_MS);
  }

  async function pollHost() {
    if (destroyed || document.hidden) return;
    try {
      const host = await api.host(60, { signal });
      if (destroyed || signal.aborted) return;
      applyHost(host);
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      lastHostError = error;
      if (!hostReady) {
        const card = qs('#home-host-card', container);
        if (card) mount(card, renderHostCardShell(null, error));
      }
    }
  }

  function applyHost(host) {
    if (!host) return;
    hostData = host;
    lastHostError = null;
    const current = host.current || {};
    const environment = host.environment || {};
    if (!hostReady) {
      const card = qs('#home-host-card', container);
      if (card) {
        mount(card, renderHostCardMarkup(host));
        mountHostCharts(host, null);
      }
      return;
    }
    const cpuValue = qs('#home-cpu-value', container);
    const memValue = qs('#home-mem-value', container);
    const healthNode = qs('#host-health', container);
    const sampledNode = qs('#home-host-sampled', container);
    if (cpuValue) cpuValue.textContent = fmtPctShort(current.cpu && current.cpu.total);
    if (memValue) memValue.textContent = fmtPctShort(current.memory && current.memory.used_percent);
    if (healthNode) healthNode.innerHTML = String(healthPill(current.health));
    if (sampledNode) sampledNode.textContent = fmtRelative(current.sampled_at);
    const rows = hostRows(host.series);
    hostCharts.charts[0].setRows(rows);
    hostCharts.charts[1].setRows(rows);
    const hostId = qs('.host-id-name', container);
    if (hostId) hostId.textContent = fmtText(environment.hostname, '本机');
  }

  function renderRecentRuns(runs) {
    const rows = runs;
    if (rows.length === 0) {
      return html`
        <div class="state-box state-empty">
          <p class="state-title">还没有运行记录</p>
          <p class="state-detail">启动一次压测后，结果会出现在这里。</p>
        </div>`;
    }
    return html`
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>开始时间</th>
              <th>运行 / 脚本</th>
              <th>状态</th>
              <th class="num">VU</th>
              <th class="num">时长</th>
              <th class="num">QPS</th>
              <th class="num">TPS</th>
              <th class="num">失败率</th>
              <th>质量</th>
              <th class="actions-col">操作</th>
            </tr>
          </thead>
          <tbody>
            ${rows.map((row) => {
              const id = row.run_id || '';
              const title = row.name || row.script_name || id || '未命名运行';
              return html`
                <tr>
                  <td class="nowrap" title="${fmtRelative(row.started_at)}">${fmtRelative(row.started_at)}</td>
                  <td class="name-cell">
                    <a class="table-link" href="#/runs/${encodeURIComponent(id)}">${title}</a>
                    <span class="row-sub">${fmtText(row.script_name, '未记录脚本')}</span>
                  </td>
                  <td>${statusBadge(row.status)}</td>
                  <td class="num">${fmtInt(row.users)}</td>
                  <td class="num">${fmtDuration(row.duration_seconds)}</td>
                  <td class="num">${fmtNum(row.qps, 1)}</td>
                  <td class="num">${fmtNum(row.tps, 1)}</td>
                  <td class="num">${fmtPct(row.failure_rate)}</td>
                  <td>${row.generator_limited ? html`<span class="badge badge-warn">受限</span>` : healthBadgeMini(row.health_state)}</td>
                  <td class="actions-cell">
                    <a class="btn btn-ghost btn-sm" href="#/report/${encodeURIComponent(id)}">报告</a>
                  </td>
                </tr>`;
            })}
          </tbody>
        </table>
      </div>`;
  }

  function healthBadgeMini(state) {
    const tone = state === 'critical' ? 'danger' : state === 'warn' ? 'warn' : state === 'ok' ? 'ok' : 'muted';
    const label = state === 'critical' ? '临界' : state === 'warn' ? '警告' : state === 'ok' ? '健康' : '—';
    return html`<span class="badge badge-${tone}">${label}</span>`;
  }

  function renderScriptOptions(select, list, selectedId) {
    select.innerHTML = String(
      html`${list.length === 0
        ? html`<option value="">（暂无脚本，请先创建）</option>`
        : list.map((item) => html`<option value="${item.id}">${item.name} · ${fmtScriptType(item.type)}</option>`)}`,
    );
    if (selectedId && list.some((item) => item.id === selectedId)) select.value = selectedId;
    else if (list.length > 0) select.value = list[0].id;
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
      wsBaseUrl: get('#f-ws-base-url'),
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
      thresholdsText: get('#f-thresholds'),
      executor: get('#f-executor'),
      stagesText: get('#f-stages'),
      preAllocatedVUs: get('#f-prealloc'),
      gracefulStopSeconds: get('#f-graceful'),
      warmupSeconds: get('#f-warmup'),
    };
  }

  function applyValues(values) {
    const set = (selector, value) => {
      const el = qs(selector, container);
      if (!el) return;
      if (el.type === 'checkbox') el.checked = Boolean(value);
      else el.value = String(value);
    };
    set('#f-name', values.name);
    set('#f-script', values.scriptId);
    set('#f-base-url', values.baseUrl);
    set('#f-ws-base-url', values.wsBaseUrl);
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
    set('#f-thresholds', values.thresholdsText);
    set('#f-executor', values.executor);
    set('#f-stages', values.stagesText);
    set('#f-prealloc', values.preAllocatedVUs);
    set('#f-graceful', values.gracefulStopSeconds);
    set('#f-warmup', values.warmupSeconds);
    const thinkGrid = qs('#think-grid', container);
    if (thinkGrid) thinkGrid.hidden = !values.thinkEnabled;
  }

  function bindForm(scriptList) {
    const form = qs('#run-form', container);
    const thinkToggle = qs('#f-think-enabled', container);
    const thinkGrid = qs('#think-grid', container);
    const errorsBox = qs('#form-errors', container);
    const scriptSelect = qs('#f-script', container);
    const scriptHint = qs('#script-hint', container);
    const conflictBox = qs('#active-conflict', container);

    const updateScriptHint = () => {
      const selected = scriptList.find((item) => item.id === scriptSelect.value);
      scriptHint.textContent = selected
        ? '已选择：' + selected.name + ' · ' + fmtScriptType(selected.type) + ' · 更新于 ' + fmtRelative(selected.updated_at)
        : '请选择要运行的脚本；如果列表为空，请先到脚本页创建。';
    };

    const showFormErrors = (errors) => {
      if (!errors || errors.length === 0) {
        errorsBox.hidden = true;
        errorsBox.innerHTML = '';
        return;
      }
      errorsBox.innerHTML = String(html`<ul>${errors.map((message) => html`<li>${message}</li>`)}</ul>`);
      errorsBox.hidden = false;
    };

    const showConflict = async (message) => {
      let activeId = '';
      try {
        const active = await api.activeRun({ signal });
        if (active && active.run_id) activeId = active.run_id;
      } catch (error) {
        /* ignore */
      }
      if (destroyed) return;
      conflictBox.innerHTML = String(html`
        <div class="banner-body">
          <strong>启动失败：${message}</strong>
          <span>同一进程只允许一个活动运行，请先停止或中止当前运行。</span>
        </div>
        ${activeId ? html`<a class="btn btn-warn btn-sm" href="#/runs/${encodeURIComponent(activeId)}">查看当前运行</a>` : ''}`);
      conflictBox.hidden = false;
    };

    thinkToggle.addEventListener('change', () => {
      if (thinkGrid) thinkGrid.hidden = !thinkToggle.checked;
    });
    scriptSelect.addEventListener('change', updateScriptHint);
    updateScriptHint();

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
          scriptList = items;
          scripts = items;
          const previous = scriptSelect.value;
          renderScriptOptions(scriptSelect, items, previous);
          updateScriptHint();
          showToast(items.length ? '脚本列表已刷新' : '暂无脚本，请先创建脚本', 'success');
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          showToast('刷新脚本失败：' + error.message, 'error');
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
          await showConflict(error.message);
          showToast('已有运行进行中', 'warn');
        } else {
          showFormErrors(['启动失败：' + error.message]);
          showToast('启动失败：' + error.message, 'error');
        }
      } finally {
        setBusy(startButton, false);
      }
    });
  }

  return () => {
    destroyed = true;
    if (hostTimer) clearInterval(hostTimer);
    hostTimer = null;
    if (hostCharts) hostCharts.destroy();
    hostCharts = null;
  };
}