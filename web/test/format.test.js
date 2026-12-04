import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  SafeHTML,
  calcFailureRate,
  escapeHTML,
  fmtBool,
  fmtBytes,
  fmtClock,
  fmtDateTime,
  fmtDuration,
  fmtHealth,
  fmtIOPS,
  fmtInt,
  fmtMB,
  fmtMBps,
  fmtMount,
  fmtMs,
  fmtNum,
  fmtPct,
  fmtPctShort,
  fmtPctValue,
  fmtRate,
  fmtRelative,
  fmtScriptType,
  fmtShortHash,
  fmtSide,
  fmtStatus,
  fmtText,
  fmtTime,
  fmtUptime,
  healthTone,
  html,
  isFiniteNumber,
  raw,
  statusTone,
  toNumber,
} from '../static/js/format.js';

test('escapeHTML escapes every dangerous character and ignores nullish values', () => {
  assert.equal(escapeHTML('&<>"\''), '&amp;&lt;&gt;&quot;&#39;');
  assert.equal(escapeHTML(null), '');
  assert.equal(escapeHTML(undefined), '');
  assert.equal(escapeHTML(0), '0');
  assert.equal(escapeHTML({ toString: () => '<x>' }), '&lt;x&gt;');
});

test('SafeHTML stringifies and raw() only wraps plain values', () => {
  assert.equal(String(new SafeHTML('<b>')), '<b>');
  assert.equal(String(new SafeHTML(null)), '');
  const safe = raw('<i>');
  assert.ok(safe instanceof SafeHTML);
  assert.equal(raw(safe), safe);
  assert.equal(String(safe), '<i>');
});

test('html template escapes interpolations unless they are SafeHTML/arrays/nullish', () => {
  assert.equal(String(html`<p>${'<x>'}</p>`), '<p>&lt;x&gt;</p>');
  assert.equal(String(html`<p>${raw('<b>x</b>')}</p>`), '<p><b>x</b></p>');
  assert.equal(String(html`<p>${null}${undefined}${false}ok</p>`), '<p>ok</p>');
  assert.equal(String(html`<p>${['<a>', raw('<b>')]}</p>`), '<p>&lt;a&gt;<b></p>');
  assert.equal(String(html`plain`), 'plain');
  assert.equal(String(html`${42}</p>`), '42</p>');
});

test('isFiniteNumber and toNumber coerce the documented inputs', () => {
  assert.equal(isFiniteNumber(1), true);
  assert.equal(isFiniteNumber(NaN), false);
  assert.equal(isFiniteNumber('1'), false);
  assert.equal(toNumber(1.5), 1.5);
  assert.equal(toNumber(Infinity), undefined);
  assert.equal(toNumber(' 2.5 '), 2.5);
  assert.equal(toNumber('  '), undefined);
  assert.equal(toNumber('abc'), undefined);
  assert.equal(toNumber(true), undefined);
  assert.equal(toNumber(null), undefined);
});

test('fmtNum groups thousands, adapts decimals and degrades to fallback', () => {
  assert.equal(fmtNum(1234567.8, 2), '1,234,567.8');
  assert.equal(fmtNum(1234.56, 2), '1,234.6');
  assert.equal(fmtNum(123.456, 2), '123.46');
  assert.equal(fmtNum(12.345, 2), '12.35');
  assert.equal(fmtNum(0, 0), '0');
  assert.equal(fmtNum(-1234.5, 2), '-1,234.5');
  assert.equal(fmtNum(NaN), '—');
  assert.equal(fmtNum('12'), '—');
  assert.equal(fmtNum(10, -3), '10');
  assert.equal(fmtNum(0.5, 2), '0.5');
});

test('integer/rate helpers reuse the numeric formatting rules', () => {
  assert.equal(fmtInt(1234.6), '1,235');
  assert.equal(fmtInt(-9876.2), '-9,876');
  assert.equal(fmtInt(NaN, 'n/a'), 'n/a');
  assert.equal(fmtRate(1234.56), '1,234.6');
  assert.equal(fmtRate(undefined), '—');
});

