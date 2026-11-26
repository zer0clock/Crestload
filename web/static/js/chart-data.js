// Mapping between API payloads (internal/model/system.go + types.go) and the
// chart descriptors consumed by chart.js. Pure functions: easy to reason about
// and reusable by the live run page and the static report page.

function num(value) {
  const n = Number(value);
  return Number.isFinite(n) ? n : 0;
}

/** Business charts on the run/report pages. */
export const RUN_BUSINESS_CHARTS = [
  {
    id: 'throughput',
    title: '吞吐 QPS / TPS',
    hint: '每秒请求 / 事务',
    unit: 'rate',
    series: [
      { key: 'qps', label: 'QPS', color: 'accent', area: true },
      { key: 'tps', label: 'TPS', color: 'accent2' },
    ],
  },
  {
    id: 'latency',
    title: '延迟 P95',
    hint: '请求 / 事务 P95（ms）',
    unit: 'ms',
    series: [
      { key: 'p95_req', label: '请求 P95', color: 'warn' },
      { key: 'p95_txn', label: '事务 P95', color: 'violet' },
    ],
  },
  {
    id: 'errors',
    title: '错误速率',
    hint: '每秒目标端 / 生成端错误',
    unit: 'count',
    series: [
      { key: 'target_errors', label: '目标端错误/s', color: 'danger', area: true },
      { key: 'generator_errors', label: '生成端错误/s', color: 'warn' },
    ],
  },
  {
    id: 'users',
    title: '并发用户 VU',
    hint: '活跃 / 目标',
    unit: 'count',
    series: [
      { key: 'users', label: '活跃 VU', color: 'accent2', area: true },
      { key: 'target_users', label: '目标 VU', color: 'muted', dashed: true },
    ],
  },
];

/** Load-generator host charts on the run/report pages. */
export const RUN_SYSTEM_CHARTS = [
  {
    id: 'sys-cpu',
    title: '压测机 CPU',
    hint: '整机使用率',
    unit: 'pct',
    series: [{ key: 'cpu', label: 'CPU', color: 'accent', area: true }],
  },
  {
    id: 'sys-mem',
    title: '压测机内存',
    hint: '整机使用率',
    unit: 'pct',
    series: [
      { key: 'mem', label: '内存', color: 'accent2', area: true },
      { key: 'swap', label: 'Swap', color: 'muted', dashed: true },
    ],
  },
  {
    id: 'sys-disk',
    title: '磁盘吞吐',
    hint: '整机读 / 写',
    unit: 'mbps',
    series: [
      { key: 'disk_read', label: '读', color: 'ok' },
      { key: 'disk_write', label: '写', color: 'warn' },
    ],
  },
  {
    id: 'sys-net',
    title: '网络吞吐',
    hint: '整机收 / 发',
    unit: 'mbps',
    series: [
      { key: 'net_recv', label: '接收', color: 'accent' },
      { key: 'net_send', label: '发送', color: 'violet' },
    ],
  },
];

/** Host monitoring page charts (no run required). */
export const HOST_CHARTS = [
  {
    id: 'host-cpu',
    title: 'CPU 使用率',
    hint: '整机 · 1 秒采样',
    unit: 'pct',
    series: [{ key: 'cpu', label: 'CPU', color: 'accent', area: true }],
  },
  {
    id: 'host-mem',
    title: '内存使用率',
    hint: '整机',
    unit: 'pct',
    series: [
      { key: 'mem', label: '内存', color: 'accent2', area: true },
      { key: 'swap', label: 'Swap', color: 'muted', dashed: true },
    ],
  },
  {
    id: 'host-disk',
    title: '磁盘吞吐',
    hint: '整机读 / 写 MB/s',
    unit: 'mbps',
    series: [
      { key: 'disk_read', label: '读', color: 'ok' },
      { key: 'disk_write', label: '写', color: 'warn' },
    ],
  },
  {
    id: 'host-iops',
    title: '磁盘 IOPS',
    hint: '整机读 / 写 IOPS',
    unit: 'iops',
    series: [
      { key: 'read_iops', label: '读 IOPS', color: 'ok' },
      { key: 'write_iops', label: '写 IOPS', color: 'warn' },
    ],
  },
  {
    id: 'host-net',
    title: '网络吞吐',
    hint: '整机收 / 发 MB/s',
    unit: 'mbps',
    series: [
      { key: 'net_recv', label: '接收', color: 'accent' },
      { key: 'net_send', label: '发送', color: 'violet' },
    ],
  },
  {
    id: 'host-process-mem',
    title: '进程内存',
    hint: 'gostress 进程 RSS / Heap',
    unit: 'mb',
    series: [
      { key: 'rss', label: 'RSS', color: 'accent2', area: true },
      { key: 'heap', label: 'Heap', color: 'violet' },
    ],
  },
  {
    id: 'host-goroutines',
    title: 'Goroutine',
    hint: 'gostress 进程',
    unit: 'count',
    series: [{ key: 'goroutines', label: 'Goroutines', color: 'warn', area: true }],
  },
];

