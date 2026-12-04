// Shared API payload fixtures for page-level DOM tests.

export const ABOUT = {
  version: 'v1.2.3',
  go_version: 'go1.27.4',
  commit: 'abcdef0123456789',
  build_date: '2026-01-02',
};

export const SYSTEM = {
  hostname: 'test-host',
  os: 'windows',
  arch: 'amd64',
  defaults: {
    users: 120,
    spawn_rate: 12,
    duration_seconds: 90,
    http: {
      timeout_ms: 15000,
      connect_timeout_ms: 3000,
      max_conns_per_host: 64,
      follow_redirects: true,
      http2: false,
      tls_insecure_skip_verify: true,
      headers: { 'X-Default': '1' },
    },
    think_time_ms: { min_ms: 10, max_ms: 30 },
    variables: { host: 'example.com' },
  },
  active: { run_id: 'r1', name: 'active run', status: 'running' },
};

export const SCRIPT_SUMMARY = {
  id: 's1',
  name: 'demo.yaml',
  type: 'yaml',
  size: 2048,
  updated_at: '2026-01-02T03:04:05Z',
  hash: 'abcdef0123456789',
};

export const SCRIPT_DETAIL = Object.assign({}, SCRIPT_SUMMARY, {
  content: 'version: 1\nname: demo\nflows: []\n',
});

export const SCRIPTS = { items: [SCRIPT_SUMMARY], total: 1 };

export const RUN_SUMMARY = {
  run_id: 'r1',
  name: 'smoke run',
  script_name: 'demo.yaml',
  script_type: 'yaml',
  status: 'completed',
  users: 100,
  duration_seconds: 65,
  qps: 150.5,
  tps: 40.2,
  failure_rate: 0.01,
  health_state: 'ok',
  generator_limited: false,
  started_at: '2026-01-02T03:04:05Z',
  finished_at: '2026-01-02T03:05:10Z',
  elapsed_seconds: 65,
};

export const RUNS = { items: [RUN_SUMMARY], total: 1 };

export const SYSTEM_POINT = {
  system_cpu: 0.25,
  memory_used_percent: 0.5,
  swap_used_percent: 0.1,
  disk_read_mbps: 2,
  disk_write_mbps: 3,
  disk_read_iops: 100,
  disk_write_iops: 200,
  net_recv_mbps: 4,
  net_send_mbps: 5,
  process_rss_mb: 64,
  process_heap_mb: 32,
  goroutines: 12,
  data_disk_used_percent: 0.4,
};

export const SYSTEM_SNAPSHOT = {
  health: 'warn',
  cpu: { total: 0.25, iowait: 0.05, per_core: [0.2, 0.3] },
  memory: { used_percent: 0.5, used_mb: 8192, total_mb: 16384 },
  swap: { used_percent: 0.1 },
  data_disk: { used_percent: 0.4, used_mb: 40960, free_mb: 61440, mount: '/var/lib/crestload/data' },
  process: { rss_mb: 64, heap_mb: 32, goroutines: 12, threads: 8, open_fds: 40, cpu_percent: 0.3, read_mbps: 1.5, write_mbps: 2.5 },
  load: { available: true, load1: 1.5, load5: 1.2, load15: 0.9 },
  warnings: ['disk pressure'],
  sampled_at: '2026-01-02T03:04:05Z',
  disks: [
    { mount: '/var/lib/crestload/data', fs: 'ext4', total_mb: 102400, used_mb: 40960, free_mb: 61440, used_percent: 0.4 },
  ],
  disk_io: {
    available: true,
    devices: [{ device: 'sda', read_mbps: 1.5, write_mbps: 2.5, read_iops: 100, write_iops: 200 }],
  },
  net_io: {
    available: true,
    interfaces: [{ name: 'eth0', recv_mbps: 1.2, send_mbps: 0.8, recv_pps: 500, send_pps: 400 }],
  },
};

export const HOST = {
  current: SYSTEM_SNAPSHOT,
  environment: {
    hostname: 'test-host',
    os: 'windows',
    arch: 'amd64',
    kernel_version: '10.0.26100',
    go_version: 'go1.27.4',
    cpu_model: 'Test CPU',
    cpus: 8,
    memory_total_mb: 16384,
    uptime_seconds: 90061,
  },
  interval_seconds: 1,
  series: [
    Object.assign({ t: 1700000000 }, SYSTEM_POINT),
    Object.assign({ t: 1700000001 }, SYSTEM_POINT),
  ],
};