test('fmtPct scales fractions and picks decimals by magnitude', () => {
  assert.equal(fmtPct(0.09234), '9.23%');
  assert.equal(fmtPct(0.5, 3), '50.0%');
  assert.equal(fmtPct(1), '100%');
  assert.equal(fmtPct(0.05), '5.00%');
  assert.equal(fmtPct(NaN), '—');
});

test('calcFailureRate prefers the server failure_rate and falls back to counters', () => {
  assert.ok(Number.isNaN(calcFailureRate(null)));
  assert.ok(Number.isNaN(calcFailureRate(undefined)));
  assert.equal(calcFailureRate({ failure_rate: 0.25 }), 0.25);
  assert.equal(calcFailureRate({ total: 0 }), 0);
  assert.equal(calcFailureRate({ total: -1 }), 0);
  assert.equal(calcFailureRate({ total: 10, target_errors: 2, generator_errors: 1 }), 0.3);
  assert.equal(calcFailureRate({ total: 10, target_errors: '2' }), 0.2);
  assert.equal(calcFailureRate({ total: 10 }), 0);
  assert.equal(calcFailureRate({ target_errors: 1 }), 0);
});

test('fmtMs switches units across the full latency range', () => {
  assert.equal(fmtMs(0.005), '5 µs');
  assert.equal(fmtMs(0), '0 ms');
  assert.equal(fmtMs(5.55), '5.55 ms');
  assert.equal(fmtMs(42.4), '42.4 ms');
  assert.equal(fmtMs(123.6), '124 ms');
  assert.equal(fmtMs(1500), '1.5 s');
  assert.equal(fmtMs(NaN), '—');
});

test('fmtDuration formats seconds/minutes/hours with zero padding', () => {
  assert.equal(fmtDuration(0), '0s');
  assert.equal(fmtDuration(-5), '0s');
  assert.equal(fmtDuration(59.6), '1m 00s');
  assert.equal(fmtDuration(125), '2m 05s');
  assert.equal(fmtDuration(3665), '1h 01m 05s');
  assert.equal(fmtDuration(NaN), '—');
});

test('fmtClock renders mm:ss and h:mm:ss, rejecting negatives', () => {
  assert.equal(fmtClock(0), '00:00');
  assert.equal(fmtClock(65.4), '01:05');
  assert.equal(fmtClock(3725), '1:02:05');
  assert.equal(fmtClock(-1), '—');
  assert.equal(fmtClock(undefined), '—');
});

test('date/time formatters handle empty, invalid and Date inputs', () => {
  const date = new Date(2026, 0, 2, 3, 4, 5);
  assert.equal(fmtDateTime(null), '—');
  assert.equal(fmtDateTime(''), '—');
  assert.equal(fmtDateTime('not-a-date'), '—');
  assert.equal(fmtDateTime(new Date('invalid')), '—');
  assert.equal(fmtDateTime(date), '2026-01-02 03:04:05');
  assert.equal(fmtTime(date), '03:04:05');
  assert.equal(fmtTime('nope'), '—');
});

test('fmtRelative buckets the elapsed time', () => {
  const ago = (seconds) => new Date(Date.now() - seconds * 1000).toISOString();
  assert.equal(fmtRelative(ago(2)), '刚刚');
  assert.equal(fmtRelative(ago(30)), '30 秒前');
  assert.equal(fmtRelative(ago(300)), '5 分钟前');
  assert.equal(fmtRelative(ago(7200)), '2 小时前');
  assert.match(fmtRelative(ago(3 * 86400)), /^\d{4}-\d{2}-\d{2} /);
  assert.equal(fmtRelative('bad'), '—');
});

test('fmtBytes scales 1024-based units including negatives', () => {
  assert.equal(fmtBytes(512), '512 B');
  assert.equal(fmtBytes(2048), '2 KB');
  assert.equal(fmtBytes(-2048), '-2 KB');
  assert.equal(fmtBytes(5 * 1024 * 1024), '5 MB');
  assert.equal(fmtBytes(3 * 1024 ** 4), '3 TB');
  assert.equal(fmtBytes(2048 * 1024 ** 4), '2,048 TB');
  assert.equal(fmtBytes(NaN), '—');
});

