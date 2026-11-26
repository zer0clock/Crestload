// Formatting and HTML-escaping helpers shared by every page.
// Pure module: no DOM access at import time, safe to import from Node tests.

const ESCAPES = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
};

/** Escape a value for safe interpolation into HTML text or attribute contexts. */
export function escapeHTML(value) {
  if (value === null || value === undefined) return '';
  return String(value).replace(/[&<>"']/g, (ch) => ESCAPES[ch]);
}

/** Marker for strings that have already been escaped or are trusted markup. */
export class SafeHTML {
  constructor(value) {
    this.value = String(value ?? '');
  }
  toString() {
    return this.value;
  }
}

/** Mark trusted markup (never pass untrusted API data here). */
export function raw(value) {
  return value instanceof SafeHTML ? value : new SafeHTML(value);
}

function renderInterpolation(value) {
  if (value === null || value === undefined || value === false) return '';
  if (Array.isArray(value)) return value.map(renderInterpolation).join('');
  if (value instanceof SafeHTML) return value.value;
  return escapeHTML(value);
}

/**
 * Tagged template that escapes every interpolation by default.
 * SafeHTML values and arrays are rendered verbatim; raw() opts out explicitly.
 */
export function html(strings, ...values) {
  let out = '';
  for (let i = 0; i < strings.length; i += 1) {
    out += strings[i];
    if (i < values.length) out += renderInterpolation(values[i]);
  }
  return new SafeHTML(out);
}

export function isFiniteNumber(value) {
  return typeof value === 'number' && Number.isFinite(value);
}

/** Coerce anything to a finite number or undefined. */
export function toNumber(value) {
  if (typeof value === 'number') return Number.isFinite(value) ? value : undefined;
  if (typeof value === 'string' && value.trim() !== '') {
    const n = Number(value);
    return Number.isFinite(n) ? n : undefined;
  }
  return undefined;
}

function groupInteger(text) {
  const negative = text.startsWith('-');
  const body = negative ? text.slice(1) : text;
  const grouped = body.replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  return negative ? '-' + grouped : grouped;
}

/** Thousands-separated number with adaptive decimals, e.g. 12,345.6. */
export function fmtNum(value, digits = 2, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  const abs = Math.abs(value);
  let d = Math.max(0, digits);
  if (abs >= 1000) d = Math.min(d, 1);
  else if (abs >= 100) d = Math.min(d, 2);
  let text;
  if (d === 0) {
    text = String(Math.round(value));
  } else {
    text = value.toFixed(d).replace(/\.?0+$/, '');
    if (text === '' || text === '-') text = '0';
  }
  return groupInteger(text);
}

/** Integer with thousands separators. */
export function fmtInt(value, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  return groupInteger(String(Math.round(value)));
}

/** Rate-like value (QPS/TPS) with one decimal by default. */
export function fmtRate(value, digits = 1) {
  return fmtNum(value, digits);
}

/** Fraction (0.1234) to percentage string (12.34%). */
export function fmtPct(fraction, digits = 2, fallback = '—') {
  if (!isFiniteNumber(fraction)) return fallback;
  const pct = fraction * 100;
  const abs = Math.abs(pct);
  const d = abs >= 100 ? 0 : abs >= 10 ? 1 : digits;
  return pct.toFixed(d) + '%';
}

/** Failure rate from raw counters: (target + generator errors) / total. */
export function calcFailureRate(stats) {
  if (!stats) return NaN;
  if (isFiniteNumber(stats.failure_rate)) return stats.failure_rate;
  const total = toNumber(stats.total) ?? 0;
  if (total <= 0) return 0;
  const errors = (toNumber(stats.target_errors) ?? 0) + (toNumber(stats.generator_errors) ?? 0);
  return errors / total;
}

/** Latency in milliseconds with unit switching (µs / ms / s). */
export function fmtMs(value, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  if (value > 0 && value < 0.01) return fmtNum(value * 1000, 0) + ' µs';
  if (value >= 1000) return fmtNum(value / 1000, 2) + ' s';
  if (value >= 100) return fmtNum(value, 0) + ' ms';
  if (value >= 10) return fmtNum(value, 1) + ' ms';
  return fmtNum(value, 2) + ' ms';
}

function pad2(n) {
  return String(n).padStart(2, '0');
}

/** Duration in seconds as compact text, e.g. "1m 05s". */
export function fmtDuration(seconds, fallback = '—') {
  if (!isFiniteNumber(seconds)) return fallback;
  const total = Math.max(0, Math.round(seconds));
  if (total < 60) return total + 's';
  const m = Math.floor(total / 60);
  const s = total % 60;
  if (m < 60) return m + 'm ' + pad2(s) + 's';
  const h = Math.floor(m / 60);
  return h + 'h ' + pad2(m % 60) + 'm ' + pad2(s) + 's';
}

/** Elapsed seconds as mm:ss / h:mm:ss for chart axes. */
export function fmtClock(seconds, fallback = '—') {
  if (!isFiniteNumber(seconds) || seconds < 0) return fallback;
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return h + ':' + pad2(m) + ':' + pad2(s);
  return pad2(m) + ':' + pad2(s);
}

function parseDate(value) {
  if (value === null || value === undefined || value === '') return null;
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value;
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

/** ISO timestamp as local "YYYY-MM-DD HH:mm:ss". */
export function fmtDateTime(value, fallback = '—') {
  const d = parseDate(value);
  if (!d) return fallback;
  return (
    d.getFullYear() +
    '-' +
    pad2(d.getMonth() + 1) +
    '-' +
    pad2(d.getDate()) +
    ' ' +
    pad2(d.getHours()) +
    ':' +
    pad2(d.getMinutes()) +
    ':' +
    pad2(d.getSeconds())
  );
}

/** ISO timestamp as local time only ("HH:mm:ss"). */
export function fmtTime(value, fallback = '—') {
  const d = parseDate(value);
  if (!d) return fallback;
  return pad2(d.getHours()) + ':' + pad2(d.getMinutes()) + ':' + pad2(d.getSeconds());
}

/** Relative time: 刚刚 / 3 分钟前; older values become a date. */
export function fmtRelative(value, fallback = '—') {
  const d = parseDate(value);
  if (!d) return fallback;
  const diff = (Date.now() - d.getTime()) / 1000;
  if (diff < 10) return '刚刚';
  if (diff < 60) return Math.floor(diff) + ' 秒前';
  if (diff < 3600) return Math.floor(diff / 60) + ' 分钟前';
  if (diff < 86400) return Math.floor(diff / 3600) + ' 小时前';
  return fmtDateTime(value, fallback);
}

/** Byte count as B / KB / MB / GB (1024-based). */
export function fmtBytes(value, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  const abs = Math.abs(value);
  if (abs < 1024) return fmtInt(value) + ' B';
  const units = ['KB', 'MB', 'GB', 'TB'];
  let v = value / 1024;
  let i = 0;
  while (Math.abs(v) >= 1024 && i < units.length - 1) {
    v /= 1024;
    i += 1;
  }
  return fmtNum(v, 1) + ' ' + units[i];
}

export function fmtShortHash(hash, length = 8, fallback = '—') {
  if (!hash) return fallback;
  const text = String(hash);
  return text.length <= length ? text : text.slice(0, length);
}

const STATUS_LABELS = {
  starting: '启动中',
  running: '运行中',
  stopping: '停止中',
  completed: '已完成',
  aborted: '已中止',
  failed: '失败',
  interrupted: '已中断',
};

const STATUS_TONES = {
  starting: 'info',
  running: 'ok',
  stopping: 'warn',
  completed: 'ok',
  aborted: 'warn',
  failed: 'danger',
  interrupted: 'warn',
};

export function fmtStatus(status, fallback = '未知') {
  return STATUS_LABELS[status] ?? (status ? String(status) : fallback);
}

export function statusTone(status) {
  return STATUS_TONES[status] ?? 'muted';
}

const HEALTH_LABELS = { ok: '健康', warn: '警告', critical: '临界' };
const HEALTH_TONES = { ok: 'ok', warn: 'warn', critical: 'danger' };

export function fmtHealth(state, fallback = '未知') {
  return HEALTH_LABELS[state] ?? (state ? String(state) : fallback);
}

export function healthTone(state) {
  return HEALTH_TONES[state] ?? 'muted';
}

const SCRIPT_TYPE_LABELS = { yaml: 'YAML 场景', starlark: 'Starlark 脚本' };

export function fmtScriptType(type, fallback = '未知') {
  return SCRIPT_TYPE_LABELS[type] ?? (type ? String(type) : fallback);
}

const SIDE_LABELS = {
  target: '目标端',
  generator: '生成端',
  script: '脚本',
  scenario: '场景',
  client: '客户端',
};

export function fmtSide(side, fallback = '—') {
  if (!side) return fallback;
  return SIDE_LABELS[String(side).toLowerCase()] ?? String(side);
}

export function fmtBool(value) {
  return value ? '是' : '否';
}

export function fmtText(value, fallback = '—') {
  if (value === null || value === undefined || value === '') return fallback;
  return String(value);
}

/** Uptime seconds as "3d 4h 05m" / "2h 10m" / "45s". */
export function fmtUptime(seconds, fallback = '—') {
  if (!isFiniteNumber(seconds) || seconds < 0) return fallback;
  const total = Math.round(seconds);
  const d = Math.floor(total / 86400);
  const h = Math.floor((total % 86400) / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (d > 0) return d + 'd ' + h + 'h ' + pad2(m) + 'm';
  if (h > 0) return h + 'h ' + pad2(m) + 'm';
  if (m > 0) return m + 'm ' + pad2(s) + 's';
  return s + 's';
}

/** Mebibytes with adaptive unit (MB/GB). */
export function fmtMB(value, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  if (Math.abs(value) >= 1024) return fmtNum(value / 1024, 2) + ' GB';
  return fmtNum(value, value >= 100 ? 0 : 1) + ' MB';
}

/** Throughput in MB/s with adaptive decimals. */
export function fmtMBps(value, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  if (value >= 100) return fmtNum(value, 0) + ' MB/s';
  if (value >= 10) return fmtNum(value, 1) + ' MB/s';
  return fmtNum(value, 2) + ' MB/s';
}

/** IOPS style integer rate. */
export function fmtIOPS(value, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  return fmtInt(value) + ' IOPS';
}

/** Percentage already expressed as 0..100 (system metrics converted). */
export function fmtPctValue(value, digits = 1, fallback = '—') {
  if (!isFiniteNumber(value)) return fallback;
  const abs = Math.abs(value);
  const d = abs >= 100 ? 0 : abs >= 10 ? Math.min(digits, 1) : digits;
  return value.toFixed(d) + '%';
}

/** Percent value 0..1 rendered as e.g. "47.3%". */
export function fmtPctShort(fraction, fallback = '—') {
  if (!isFiniteNumber(fraction)) return fallback;
  return fmtPctValue(fraction * 100, 1, fallback);
}

/**
 * Compact mount point for display: Windows drive roots ("C:\Users\..." -> "C:") and
 * long Unix paths ("/var/lib/gostress/data" -> "/var/.../data" is still noisy, so
 * only the first segment plus last segment is kept). Full path stays in the title.
 */
export function fmtMount(mount, fallback = '—') {
  if (mount === null || mount === undefined || mount === '') return fallback;
  const text = String(mount);
  const drive = /^([A-Za-z]:)(?:[\\/]|$)/.exec(text);
  if (drive) return drive[1];
  if (text.startsWith('/')) {
    const parts = text.split('/').filter(Boolean);
    if (parts.length <= 1) return '/' + (parts[0] || '');
    return '/' + parts[0] + '/…/' + parts[parts.length - 1];
  }
  return text;
}

