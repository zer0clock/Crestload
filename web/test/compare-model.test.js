import { test } from 'node:test';
import assert from 'node:assert/strict';
import { COMPARE_METRICS, buildCompareRows, compareSummary, hasRegression } from '../static/js/compare-model.js';

function report(overrides = {}) {
  return Object.assign(
    {
      run_id: 'r1',
      qps: { avg: 100, failure_rate: 0.01 },
      tps: { avg: 50 },
      latency: { request: { p95_ms: 200 }, transaction: { p99_ms: 400 } },
    },
    overrides,
  );
}

test('buildCompareRows computes deltas and directions', () => {
  const rows = buildCompareRows(
    report(),
    report({ qps: { avg: 150, failure_rate: 0.02 }, tps: { avg: 25 }, latency: { request: { p95_ms: 100 }, transaction: { p99_ms: 800 } } }),
  );
  assert.equal(rows.length, COMPARE_METRICS.length);
  const qps = rows.find((row) => row.key === 'qps');
  assert.equal(qps.base, 100);
  assert.equal(qps.candidate, 150);
  assert.equal(qps.delta, 50);
  assert.equal(qps.deltaPct, 50);
  assert.equal(qps.direction, 'better');
  assert.equal(qps.unit, 'req/s');
  const tps = rows.find((row) => row.key === 'tps');
  assert.equal(tps.direction, 'worse');
  const failure = rows.find((row) => row.key === 'failure_rate');
  assert.equal(failure.percent, true);
  assert.equal(failure.direction, 'worse');
  const p95 = rows.find((row) => row.key === 'p95_request');
  assert.equal(p95.ms, true);
  assert.equal(p95.direction, 'better');
  const p99 = rows.find((row) => row.key === 'p99_transaction');
  assert.equal(p99.direction, 'worse');
  const improvedFailure = buildCompareRows(report(), report({ qps: { avg: 100, failure_rate: 0 } }));
  assert.equal(improvedFailure.find((row) => row.key === 'failure_rate').direction, 'better');
  const improvedLatency = buildCompareRows(report(), report({ latency: { request: { p95_ms: 100 }, transaction: { p99_ms: 100 } } }));
  assert.equal(improvedLatency.find((row) => row.key === 'p95_request').direction, 'better');
});

test('buildCompareRows handles equal, missing and zero-base values', () => {
  const same = buildCompareRows(report(), report());
  assert.ok(same.every((row) => row.delta === 0 && row.direction === 'same'));
  assert.equal(same[0].deltaPct, 0);
  const empty = buildCompareRows(null, undefined);
  assert.ok(empty.every((row) => row.base === 0 && row.candidate === 0));
  const zeroBase = buildCompareRows(report({ qps: { avg: 0 } }), report({ qps: { avg: 5 } }));
  assert.ok(Number.isNaN(zeroBase[0].deltaPct));
  assert.equal(zeroBase[0].direction, 'better');
  const zeroBoth = buildCompareRows(report({ qps: { avg: 0 } }), report({ qps: { avg: 0 } }));
  assert.equal(zeroBoth[0].deltaPct, 0);
});

test('compareSummary and hasRegression count directions', () => {
  const rows = buildCompareRows(report(), report({ qps: { avg: 150, failure_rate: 0.5 }, tps: { avg: 25 } }));
  const summary = compareSummary(rows);
  assert.equal(summary.better + summary.worse + summary.same, rows.length);
  assert.ok(summary.worse > 0);
  assert.equal(hasRegression(rows), true);
  assert.equal(hasRegression(buildCompareRows(report(), report())), false);
  assert.deepEqual(compareSummary(null), { better: 0, worse: 0, same: 0 });
});