test('fmtShortHash and status/health/script helpers fall back gracefully', () => {
  assert.equal(fmtShortHash(''), '—');
  assert.equal(fmtShortHash(null), '—');
  assert.equal(fmtShortHash('abcdef0123456789'), 'abcdef01');
  assert.equal(fmtShortHash('abc'), 'abc');
  assert.equal(fmtShortHash('abcdef0123456789', 4), 'abcd');
  assert.equal(fmtStatus('running'), '运行中');
  assert.equal(fmtStatus('weird'), 'weird');
  assert.equal(fmtStatus(''), '未知');
  assert.equal(statusTone('failed'), 'danger');
  assert.equal(statusTone('weird'), 'muted');
  assert.equal(fmtHealth('critical'), '临界');
  assert.equal(fmtHealth('other'), 'other');
  assert.equal(fmtHealth(null), '未知');
  assert.equal(healthTone('warn'), 'warn');
  assert.equal(healthTone('other'), 'muted');
  assert.equal(fmtScriptType('yaml'), 'YAML 场景');
  assert.equal(fmtScriptType('starlark'), 'Starlark 脚本');
  assert.equal(fmtScriptType('x'), 'x');
  assert.equal(fmtScriptType(null), '未知');
});

test('fmtSide, fmtBool and fmtText are total for API data', () => {
  assert.equal(fmtSide(null), '—');
  assert.equal(fmtSide('TARGET'), '目标端');
  assert.equal(fmtSide('client'), '客户端');
  assert.equal(fmtSide('custom'), 'custom');
  assert.equal(fmtBool(true), '是');
  assert.equal(fmtBool(''), '否');
  assert.equal(fmtText(null), '—');
  assert.equal(fmtText('', 'x'), 'x');
  assert.equal(fmtText(0), '0');
});

test('fmtUptime degrades from days to seconds', () => {
  assert.equal(fmtUptime(45), '45s');
  assert.equal(fmtUptime(90), '1m 30s');
  assert.equal(fmtUptime(3700), '1h 01m');
  assert.equal(fmtUptime(90061), '1d 1h 01m');
  assert.equal(fmtUptime(-1), '—');
  assert.equal(fmtUptime(NaN), '—');
});

test('fmtMB, fmtMBps and fmtIOPS cover both unit branches', () => {
  assert.equal(fmtMB(512.4), '512 MB');
  assert.equal(fmtMB(55.55), '55.5 MB');
  assert.equal(fmtMB(2048), '2 GB');
  assert.equal(fmtMB(NaN), '—');
  assert.equal(fmtMBps(150), '150 MB/s');
  assert.equal(fmtMBps(15.24), '15.2 MB/s');
  assert.equal(fmtMBps(1.234), '1.23 MB/s');
  assert.equal(fmtMBps(null), '—');
  assert.equal(fmtIOPS(1234.6), '1,235 IOPS');
  assert.equal(fmtIOPS('x'), '—');
});

test('fmtPctValue/fmtPctShort keep percentage magnitudes readable', () => {
  assert.equal(fmtPctValue(123.6), '124%');
  assert.equal(fmtPctValue(12.34), '12.3%');
  assert.equal(fmtPctValue(4.26), '4.3%');
  assert.equal(fmtPctValue(4.26, 0), '4%');
  assert.equal(fmtPctValue(NaN), '—');
  assert.equal(fmtPctShort(0.473), '47.3%');
  assert.equal(fmtPctShort(undefined), '—');
});

test('fmtMount compacts Windows drives, unix mounts and passthrough values', () => {
  assert.equal(fmtMount('C:\\Users\\x'), 'C:');
  assert.equal(fmtMount('D:'), 'D:');
  assert.equal(fmtMount('/'), '/');
  assert.equal(fmtMount('/var'), '/var');
  assert.equal(fmtMount('/var/lib/crestload/data'), '/var/…/data');
  assert.equal(fmtMount('relative/path'), 'relative/path');
  assert.equal(fmtMount(null), '—');
  assert.equal(fmtMount(''), '—');
  assert.equal(fmtMount(123), '123');
});
