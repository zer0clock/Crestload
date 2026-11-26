// #/host — load-generator machine monitoring. Works without any run.

import { api } from '../api.js';
import { HOST_CHARTS, hostPointRow, hostRows, syncChartRows } from '../chart-data.js';
import { ChartGroup, GaugeChart, LineChart } from '../chart.js';
import {
  escapeHTML,
  html,
  mount,
  qs,
  qsa,
  showError,
  showLoading,
  showToast,
} from '../dom.js';
import {
  fmtInt,
  fmtMB,
  fmtMBps,
  fmtMount,
  fmtNum,
  fmtPctShort,
  fmtRelative,
  fmtText,
  fmtTime,
  fmtUptime,
} from '../format.js';
import { icon } from '../icons.js';
import { HostLive } from '../live.js';

const WINDOW_OPTIONS = [
  { seconds: 60, label: '1m' },
  { seconds: 300, label: '5m' },
  { seconds: 900, label: '15m' },
];

export function hostPage(container, ctx) {
  const signal = ctx.signal;
  let destroyed = false;
  let windowSeconds = 900;
  let charts = null;
  let gauges = null;
  let live = null;
  let started = false;
  let lastTablesAt = 0;
  let lastHost = null;

  mount(
    container,
    html`
      <div class="page page-host">
        <div class="page-head">
          <div>
            <h1>压测机</h1>
            <p class="page-sub">gostress 所在主机的实时资源水位。整机指标包含同机被测服务，进程指标仅统计 gostress 自身。</p>
          </div>
          <div class="page-head-actions">
            <span class="conn" id="host-conn">连接中</span>
            <div class="window-switch" id="host-window" role="group" aria-label="时间窗口">
              ${WINDOW_OPTIONS.map(
                (option) => html`<button type="button" class="seg-btn ${option.seconds === windowSeconds ? 'is-active' : ''}" data-window="${option.seconds}">${option.label}</button>`,
              )}
            </div>
            <button type="button" class="icon-btn" id="host-refresh" aria-label="立即刷新" title="立即刷新">${icon('refresh', 17)}</button>
          </div>
        </div>
        <div id="host-alerts"></div>
        <div id="host-body">
          <div class="state-box" role="status">
            <div class="spinner" aria-hidden="true"></div>
            <p class="state-title">正在读取压测机监控…</p>
            <p class="state-detail">GET /api/v1/host?window=${windowSeconds}</p>
          </div>
        </div>
      </div>`,
  );

  bindControls();
  loadInitial();

  async function loadInitial() {
    try {
      const host = await api.host(windowSeconds, { signal });
      if (destroyed || signal.aborted) return;
      renderBody(host);
      startLive();
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      renderLoadError(error);
    }
  }

  function renderLoadError(error) {
    const body = qs('#host-body', container);
    if (!body) return;
    mount(
      body,
      html`
        <div class="state-box state-error" role="alert">
          <p class="state-title">压测机监控不可用</p>
          <p class="state-detail">${escapeHTML(error && error.message ? error.message : '请求 /api/v1/host 失败')}</p>
          <p class="state-detail">后端 host API 就绪后即可自动恢复；压测运行页与首页不受影响。</p>
          <button type="button" class="btn btn-ghost btn-sm" id="host-retry">重新加载</button>
        </div>`,
    );
    const retry = qs('#host-retry', container);
    if (retry) retry.addEventListener('click', () => {
      mount(qs('#host-body', container), html`<div class="state-box"><div class="spinner"></div><p class="state-title">正在重试…</p></div>`);
      loadInitial();
    });
    setConn('disconnected');
  }

  function renderBody(host) {
    lastHost = host;
    const environment = host.environment || {};
    const current = host.current || {};
    const body = qs('#host-body', container);
    if (!body) return;
    mount(
      body,
      html`
        <div class="host-content">
          <section class="card">
            <header class="card-head">
              <div>
                <h2 class="host-name">${icon('host', 17)} ${fmtText(environment.hostname, '本机')}</h2>
                <span class="card-head-hint" id="host-sub">${fmtText(environment.os, '—')} / ${fmtText(environment.arch, '—')} · ${fmtText(environment.kernel_version, '未知内核')} · Go ${fmtText(environment.go_version, '—')}</span>
              </div>
              <span id="host-health"></span>
            </header>
            <div class="host-facts" id="host-facts"></div>
          </section>

          <div class="system-gauge-row" id="host-gauges">
            ${gaugeCard('CPU', '整机使用率', 'cpu')}
            ${gaugeCard('内存', '整机使用率', 'mem')}
            ${gaugeCard('数据盘', '数据目录所在卷', 'disk')}
          </div>

          <section class="card">
            <header class="card-head">
              <div>
                <h2>资源趋势</h2>
                <span class="card-head-hint">1 秒采样 · 窗口 <b id="host-window-label">${windowLabel(windowSeconds)}</b> · 最多 900 点</span>
              </div>
            </header>
            <div class="chart-grid">
              ${HOST_CHARTS.map(
                (descriptor) => html`
                  <article class="chart-card">
                    <header class="chart-card-head">
                      <span class="chart-card-title">${descriptor.title}</span>
                      <span class="chart-card-hint">${descriptor.hint}</span>
                    </header>
                    <div class="chart-legend" data-legend="${descriptor.id}"></div>
                    <div class="chart-canvas" data-chart="${descriptor.id}" role="img" aria-label="${descriptor.title}趋势图"></div>
                  </article>`,
              )}
            </div>
          </section>

          <div class="host-tables">
            <section class="card">
              <header class="card-head"><div><h2>磁盘分区</h2><span class="card-head-hint">整机挂载点使用率</span></div></header>
              <div id="host-disks"></div>
            </section>
            <section class="card">
              <header class="card-head"><div><h2>磁盘设备 IO</h2><span class="card-head-hint">每秒读写</span></div></header>
              <div id="host-disk-devices"></div>
            </section>
            <section class="card">
              <header class="card-head"><div><h2>网卡</h2><span class="card-head-hint">每秒收发</span></div></header>
              <div id="host-nics"></div>
            </section>
            <section class="card">
              <header class="card-head"><div><h2>gostress 进程</h2><span class="card-head-hint">进程指标单独展示</span></div></header>
              <div id="host-process"></div>
            </section>
          </div>
        </div>`,
    );

    createCharts(host);
    applyHost(host, { replaceSeries: true });
  }

  function gaugeCard(title, hint, key) {
    return html`
      <section class="gauge-card">
        <header class="gauge-card-head">
          <span class="gauge-card-title">${title}</span>
          <span class="gauge-card-hint">${hint}</span>
        </header>
        <div class="gauge-canvas" data-gauge="${key}" role="img" aria-label="${title}利用率仪表盘"></div>
        <div class="gauge-meta" data-gauge-meta="${key}"></div>
      </section>`;
  }

  function createCharts(host) {
    if (charts) charts.destroy();
    if (gauges) gauges.destroy();
    charts = new ChartGroup();
    gauges = new ChartGroup();
    for (const descriptor of HOST_CHARTS) {
      const hostEl = qs('[data-chart="' + descriptor.id + '"]', container);
      if (!hostEl) continue;
      const legendEl = qs('[data-legend="' + descriptor.id + '"]', container);
      charts.add(
        new LineChart(hostEl, {
          unit: descriptor.unit,
          xMode: 'wall',
          series: descriptor.series,
          legendEl,
          maxPoints: windowSeconds,
          yMax: descriptor.unit === 'pct' ? 100 : undefined,
          ariaLabel: descriptor.title,
        }),
      );
    }
    const current = (host && host.current) || {};
    const gaugeConfigs = [
      { key: 'cpu', value: (current.cpu && current.cpu.total) * 100, warnAt: 85, dangerAt: 95 },
      { key: 'mem', value: (current.memory && current.memory.used_percent) * 100, warnAt: 90, dangerAt: 96 },
      { key: 'disk', value: (current.data_disk && current.data_disk.used_percent) * 100, warnAt: 90, dangerAt: 95 },
    ];
    for (const config of gaugeConfigs) {
      const hostEl = qs('[data-gauge="' + config.key + '"]', container);
      if (!hostEl) continue;
      gauges.add(
        new GaugeChart(hostEl, {
          warnAt: config.warnAt,
          dangerAt: config.dangerAt,
          value: Number.isFinite(config.value) ? config.value : null,
        }),
      );
    }
  }

  function startLive() {
    if (started || destroyed) return;
    started = true;
    live = new HostLive(
      {
        onConnection: (state) => setConn(state.state),
        onSnapshot: (host) => {
          if (destroyed || !host) return;
          applyHost(host, { replaceSeries: true });
        },
        onHost: (payload) => {
          if (destroyed || !payload) return;
          const current = payload.current;
          if (current) applyCurrent(current);
          if (payload.point) {
            const row = hostPointRow(payload.point);
            if (row && charts) {
              for (const chart of charts.charts) {
                chart.appendRow(row);
                if (windowSeconds < 900) chart.trimTo(windowSeconds);
              }
            }
          }
        },
        onError: () => setConn('reconnecting'),
      },
      { window: windowSeconds },
    );
    live.start();
  }

  function applyHost(host, options = {}) {
    lastHost = host;
    const current = host.current || {};
    const environment = host.environment || {};
    if (options.replaceSeries && charts) {
      const rows = hostRows(host.series);
      for (const chart of charts.charts) {
        chart.setRows(rows);
        chart.trimTo(windowSeconds);
      }
    }
    applyEnvironment(environment, current, host);
    applyCurrent(current);
    updateTables(current);
  }

  function applyEnvironment(environment, current, host) {
    const sub = qs('#host-sub', container);
    if (sub) {
      sub.textContent = [
        fmtText(environment.os, '—') + ' / ' + fmtText(environment.arch, '—'),
        fmtText(environment.kernel_version, '未知内核'),
        'Go ' + fmtText(environment.go_version, '—'),
      ].join(' · ');
    }
    const facts = qs('#host-facts', container);
    if (!facts) return;
    const factsList = [
      ['主机名', fmtText(environment.hostname, '—')],
      ['CPU 型号', fmtText(environment.cpu_model, '—')],
      ['CPU 核心', fmtInt(environment.cpus ?? environment.cpu_cores) + ' 核'],
      ['内存总量', fmtMB(environment.memory_total_mb)],
      ['Uptime', fmtUptime(environment.uptime_seconds)],
      ['采样间隔', fmtNum(host.interval_seconds, 1) + ' s'],
      ['最近采样', fmtText(current.sampled_at ? fmtRelative(current.sampled_at) : '等待首样本')],
      ['负载 1/5/15', current.load && current.load.available ? [current.load.load1, current.load.load5, current.load.load15].map((v) => fmtNum(v, 2)).join(' / ') : 'N/A'],
    ];
    facts.innerHTML = String(
      html`${factsList.map(
        ([label, value]) => html`<div class="fact"><div class="fact-label">${label}</div><div class="fact-value">${value}</div></div>`,
      )}`,
    );
  }

  function applyCurrent(current) {
    const health = qs('#host-health', container);
    if (health) health.innerHTML = String(healthBadge(current.health, current.warnings));
    renderAlerts(current.warnings);
    if (!gauges) return;
    const values = [
      (current.cpu && current.cpu.total) * 100,
      (current.memory && current.memory.used_percent) * 100,
      (current.data_disk && current.data_disk.used_percent) * 100,
    ];
    for (let i = 0; i < gauges.charts.length; i += 1) {
      const chart = gauges.charts[i];
      const value = values[i];
      chart.setValue(Number.isFinite(value) ? value : null);
    }
    const metaConfigs = [
      {
        key: 'cpu',
        rows: [
          ['使用率', fmtPctShort(current.cpu && current.cpu.total)],
          ['iowait', fmtPctShort(current.cpu && current.cpu.iowait)],
          ['核心数', fmtInt(current.cpu && current.cpu.per_core ? current.cpu.per_core.length : null)],
        ],
      },
      {
        key: 'mem',
        rows: [
          ['已用', fmtMB(current.memory && current.memory.used_mb)],
          ['总量', fmtMB(current.memory && current.memory.total_mb)],
          ['Swap', fmtPctShort(current.swap && current.swap.used_percent)],
        ],
      },
      {
        key: 'disk',
        rows: [
          ['挂载点', fmtMount(current.data_disk && current.data_disk.mount)],
          ['已用', fmtMB(current.data_disk && current.data_disk.used_mb)],
          ['剩余', fmtMB(current.data_disk && current.data_disk.free_mb)],
        ],
      },
    ];
    for (const config of metaConfigs) {
      const meta = qs('[data-gauge-meta="' + config.key + '"]', container);
      if (!meta) continue;
      meta.innerHTML = String(
        html`${config.rows.map(
          ([label, value]) => html`<div class="gauge-meta-row"><span>${label}</span><b>${value}</b></div>`,
        )}`,
      );
    }
    const process = current.process || {};
    const processNode = qs('#host-process', container);
    if (processNode) {
      processNode.innerHTML = String(
        html`<div class="process-grid">
          ${processItem('进程 CPU', fmtPctShort(process.cpu_percent))}
          ${processItem('RSS', fmtMB(process.rss_mb))}
          ${processItem('Heap', fmtMB(process.heap_mb))}
          ${processItem('Goroutine', fmtInt(process.goroutines))}
          ${processItem('线程', fmtInt(process.threads))}
          ${processItem('打开句柄', fmtInt(process.open_fds))}
          ${processItem('进程读', fmtMBps(process.read_mbps))}
          ${processItem('进程写', fmtMBps(process.write_mbps))}
        </div>`,
      );
    }
  }

  function processItem(label, value) {
    return html`<div class="process-item"><div class="process-label">${label}</div><div class="process-value">${value}</div></div>`;
  }

  function renderAlerts(warnings) {
    const node = qs('#host-alerts', container);
    if (!node) return;
    const list = Array.isArray(warnings) ? warnings : [];
    if (list.length === 0) {
      node.innerHTML = '';
      return;
    }
    node.innerHTML = String(
      html`<div class="banner banner-warn">
        <div class="banner-body">
          <strong>压测机健康警告</strong>
          <span>${list.map((warning) => escapeHTML(warning)).join(' · ')}</span>
        </div>
      </div>`,
    );
  }

  function updateTables(current) {
    const now = Date.now();
    if (now - lastTablesAt < 2500) return;
    lastTablesAt = now;
    const disks = Array.isArray(current.disks) ? current.disks : [];
    const diskNode = qs('#host-disks', container);
    if (diskNode) {
      diskNode.innerHTML = String(
        disks.length === 0
          ? html`<div class="empty-inline">暂无磁盘信息</div>`
          : html`<div class="table-wrap"><table class="data-table">
              <thead><tr><th>挂载点</th><th>文件系统</th><th class="num">总量</th><th class="num">已用</th><th class="num">剩余</th><th class="num">使用率</th></tr></thead>
              <tbody>${disks.map(
                (disk) => html`<tr>
                  <td class="mono" title="${escapeHTML(fmtText(disk.mount))}">${fmtMount(disk.mount)}</td>
                  <td>${fmtText(disk.fs, '—')}</td>
                  <td class="num">${fmtMB(disk.total_mb)}</td>
                  <td class="num">${fmtMB(disk.used_mb)}</td>
                  <td class="num">${fmtMB(disk.free_mb)}</td>
                  <td class="num">${fmtPctShort(disk.used_percent)}</td>
                </tr>`,
              )}</tbody>
            </table></div>`,
      );
    }
    const devices = current.disk_io && Array.isArray(current.disk_io.devices) ? current.disk_io.devices : [];
    const deviceNode = qs('#host-disk-devices', container);
    if (deviceNode) {
      deviceNode.innerHTML = String(
        devices.length === 0
          ? html`<div class="empty-inline">${current.disk_io && current.disk_io.available === false ? '磁盘 IO 不可用' : '暂无设备数据'}</div>`
          : html`<div class="table-wrap"><table class="data-table">
              <thead><tr><th>设备</th><th class="num">读 MB/s</th><th class="num">写 MB/s</th><th class="num">读 IOPS</th><th class="num">写 IOPS</th></tr></thead>
              <tbody>${devices.map(
                (device) => html`<tr>
                  <td class="mono">${fmtText(device.device)}</td>
                  <td class="num">${fmtNum(device.read_mbps, 2)}</td>
                  <td class="num">${fmtNum(device.write_mbps, 2)}</td>
                  <td class="num">${fmtInt(device.read_iops)}</td>
                  <td class="num">${fmtInt(device.write_iops)}</td>
                </tr>`,
              )}</tbody>
            </table></div>`,
      );
    }
    const nics = current.net_io && Array.isArray(current.net_io.interfaces) ? current.net_io.interfaces : [];
    const nicNode = qs('#host-nics', container);
    if (nicNode) {
      nicNode.innerHTML = String(
        nics.length === 0
          ? html`<div class="empty-inline">${current.net_io && current.net_io.available === false ? '网络 IO 不可用' : '暂无网卡数据'}</div>`
          : html`<div class="table-wrap"><table class="data-table">
              <thead><tr><th>网卡</th><th class="num">接收 MB/s</th><th class="num">发送 MB/s</th><th class="num">接收 pps</th><th class="num">发送 pps</th></tr></thead>
              <tbody>${nics.map(
                (nic) => html`<tr>
                  <td class="mono">${fmtText(nic.name)}</td>
                  <td class="num">${fmtNum(nic.recv_mbps, 2)}</td>
                  <td class="num">${fmtNum(nic.send_mbps, 2)}</td>
                  <td class="num">${fmtInt(nic.recv_pps)}</td>
                  <td class="num">${fmtInt(nic.send_pps)}</td>
                </tr>`,
              )}</tbody>
            </table></div>`,
      );
    }
  }

  function healthBadge(state, warnings) {
    const tone = state === 'critical' ? 'danger' : state === 'warn' ? 'warn' : state === 'ok' ? 'ok' : 'muted';
    const label = state === 'critical' ? '临界' : state === 'warn' ? '警告' : state === 'ok' ? '健康' : '未知';
    const title = Array.isArray(warnings) && warnings.length ? warnings.join('; ') : '';
    return html`<span class="badge badge-${tone}" title="${escapeHTML(title)}"><span class="badge-dot" aria-hidden="true"></span>${label}</span>`;
  }

  function setConn(state) {
    const node = qs('#host-conn', container);
    if (!node) return;
    const labels = {
      live: '实时',
      connecting: '连接中',
      reconnecting: '重连中',
      disconnected: '已断开',
      polling: '轮询中',
      closed: '已停止',
      done: '已停止',
    };
    const classes = {
      live: 'conn conn-live',
      connecting: 'conn conn-connecting',
      reconnecting: 'conn conn-reconnecting',
      disconnected: 'conn conn-disconnected',
      polling: 'conn conn-polling',
      closed: 'conn conn-done',
      done: 'conn conn-done',
    };
    node.className = classes[state] || 'conn';
    node.textContent = labels[state] || '连接中';
  }

  function bindControls() {
    const windowNode = qs('#host-window', container);
    if (windowNode) {
      windowNode.addEventListener('click', (event) => {
        const button = event.target instanceof Element ? event.target.closest('[data-window]') : null;
        if (!button) return;
        const seconds = Number(button.getAttribute('data-window'));
        if (!Number.isFinite(seconds) || seconds === windowSeconds) return;
        setWindow(seconds);
      });
    }
    const refresh = qs('#host-refresh', container);
    if (refresh) {
      refresh.addEventListener('click', async () => {
        refresh.disabled = true;
        try {
          const host = await api.host(windowSeconds, { signal });
          if (destroyed) return;
          if (lastHost === null) {
            renderBody(host);
            startLive();
          } else {
            applyHost(host, { replaceSeries: true });
          }
          if (live) live.refresh();
          showToast('已刷新压测机数据', 'success');
        } catch (error) {
          if (error && error.name === 'AbortError') return;
          showToast('刷新失败：' + (error.message || '未知错误'), 'error');
        } finally {
          refresh.disabled = false;
        }
      });
    }
  }

  async function setWindow(seconds) {
    windowSeconds = seconds;
    for (const button of qsa('#host-window [data-window]', container)) {
      button.classList.toggle('is-active', Number(button.getAttribute('data-window')) === seconds);
    }
    const label = qs('#host-window-label', container);
    if (label) label.textContent = windowLabel(seconds);
    if (charts) {
      for (const chart of charts.charts) chart.trimTo(seconds);
    }
    if (live) live.setWindow(seconds);
    try {
      const host = await api.host(seconds, { signal });
      if (destroyed || signal.aborted) return;
      if (lastHost === null) {
        renderBody(host);
        startLive();
      } else {
        applyHost(host, { replaceSeries: true });
      }
    } catch (error) {
      if (error && error.name === 'AbortError') return;
      showToast('切换时间窗失败：' + (error.message || '未知错误'), 'error');
    }
  }

  return () => {
    destroyed = true;
    if (live) live.stop();
    live = null;
    if (charts) charts.destroy();
    charts = null;
    if (gauges) gauges.destroy();
    gauges = null;
  };
}

function windowLabel(seconds) {
  if (seconds >= 900) return '15 分钟';
  if (seconds >= 300) return '5 分钟';
  return '1 分钟';
}