/** Run series -> business chart rows (t converted to epoch ms for the time axis). */
export function runBusinessRows(series, baseMs = 0) {
  const points = Array.isArray(series) ? series : [];
  const offset = Number.isFinite(Number(baseMs)) ? Number(baseMs) : 0;
  return points
    .filter((point) => point && Number.isFinite(point.t))
    .map((point) => ({
      t: offset + point.t * 1000,
      qps: num(point.qps),
      tps: num(point.tps),
      p95_req: num(point.p95_request_ms),
      p95_txn: num(point.p95_transaction_ms),
      target_errors: num(point.target_errors),
      generator_errors: num(point.generator_errors),
      users: num(point.users),
      target_users: null,
    }));
}

/** Run series -> system chart rows (only points that carry system data). */
export function runSystemRows(series, baseMs = 0) {
  const points = Array.isArray(series) ? series : [];
  const offset = Number.isFinite(Number(baseMs)) ? Number(baseMs) : 0;
  const rows = [];
  for (const point of points) {
    if (!point || !Number.isFinite(point.t) || !point.system) continue;
    rows.push(systemPointRow(offset + point.t * 1000, point.system));
  }
  return rows;
}

function systemPointRow(t, system) {
  return {
    t,
    cpu: num(system.system_cpu) * 100,
    mem: num(system.memory_used_percent) * 100,
    swap: num(system.swap_used_percent) * 100,
    disk_read: num(system.disk_read_mbps),
    disk_write: num(system.disk_write_mbps),
    read_iops: num(system.disk_read_iops),
    write_iops: num(system.disk_write_iops),
    net_recv: num(system.net_recv_mbps),
    net_send: num(system.net_send_mbps),
    rss: num(system.process_rss_mb),
    heap: num(system.process_heap_mb),
    goroutines: num(system.goroutines),
    data_disk: num(system.data_disk_used_percent) * 100,
  };
}

/** Host series (GET /host) -> host chart rows (Unix seconds -> epoch ms). */
export function hostRows(series) {
  const points = Array.isArray(series) ? series : [];
  return points
    .filter((point) => point && Number.isFinite(point.t))
    .map((point) => systemPointRow(point.t * 1000, point));
}

/** One SSE host point -> chart row (Unix seconds -> epoch ms). */
export function hostPointRow(point) {
  if (!point || !Number.isFinite(point.t)) return null;
  return systemPointRow(point.t * 1000, point);
}

/** Add the target VU line to business rows (constant from run config). */
export function withTargetUsers(rows, target) {
  const value = Number(target);
  if (!Number.isFinite(value)) return rows;
  for (const row of rows) row.target_users = value;
  return rows;
}

/**
 * Reconcile a chart with a full snapshot series without rebuilding it:
 * only rows newer than the chart's last timestamp are appended. This is what
 * fills gaps after an SSE reconnect.
 */
export function syncChartRows(chart, rows) {
  if (!chart || !Array.isArray(rows)) return;
  if (chart.rows.length === 0) {
    chart.setRows(rows);
    return;
  }
  const lastT = chart.rows[chart.rows.length - 1].t;
  let appended = 0;
  for (const row of rows) {
    if (!row || !Number.isFinite(row.t)) continue;
    if (row.t >= lastT) {
      chart.appendRow(row);
      appended += 1;
    }
  }
  if (appended === 0 && chart.rows.length > 0) {
    // Same timestamps but refreshed values (e.g. late aggregation): replace tail.
    const last = rows[rows.length - 1];
    if (last && last.t === lastT) chart.appendRow(last);
  }
}

/** Latest SystemPoint of a run snapshot (or null for old runs). */
export function lastSystemPoint(snapshot) {
  const series = snapshot && Array.isArray(snapshot.series) ? snapshot.series : [];
  for (let i = series.length - 1; i >= 0; i -= 1) {
    if (series[i] && series[i].system) return series[i].system;
  }
  const system = snapshot && snapshot.generator && snapshot.generator.system;
  return system || null;
}

/** Live SystemSnapshot of a run snapshot (or null). */
export function liveSystemSnapshot(snapshot) {
  const generator = snapshot && snapshot.generator;
  return generator && generator.system ? generator.system : null;
}

/** Build a run clock base (ms) from a snapshot started_at. */
export function runBaseMs(snapshot) {
  const raw = snapshot && snapshot.started_at;
  const time = raw ? new Date(raw).getTime() : NaN;
  return Number.isFinite(time) ? time : Date.now();
}