export const GENERATOR = {
  state: 'warn',
  cpu: 0.25,
  gc_cpu: 0.1,
  sched_p99_ms: 3,
  goroutines: 12,
  heap_mb: 64,
  rss_mb: 128,
  system: SYSTEM_SNAPSHOT,
  events: [
    { at: '2026-01-02T03:04:05Z', state: 'warn', reason: 'cpu high', metrics: { cpu: 0.91 } },
  ],
};

export const QUALITY = { health_state: 'warn', generator_limited: true, notes: ['generator limited note'] };

export function runSeries(baseT = 1700000000, count = 4) {
  const points = [];
  for (let i = 0; i < count; i += 1) {
    points.push({
      t: i,
      qps: 100 + i,
      tps: 20 + i,
      p95_request_ms: 10 + i,
      p95_transaction_ms: 20 + i,
      target_errors: i,
      generator_errors: 0,
      users: 50 + i,
      system: SYSTEM_POINT,
    });
  }
  return points;
}

export const RUN_SNAPSHOT = {
  run_id: 'r1',
  name: 'live demo',
  status: 'running',
  started_at: '2026-01-02T03:04:05Z',
  finished_at: '',
  elapsed_seconds: 30,
  qps: { current: 120.5, avg: 110.2, failure_rate: 0.02, target_errors: 3, generator_errors: 1 },
  tps: { current: 30.5, avg: 28.4 },
  latency: { request: { p95_ms: 12.5, p99_ms: 25 } },
  users: { active: 80, target: 100, spawned: 100, stopped: 5 },
  config: { users: 100, spawn_rate: 10, duration_seconds: 60, base_url: 'http://127.0.0.1:8080', ws_base_url: 'ws://127.0.0.1:8080', script_id: 's1' },
  script: { name: 'demo.yaml', type: 'yaml' },
  series: runSeries(),
  generator: GENERATOR,
  quality: QUALITY,
  preflight: [{ level: 'warn', code: 'preflight_x', message: 'preflight warning' }],
  requests: [
    {
      name: 'GET /health',
      total: 10,
      success: 9,
      target_errors: 1,
      generator_errors: 0,
      qps: 12.5,
      qps_success: 10,
      p50_ms: 1,
      p95_ms: 2,
      p99_ms: 3,
      max_ms: 4,
      bytes_in: 1024,
      bytes_out: 2048,
    },
  ],
  transactions: [
    { name: 'browse', total: 4, success: 4, target_errors: 0, generator_errors: 0, tps: 2, tps_success: 2, p50_ms: 5, p95_ms: 6, p99_ms: 7, max_ms: 8 },
  ],
  errors: [
    {
      class: 'http_status',
      side: 'target',
      count: 3,
      first_seen: '2026-01-02T03:04:05Z',
      last_seen: '2026-01-02T03:05:05Z',
      message: 'status 500',
      sample: '{"error":true}',
    },
  ],
};

export const RUN_REPORT = Object.assign({}, RUN_SNAPSHOT, {
  status: 'completed',
  finished_at: '2026-01-02T03:05:35Z',
  elapsed_seconds: 90,
  environment: {
    hostname: 'test-host',
    os: 'windows',
    arch: 'amd64',
    cpu_model: 'Test CPU',
    cpus: 8,
    memory_total_mb: 16384,
    kernel_version: '10.0.26100',
    uptime_seconds: 90061,
    go_version: 'go1.27.4',
    crestload_version: 'v1.2.3',
    started_at: '2026-01-02T03:04:05Z',
    limits: { max_users: 1000, max_duration_seconds: 14400 },
  },
  script_content: 'version: 1\nname: demo\n',
  preflight: [{ level: 'info', code: 'info', message: 'info note' }],
});

export const VALIDATION = {
  valid: true,
  type: 'yaml',
  errors: [],
  warnings: [],
  summary: { flows: 1, tasks: 2, requests: 3, transactions: 1 },
};
