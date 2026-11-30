import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  groupRows,
  insightCards,
  renderAdvancedTables,
  renderInsightCards,
  statusCodeRows,
  targetMetricRows,
} from '../static/js/report-insights.js';

test('insightCards reports validity, steady, capacity and target metrics', () => {
  assert.deepEqual(insightCards(null), []);
  assert.deepEqual(insightCards({}), []);
  const limited = insightCards({ validity: { ok: false, reasons: ['generator limited', ''] } });
  assert.equal(limited.length, 1);
  assert.equal(limited[0].value, '结论受限');
  assert.equal(limited[0].sub, 'generator limited');
  const valid = insightCards({ validity: { ok: true } });
  assert.equal(valid[0].value, '可用于容量结论');
  assert.match(valid[0].sub, /未发现/);
  const steady = insightCards({ steady: { points: 10, qps: 12.5, p95_request_ms: 40, from_seconds: 5, target_errors: 1 } });
  assert.equal(steady[0].key, 'steady');
  assert.equal(steady[0].tone, 'warn');
  assert.match(steady[0].sub, /P95/);
  const capacity = insightCards({ capacity: { qps: 100, users: 10, sustained_seconds: 30, slo: { p95_ms: 200 } } });
  assert.equal(capacity[0].key, 'capacity');
  assert.equal(capacity[0].tone, 'ok');
  const noCapacity = insightCards({ capacity: { qps: 0, reason: 'no sustained window' } });
  assert.equal(noCapacity[0].value, '未达标');
  assert.equal(noCapacity[0].tone, 'muted');
  const noCapacityReason = insightCards({ capacity: { qps: 0 } });
  assert.equal(noCapacityReason.length, 0);
  const emptyReasons = insightCards({ validity: { ok: false } });
  assert.equal(emptyReasons[0].sub, '');
  const target = insightCards({
    target_metrics: { summary: [{ name: 'cpu' }], samples: [{ values: {} }], errors: 2 },
  });
  assert.equal(target[0].key, 'target');
  assert.equal(target[0].tone, 'warn');
  assert.match(target[0].sub, /2 次失败/);
  const cleanTarget = insightCards({ target_metrics: { summary: [{ name: 'cpu' }], samples: [], errors: 0 } });
  assert.equal(cleanTarget[0].tone, 'ok');
});

test('table row helpers normalize and sort data', () => {
  assert.deepEqual(statusCodeRows(null), []);
  assert.deepEqual(statusCodeRows({ status_codes: 'x' }), []);
  assert.deepEqual(statusCodeRows({}), []);
  assert.deepEqual(
    statusCodeRows({ status_codes: [{ code: 500, count: 2 }, { code: 200, count: 10 }, { code: 0 }] }),
    [{ code: 0, count: 0 }, { code: 200, count: 10 }, { code: 500, count: 2 }],
  );
  assert.deepEqual(groupRows(null), []);
  assert.deepEqual(groupRows({ groups: 'x' }), []);
  assert.deepEqual(groupRows({ groups: [{}] }), [{ name: '', requests: 0, qps: 0, p95: 0, failureRate: 0, transactions: 0, tps: 0 }]);
  assert.deepEqual(groupRows({}), []);
  assert.deepEqual(groupRows({ groups: [{ name: 'g', requests: 2, qps: 1, p95_ms: 5, failure_rate: 0.1, transactions: 1, tps: 0.5 }] }), [
    { name: 'g', requests: 2, qps: 1, p95: 5, failureRate: 0.1, transactions: 1, tps: 0.5 },
  ]);
  assert.deepEqual(targetMetricRows(null), []);
  assert.deepEqual(targetMetricRows({ target_metrics: 'x' }), []);
  assert.deepEqual(targetMetricRows({ target_metrics: { summary: [{}, { name: 'x', min: 'a' }] } }), [
    { name: '', min: 0, mean: 0, max: 0, last: 0, samples: 0 },
    { name: 'x', min: 0, mean: 0, max: 0, last: 0, samples: 0 },
  ]);
  assert.deepEqual(targetMetricRows({}), []);
  assert.deepEqual(targetMetricRows({ target_metrics: { summary: [{ name: 'cpu', min: 1, mean: 2, max: 3, last: 2, samples: 4 }] } }), [
    { name: 'cpu', min: 1, mean: 2, max: 3, last: 2, samples: 4 },
  ]);
});

test('renderInsightCards returns markup only when cards exist', () => {
  assert.equal(renderInsightCards({}), '');
  const markup = renderInsightCards({ validity: { ok: true } }).value;
  assert.match(markup, /report-insights/);
  assert.match(markup, /结果有效性/);
  assert.match(markup, /kpi-tone-ok/);
  const warn = renderInsightCards({ validity: { ok: false } }).value;
  assert.match(warn, /kpi-tone-warn/);
});

test('renderAdvancedTables renders groups, status codes and target metrics', () => {
  assert.equal(renderAdvancedTables({}), '');
  const groups = renderAdvancedTables({ groups: [{ name: 'api', requests: 1, qps: 1, p95_ms: 2, failure_rate: 0, transactions: 1, tps: 1 }] }).value;
  assert.match(groups, /指标分组/);
  assert.match(groups, /api/);
  const statuses = renderAdvancedTables({ status_codes: [{ code: 200, count: 3 }, { code: 500, count: 1 }] }).value;
  assert.match(statuses, /状态码分布/);
  assert.match(statuses, /75.00%/);
  const zeroTotal = renderAdvancedTables({ status_codes: [{ code: 0, count: 0 }] }).value;
  assert.match(zeroTotal, /—/);
  const targets = renderAdvancedTables({ target_metrics: { summary: [{ name: 'cpu', min: 1, mean: 2, max: 3, last: 2, samples: 4 }] } }).value;
  assert.match(targets, /目标侧指标/);
  assert.match(targets, /cpu/);
});

test('renderInsightCards covers unit, tone and empty-sub variants', () => {
  const steady = renderInsightCards({
    steady: { points: 3, qps: 1, p95_request_ms: 2, from_seconds: 1, target_errors: 0 },
  }).value;
  assert.match(steady, /kpi-unit/);
  assert.match(steady, /kpi-tone-ok/);
  const emptySub = renderInsightCards({ validity: { ok: false } }).value;
  assert.match(emptySub, /kpi-tone-warn/);
  assert.doesNotMatch(emptySub, /kpi-unit/);
});

test('insightCards treats missing steady errors and target samples as zero', () => {
  const steady = insightCards({ steady: { points: 1, qps: 1 } });
  assert.equal(steady[0].tone, 'ok');
  const target = insightCards({ target_metrics: { summary: [{ name: 'a' }] } });
  assert.equal(target[0].tone, 'ok');
  assert.match(target[0].sub, /采样 0 次/);
});
