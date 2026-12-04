import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  HOST_CHARTS,
  RUN_BUSINESS_CHARTS,
  RUN_SYSTEM_CHARTS,
  hostPointRow,
  hostRows,
  lastSystemPoint,
  liveSystemSnapshot,
  runBaseMs,
  runBusinessRows,
  runSystemRows,
  syncChartRows,
  withTargetUsers,
} from '../static/js/chart-data.js';

function systemPayload() {
  return {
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
}

test('chart descriptors stay consistent and unique', () => {
  const all = [...RUN_BUSINESS_CHARTS, ...RUN_SYSTEM_CHARTS, ...HOST_CHARTS];
  const ids = all.map((descriptor) => descriptor.id);
  assert.equal(new Set(ids).size, ids.length);
  for (const descriptor of all) {
    assert.ok(descriptor.title);
    assert.ok(descriptor.unit);
    assert.ok(Array.isArray(descriptor.series) && descriptor.series.length > 0);
  }
});

test('runBusinessRows maps series points and neutralises bad timestamps', () => {
  const rows = runBusinessRows(
    [
      { t: 1, qps: 10, tps: '2', p95_request_ms: 3, p95_transaction_ms: 4, target_errors: 1, generator_errors: 'x', users: 5 },
      { t: 2 },
      null,
      { t: 'bad' },
    ],
    1000,
  );
  assert.equal(rows.length, 2);
  assert.deepEqual(rows[0], {
    t: 2000,
    qps: 10,
    tps: 2,
    p95_req: 3,
    p95_txn: 4,
    target_errors: 1,
    generator_errors: 0,
    users: 5,
    target_users: null,
  });
  assert.deepEqual(rows[1], {
    t: 3000,
    qps: 0,
    tps: 0,
    p95_req: 0,
    p95_txn: 0,
    target_errors: 0,
    generator_errors: 0,
    users: 0,
    target_users: null,
  });
  assert.deepEqual(runBusinessRows(undefined), []);
  assert.equal(runBusinessRows([{ t: 1 }], Number.NaN)[0].t, 1000);
});

test('runBusinessRows drops the partial final bucket', () => {
  const rows = runBusinessRows([
    { t: 1, qps: 100 },
    { t: 2, qps: 120 },
    { t: 3, qps: 7, partial: true },
  ]);
  assert.equal(rows.length, 2);
  assert.equal(rows[rows.length - 1].t, 2000);
  assert.deepEqual(runBusinessRows([{ t: 1, qps: 5, partial: true }]), []);
});

test('runSystemRows keeps only points that carry system data', () => {
  const rows = runSystemRows([{ t: 1, system: systemPayload() }, { t: 2 }, null, { t: 'x', system: {} }], 500);
  assert.equal(rows.length, 1);
  assert.deepEqual(rows[0], {
    t: 1500,
    cpu: 25,
    mem: 50,
    swap: 10,
    disk_read: 2,
    disk_write: 3,
    read_iops: 100,
    write_iops: 200,
    net_recv: 4,
    net_send: 5,
    rss: 64,
    heap: 32,
    goroutines: 12,
    data_disk: 40,
  });
  const second = runSystemRows([{ t: 1 }, { t: 2, system: {} }], 0);
  assert.equal(second.length, 1);
  assert.equal(second[0].cpu, 0);
  assert.deepEqual(runSystemRows(null), []);
  assert.equal(runSystemRows([{ t: 1, system: {} }], undefined)[0].t, 1000);
  assert.equal(runSystemRows([{ t: 1, system: {} }])[0].t, 1000);
  assert.equal(runSystemRows([{ t: 1, system: {} }], Number.POSITIVE_INFINITY)[0].t, 1000);
});

test('hostRows/hostPointRow convert unix seconds to epoch milliseconds', () => {
  const rows = hostRows([Object.assign({ t: 10 }, systemPayload()), { t: 'x' }, null]);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].t, 10000);
  assert.equal(rows[0].cpu, 25);
  assert.deepEqual(hostRows(undefined), []);
  assert.equal(hostPointRow(null), null);
  assert.equal(hostPointRow({ t: 'x' }), null);
  const point = hostPointRow(Object.assign({ t: 20 }, systemPayload()));
  assert.equal(point.t, 20000);
  assert.equal(point.data_disk, 40);
});

test('withTargetUsers adds a constant target line and ignores bad targets', () => {
  const rows = [{ t: 1 }, { t: 2 }];
  const same = withTargetUsers(rows, 'many');
  assert.equal(same, rows);
  assert.equal(rows[0].target_users, undefined);
  assert.equal(withTargetUsers(rows, '42'), rows);
  assert.equal(rows[0].target_users, 42);
  assert.equal(rows[1].target_users, 42);
});

function fakeChart(initialRows) {
  return {
    rows: initialRows ? initialRows.slice() : [],
    setRows(rows) {
      this.rows = rows.slice();
      this.setRowsCalls = (this.setRowsCalls || 0) + 1;
    },
    appendRow(row) {
      this.rows.push(row);
      this.appended = (this.appended || 0) + 1;
    },
  };
}

test('syncChartRows fills empty charts and appends only newer rows', () => {
  const empty = fakeChart([]);
  syncChartRows(empty, [{ t: 1 }, { t: 2 }]);
  assert.equal(empty.setRowsCalls, 1);
  assert.equal(empty.rows.length, 2);

  const chart = fakeChart([{ t: 10 }]);
  syncChartRows(chart, [{ t: 9 }, { t: 10 }, { t: 11 }, null, { t: NaN }]);
  assert.equal(chart.appended, 2);
  assert.deepEqual(chart.rows.map((row) => row.t), [10, 10, 11]);

  syncChartRows(chart, [{ t: 8 }]);
  assert.equal(chart.appended, 2);

  syncChartRows(null, []);
  syncChartRows(chart, null);
  syncChartRows(chart, undefined);
});

test('lastSystemPoint prefers the newest series system and falls back to generator', () => {
  assert.equal(lastSystemPoint(null), null);
  assert.equal(lastSystemPoint({}), null);
  assert.equal(lastSystemPoint({ series: 'bad' }), null);
  const fromSeries = { a: 1 };
  assert.equal(
    lastSystemPoint({ series: [{ t: 1, system: { a: 0 } }, { t: 2, system: fromSeries }], generator: { system: { b: 2 } } }),
    fromSeries,
  );
  const fromGenerator = { b: 2 };
  assert.equal(lastSystemPoint({ series: [{ t: 1 }], generator: { system: fromGenerator } }), fromGenerator);
  assert.equal(lastSystemPoint({ series: [{ t: 1 }], generator: {} }), null);
});

test('liveSystemSnapshot and runBaseMs handle missing fields', () => {
  assert.equal(liveSystemSnapshot(null), null);
  assert.equal(liveSystemSnapshot({}), null);
  assert.equal(liveSystemSnapshot({ generator: {} }), null);
  const system = { x: 1 };
  assert.equal(liveSystemSnapshot({ generator: { system } }), system);

  assert.ok(Math.abs(runBaseMs(null) - Date.now()) < 5000);
  assert.ok(Math.abs(runBaseMs({ started_at: 'nope' }) - Date.now()) < 5000);
  assert.equal(runBaseMs({ started_at: '2026-01-02T03:04:05.000Z' }), Date.parse('2026-01-02T03:04:05.000Z'));
  assert.equal(runBaseMs({ started_at: 1700000000000 }), 1700000000000);
});
