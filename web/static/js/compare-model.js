// Pure comparison model for the history compare page: it maps two run
// reports to metric deltas with a better/worse direction per metric.

function num(value) {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : 0;
}

function requestLatency(report) {
  return report && report.latency && report.latency.request ? report.latency.request : {};
}

function transactionLatency(report) {
  return report && report.latency && report.latency.transaction ? report.latency.transaction : {};
}

/** Metrics shown in the compare table, in display order. */
export const COMPARE_METRICS = [
  { key: 'qps', label: 'QPS', unit: 'req/s', higherBetter: true, value: (report) => num(report && report.qps ? report.qps.avg : 0) },
  { key: 'tps', label: 'TPS', unit: 'txn/s', higherBetter: true, value: (report) => num(report && report.tps ? report.tps.avg : 0) },
  { key: 'failure_rate', label: '失败率', percent: true, higherBetter: false, value: (report) => num(report && report.qps ? report.qps.failure_rate : 0) },
  { key: 'p95_request', label: 'P95 请求延迟', ms: true, higherBetter: false, value: (report) => num(requestLatency(report).p95_ms) },
  { key: 'p99_transaction', label: 'P99 事务延迟', ms: true, higherBetter: false, value: (report) => num(transactionLatency(report).p99_ms) },
];

function direction(metric, delta) {
  if (delta === 0) return 'same';
  const improved = metric.higherBetter ? delta > 0 : delta < 0;
  return improved ? 'better' : 'worse';
}

/** Build one compare row per metric. */
export function buildCompareRows(baseReport, candidateReport) {
  return COMPARE_METRICS.map((metric) => {
    const base = metric.value(baseReport);
    const candidate = metric.value(candidateReport);
    const delta = candidate - base;
    const deltaPct = base === 0 ? (candidate === 0 ? 0 : NaN) : (delta / base) * 100;
    return {
      key: metric.key,
      label: metric.label,
      unit: metric.unit || '',
      percent: Boolean(metric.percent),
      ms: Boolean(metric.ms),
      base,
      candidate,
      delta,
      deltaPct,
      direction: direction(metric, delta),
    };
  });
}

/** Summarize how many metrics improved/regressed. */
export function compareSummary(rows) {
  const summary = { better: 0, worse: 0, same: 0 };
  (rows || []).forEach((row) => {
    if (row.direction === 'better') summary.better += 1;
    else if (row.direction === 'worse') summary.worse += 1;
    else summary.same += 1;
  });
  return summary;
}

/** True when the candidate run regressed on at least one metric. */
export function hasRegression(rows) {
  return compareSummary(rows).worse > 0;
}
