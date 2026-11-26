import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fmtShortHash } from '../static/js/format.js';
import {
  emptyInline,
  healthBadge,
  monoCell,
  qualityBadge,
  renderDefinitionList,
  renderErrorsTable,
  renderHealthTab,
  renderRequestsTable,
  renderTransactionsTable,
  statusBadge,
  typeBadge,
} from '../static/js/views.js';

const text = (safe) => String(safe);

test('badge helpers render tone classes and escaped labels', () => {
  assert.match(text(statusBadge('failed')), /badge-danger/);
  assert.match(text(statusBadge('failed')), /失败/);
  assert.match(text(healthBadge('warn')), /badge-warn/);
  assert.match(text(typeBadge('starlark')), /badge-info/);
  assert.match(text(typeBadge('yaml')), /badge-muted/);
  assert.match(text(typeBadge('other')), /badge-muted.*other/);
  assert.match(text(emptyInline('<x>')), /&lt;x&gt;/);
  assert.match(text(monoCell('a<b')), /class="mono"/);
  assert.equal(fmtShortHash('abcdef'), 'abcdef');
});

test('qualityBadge handles missing, nested and flat quality payloads', () => {
  assert.match(text(qualityBadge(null)), /未知/);
  const nested = text(qualityBadge({ quality: { health_state: 'critical', generator_limited: true } }));
  assert.match(nested, /badge-danger/);
  assert.match(nested, /生成端受限/);
  const flat = text(qualityBadge({ health_state: 'ok', generator_limited: false }));
  assert.match(flat, /badge-ok/);
  assert.doesNotMatch(flat, /生成端受限/);
});

test('renderRequestsTable renders empty state or a data row', () => {
  assert.match(text(renderRequestsTable(undefined)), /暂无请求统计/);
  assert.match(text(renderRequestsTable([])), /暂无请求统计/);
  const row = {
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
  };
  const rendered = text(renderRequestsTable([row]));
  assert.match(rendered, /GET \/health/);
  assert.match(rendered, /1 KB \/ 2 KB/);
  assert.match(rendered, /10\.0%/);
  assert.match(rendered, /12\.5/);
  const withServerRate = text(renderRequestsTable([Object.assign({}, row, { failure_rate: 0.5 })]));
  assert.match(withServerRate, /50\.0%/);
});

test('renderTransactionsTable renders empty state or a data row', () => {
  assert.match(text(renderTransactionsTable(null)), /暂无事务统计/);
  const rendered = text(
    renderTransactionsTable([
      {
        name: 'browse',
        total: 4,
        success: 4,
        target_errors: 0,
        generator_errors: 0,
        tps: 2,
        tps_success: 2,
        p50_ms: 5,
        p95_ms: 6,
        p99_ms: 7,
        max_ms: 8,
      },
    ]),
  );
  assert.match(rendered, /browse/);
  assert.match(rendered, /<td class="num">2<\/td>/);
});

test('renderErrorsTable covers samples, missing samples and empty state', () => {
  assert.match(text(renderErrorsTable('nope')), /没有记录到错误/);
  const time = '2026-01-02T03:04:05Z';
  const rendered = text(
    renderErrorsTable([
      {
        class: 'http_status',
        side: 'target',
        count: 3,
        first_seen: time,
        last_seen: time,
        message: '<boom>',
        sample: '<body>',
      },
      { class: 'timeout', count: 1, first_seen: time, last_seen: time },
    ]),
  );
  assert.match(rendered, /http_status/);
  assert.match(rendered, /目标端/);
  assert.match(rendered, /&lt;boom&gt;/);
  assert.match(rendered, /&lt;body&gt;/);
  assert.match(rendered, /查看/);
  assert.match(rendered, /timeout/);
  assert.match(rendered, /class="muted"/);
});

test('renderHealthTab explains old reports without host metrics', () => {
  const rendered = text(renderHealthTab(null));
  assert.match(rendered, /旧版本无压测机数据/);
  assert.match(rendered, /暂无健康事件/);
  assert.match(rendered, /无质量提示/);
});

test('renderHealthTab renders generator, host, quality note and event data', () => {
  const rendered = text(
    renderHealthTab({
      generator: {
        state: 'warn',
        cpu: 0.25,
        gc_cpu: 0.1,
        sched_p99_ms: 3,
        goroutines: 12,
        heap_mb: 64,
        rss_mb: 128,
        events: [
          { at: '2026-01-02T03:04:05Z', state: 'critical', reason: '<high cpu>', metrics: { cpu: 0.972, note: 'x' } },
        ],
        system: {
          health: 'warn',
          cpu: { total: 0.4 },
          memory: { used_percent: 0.5 },
          data_disk: { used_percent: 0.6 },
          process: { rss_mb: 10, heap_mb: 5, goroutines: 7 },
          warnings: ['<disk pressure>'],
        },
      },
      quality: { health_state: 'warn', generator_limited: true, notes: ['note <a>'] },
    }),
  );
  assert.match(rendered, /warning|警告/);
  assert.match(rendered, /note &lt;a&gt;/);
  assert.match(rendered, /cpu=0\.97 · note=x/);
  assert.match(rendered, /&lt;high cpu&gt;/);
  assert.match(rendered, /note-list-warn/);
});

test('renderHealthTab handles partial snapshots with arrays and metrics fallbacks', () => {
  const rendered = text(
    renderHealthTab({
      generator: {
        state: 'ok',
        events: [{ at: null, state: 'ok', reason: null, metrics: null }],
        system: { warnings: 'not-array' },
      },
      quality: { health_state: 'ok', notes: 'not-array' },
    }),
  );
  assert.match(rendered, /状态/);
  assert.match(rendered, /—/);
  assert.match(rendered, /无质量提示/);
});

test('renderDefinitionList renders rows, compact mode and fallback states', () => {
  assert.match(text(renderDefinitionList(null)), /暂无数据/);
  assert.match(text(renderDefinitionList([], { emptyText: '空列表' })), /空列表/);
  const rendered = text(
    renderDefinitionList(
      [
        null,
        { label: 'a', value: '1' },
        { label: 'b', value: '<x>', mono: true },
        { label: 'c', value: '3' },
      ],
      { compact: true },
    ),
  );
  assert.match(rendered, /compact/);
  assert.match(rendered, /<dt>a<\/dt>/);
  assert.match(rendered, /class="mono"/);
  assert.match(rendered, /&lt;x&gt;/);
  assert.match(rendered, /<dt>c<\/dt>/);
  const plain = text(renderDefinitionList([{ label: 'only', value: 'v' }]));
  assert.doesNotMatch(plain, /compact/);
  assert.match(plain, /<dt>only<\/dt>/);
});
