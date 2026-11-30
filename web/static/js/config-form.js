// Pure parsing/validation for the run configuration form. No DOM access, so
// the payload builder and validators are unit-testable with Node.

import { isFiniteNumber, toNumber } from './format.js';

export const RUN_LIMITS = {
  usersMin: 1,
  usersMax: 1000000,
  spawnRateMax: 1000000,
  durationMax: 14400,
  timeoutMin: 100,
  timeoutMax: 300000,
  thinkMax: 600000,
  maxConnsMax: 200000,
  nameMax: 120,
  headerCountMax: 100,
  variableCountMax: 200,
  variableKeyMax: 128,
  variableValueMax: 4096,
  seedSafeMax: Number.MAX_SAFE_INTEGER,
};

export const RUN_FORM_DEFAULTS = {
  name: '',
  scriptId: '',
  baseUrl: '',
  wsBaseUrl: '',
  users: 100,
  spawnRate: 10,
  durationSeconds: 60,
  thinkEnabled: false,
  thinkMin: 0,
  thinkMax: 0,
  timeoutMs: 10000,
  connectTimeoutMs: 5000,
  maxConns: '',
  followRedirects: true,
  http2: false,
  tlsSkip: false,
  headersText: '',
  variablesText: '',
  seed: '',
  thresholdsText: '',
  executor: '',
  stagesText: '',
  preAllocatedVUs: '',
  gracefulStopSeconds: '',
  warmupSeconds: '',
};

export const PROFILE_EXECUTORS = ['constant-vus', 'ramping-vus', 'constant-arrival-rate', 'ramping-arrival-rate'];

export const THRESHOLD_GLOBAL_STATS = [
  'qps', 'qps_success', 'tps', 'tps_success', 'failure_rate', 'dropped_iterations',
  'latency_request_p50', 'latency_request_p95', 'latency_request_p99',
  'latency_transaction_p50', 'latency_transaction_p95', 'latency_transaction_p99',
];

export const THRESHOLD_SCOPED_STATS = ['p50', 'p90', 'p95', 'p99', 'p999', 'avg', 'max', 'count', 'rate'];
export const THRESHOLD_SCOPES = ['request', 'transaction', 'group', 'custom'];
export const THRESHOLD_MAX = 50;

/** Build the initial form values from GET /system defaults. */
export function initialRunFormValues(defaults) {
  const values = Object.assign({}, RUN_FORM_DEFAULTS);
  if (!defaults || typeof defaults !== 'object') return values;
  if (isFiniteNumber(defaults.users)) values.users = defaults.users;
  if (isFiniteNumber(defaults.spawn_rate)) values.spawnRate = defaults.spawn_rate;
  if (isFiniteNumber(defaults.duration_seconds)) values.durationSeconds = defaults.duration_seconds;
  const http = defaults.http && typeof defaults.http === 'object' ? defaults.http : {};
  if (isFiniteNumber(http.timeout_ms)) values.timeoutMs = http.timeout_ms;
  if (isFiniteNumber(http.connect_timeout_ms)) values.connectTimeoutMs = http.connect_timeout_ms;
  if (isFiniteNumber(http.max_conns_per_host) && http.max_conns_per_host > 0) {
    values.maxConns = String(http.max_conns_per_host);
  }
  if (typeof http.follow_redirects === 'boolean') values.followRedirects = http.follow_redirects;
  if (typeof http.http2 === 'boolean') values.http2 = http.http2;
  if (typeof http.tls_insecure_skip_verify === 'boolean') values.tlsSkip = http.tls_insecure_skip_verify;
  if (http.headers && typeof http.headers === 'object') values.headersText = formatHeadersText(http.headers);
  if (defaults.think_time_ms && typeof defaults.think_time_ms === 'object') {
    values.thinkEnabled = true;
    values.thinkMin = defaults.think_time_ms.min_ms ?? 0;
    values.thinkMax = defaults.think_time_ms.max_ms ?? 0;
  }
  if (defaults.variables && typeof defaults.variables === 'object') {
    values.variablesText = formatVariablesText(defaults.variables);
  }
  return values;
}

/** Render a headers map as pretty JSON text. */
export function formatHeadersText(headers) {
  if (!headers || typeof headers !== 'object') return '';
  const keys = Object.keys(headers);
  if (keys.length === 0) return '';
  try {
    return JSON.stringify(headers, null, 2);
  } catch (error) {
    return '';
  }
}

/** Render a variables map as key=value lines. */
export function formatVariablesText(variables) {
  if (!variables || typeof variables !== 'object') return '';
  return Object.entries(variables)
    .map(([key, value]) => key + '=' + value)
    .join('\n');
}

/** Parse key=value lines (blank lines and # comments ignored). */
export function parseKeyValueLines(text) {
  const values = {};
  const errors = [];
  const lines = String(text ?? '').split(/\r?\n/);
  lines.forEach((rawLine, index) => {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) return;
    const eq = line.indexOf('=');
    if (eq <= 0) {
      errors.push('第 ' + (index + 1) + ' 行格式应为 key=value');
      return;
    }
    const key = line.slice(0, eq).trim();
    let value = line.slice(eq + 1).trim();
    if (value.length >= 2 && value.startsWith('"') && value.endsWith('"')) value = value.slice(1, -1);
    values[key] = value;
  });
  return { values, errors };
}

/** Parse the custom headers textarea as a JSON object of strings. */
export function parseHeadersText(text) {
  const source = String(text ?? '').trim();
  if (!source) return { headers: {}, error: '' };
  let parsed;
  try {
    parsed = JSON.parse(source);
  } catch (error) {
    return { headers: {}, error: 'Headers JSON 解析失败：' + error.message };
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { headers: {}, error: 'Headers 必须是 JSON 对象，例如 {"X-Token": "abc"}' };
  }
  const headers = {};
  for (const [rawName, rawValue] of Object.entries(parsed)) {
    const name = String(rawName).trim();
    if (!name) return { headers: {}, error: 'Header 名称不能为空' };
    const kind = typeof rawValue;
    if (kind !== 'string' && kind !== 'number' && kind !== 'boolean') {
      return { headers: {}, error: 'Header "' + name + '" 的值必须是字符串' };
    }
    headers[name] = String(rawValue);
  }
  if (Object.keys(headers).length > RUN_LIMITS.headerCountMax) {
    return { headers: {}, error: '自定义 headers 最多 ' + RUN_LIMITS.headerCountMax + ' 个' };
  }
  return { headers, error: '' };
}

function parseInteger(value) {
  if (typeof value === 'number') return Number.isInteger(value) ? value : undefined;
  const text = String(value ?? '').trim();
  if (!text) return undefined;
  if (!/^-?\d+$/.test(text)) return undefined;
  const number = Number(text);
  return Number.isSafeInteger(number) ? number : undefined;
}

function validateBaseUrl(baseUrl, errors) {
  if (!baseUrl) return;
  let parsed;
  try {
    parsed = new URL(baseUrl);
  } catch (error) {
    errors.push('base_url 不是合法 URL');
    return;
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    errors.push('base_url 必须以 http:// 或 https:// 开头');
  }
  if (!parsed.host) errors.push('base_url 必须包含主机名');
}

function validateWSBaseUrl(wsBaseUrl, errors) {
  if (!wsBaseUrl) return;
  let parsed;
  try {
    parsed = new URL(wsBaseUrl);
  } catch (error) {
    errors.push('ws_base_url 不是合法 URL');
    return;
  }
  if (parsed.protocol !== 'ws:' && parsed.protocol !== 'wss:') {
    errors.push('ws_base_url 必须以 ws:// 或 wss:// 开头');
  }
  if (!parsed.host) errors.push('ws_base_url 必须包含主机名');
  if ((parsed.pathname && parsed.pathname !== '/') || parsed.search || parsed.hash) {
    errors.push('ws_base_url 只支持 ws(s)://host:port，不能带 path/query/fragment');
  }
}

const THRESHOLD_OPS = { '<': 'lt', '<=': 'lte', '>': 'gt', '>=': 'gte', lt: 'lt', lte: 'lte', gt: 'gt', gte: 'gte' };

/** Parse the thresholds textarea (one assertion per line). */
export function parseThresholdsText(text) {
  const thresholds = [];
  const errors = [];
  String(text ?? '').split(/\r?\n/).forEach((rawLine, index) => {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) return;
    const parts = line.split(/\s+/);
    if (parts.length < 3 || parts.length > 4) {
      errors.push('第 ' + (index + 1) + ' 行：格式应为 stat op value [abort]');
      return;
    }
    const [metric, rawOp, rawValue, flag] = parts;
    const op = THRESHOLD_OPS[rawOp.toLowerCase()];
    if (!op) {
      errors.push('第 ' + (index + 1) + ' 行：不支持的操作符 ' + rawOp);
      return;
    }
    const value = Number(rawValue);
    if (!Number.isFinite(value)) {
      errors.push('第 ' + (index + 1) + ' 行：阈值必须是数字');
      return;
    }
    let scope = '';
    let name = '';
    let stat = metric.toLowerCase();
    const dot = metric.lastIndexOf('.');
    if (dot > 0) {
      const left = metric.slice(0, dot);
      stat = metric.slice(dot + 1).toLowerCase();
      const colon = left.indexOf(':');
      if (colon > 0) {
        scope = left.slice(0, colon).toLowerCase();
        name = left.slice(colon + 1);
      } else {
        errors.push('第 ' + (index + 1) + ' 行：带作用域的指标应写成 scope:name.stat');
        return;
      }
    }
    if (scope) {
      if (!THRESHOLD_SCOPES.includes(scope)) {
        errors.push('第 ' + (index + 1) + ' 行：不支持的作用域 ' + scope);
        return;
      }
      if (!name) {
        errors.push('第 ' + (index + 1) + ' 行：作用域后必须带指标名称');
        return;
      }
      if (!THRESHOLD_SCOPED_STATS.includes(stat)) {
        errors.push('第 ' + (index + 1) + ' 行：不支持的统计量 ' + stat);
        return;
      }
    } else if (!THRESHOLD_GLOBAL_STATS.includes(stat)) {
      errors.push('第 ' + (index + 1) + ' 行：不支持的统计量 ' + stat);
      return;
    }
    if (flag !== undefined && flag !== 'abort') {
      errors.push('第 ' + (index + 1) + ' 行：末尾只能是 abort');
      return;
    }
    const threshold = { stat, op, value };
    if (scope) {
      threshold.scope = scope;
      threshold.name = name;
    }
    if (flag === 'abort') threshold.abort_on_fail = true;
    thresholds.push(threshold);
  });
  if (thresholds.length > THRESHOLD_MAX) {
    errors.push('阈值最多 ' + THRESHOLD_MAX + ' 条');
    return { thresholds: [], errors };
  }
  return { thresholds, errors };
}

/** Parse the profile stages textarea (target,duration_seconds per line). */
export function parseStagesText(text) {
  const stages = [];
  const errors = [];
  String(text ?? '').split(/\r?\n/).forEach((rawLine, index) => {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) return;
    const parts = line.split(/[\s,]+/);
    if (parts.length !== 2) {
      errors.push('第 ' + (index + 1) + ' 行：格式应为 target,duration_seconds');
      return;
    }
    const target = Number(parts[0]);
    const duration = parseInteger(parts[1]);
    if (!Number.isFinite(target) || target < 0 || target > 1000000) {
      errors.push('第 ' + (index + 1) + ' 行：target 必须是 0 – 1,000,000 的数字');
      return;
    }
    if (duration === undefined || duration < 1 || duration > 14400) {
      errors.push('第 ' + (index + 1) + ' 行：duration_seconds 必须是 1 – 14400 的整数');
      return;
    }
    stages.push({ target, duration_seconds: duration });
  });
  return { stages, errors };
}

/** Build the profile object from form values (undefined means legacy mode). */
export function buildProfile(input) {
  const executor = String(input.executor ?? '').trim();
  if (!executor) return { profile: undefined, errors: [] };
  const errors = [];
  if (!PROFILE_EXECUTORS.includes(executor)) errors.push('不支持的执行器 ' + executor);
  const parsed = parseStagesText(input.stagesText);
  errors.push.apply(errors, parsed.errors);
  if (parsed.stages.length === 0) errors.push('负载模型至少需要一个阶段');
  let total = 0;
  parsed.stages.forEach((stage) => {
    total += stage.duration_seconds;
  });
  if (total > 14400) errors.push('负载模型总时长不能超过 14400 秒');
  const ramp = executor === 'ramping-vus' || executor === 'ramping-arrival-rate';
  if (!ramp && parsed.stages.length > 1) errors.push('该执行器只允许一个阶段');
  const arrival = executor === 'constant-arrival-rate' || executor === 'ramping-arrival-rate';
  if (!arrival) {
    parsed.stages.forEach((stage, index) => {
      if (!Number.isInteger(stage.target)) {
        errors.push('第 ' + (index + 1) + ' 个阶段的 target 必须是整数 VU 数');
      }
    });
  }
  const profile = { executor, stages: parsed.stages };
  const preAllocated = parseInteger(input.preAllocatedVUs);
  if (arrival) {
    if (preAllocated === undefined || preAllocated < 1 || preAllocated > 1000000) {
      errors.push('到达率模型需要 pre_allocated_vus（1 – 1,000,000）');
    } else {
      profile.pre_allocated_vus = preAllocated;
    }
  } else if (String(input.preAllocatedVUs ?? '').trim()) {
    errors.push('pre_allocated_vus 只适用于到达率模型');
  }
  const gracefulText = String(input.gracefulStopSeconds ?? '').trim();
  if (gracefulText) {
    const graceful = parseInteger(gracefulText);
    if (graceful === undefined || graceful < 0 || graceful > 3600) {
      errors.push('graceful_stop_seconds 必须是 0 – 3600 的整数');
    } else {
      profile.graceful_stop_seconds = graceful;
    }
  }
  return { profile, errors };
}

/** Validate raw form values; returns human readable error strings. */
export function validateRunForm(values) {
  const input = values || {};
  const errors = [];

  if (!String(input.scriptId || '').trim()) errors.push('请选择要运行的脚本');
  const name = String(input.name ?? '').trim();
  if (name.length > RUN_LIMITS.nameMax) errors.push('运行名称最多 ' + RUN_LIMITS.nameMax + ' 个字符');
  validateBaseUrl(String(input.baseUrl ?? '').trim(), errors);
  validateWSBaseUrl(String(input.wsBaseUrl ?? '').trim(), errors);

  const users = parseInteger(input.users);
  if (users === undefined) errors.push('users 必须是整数');
  else if (users < RUN_LIMITS.usersMin || users > RUN_LIMITS.usersMax) {
    errors.push('users 必须在 ' + RUN_LIMITS.usersMin + ' 到 ' + RUN_LIMITS.usersMax + ' 之间');
  }

  const spawnRate = toNumber(input.spawnRate);
  if (spawnRate === undefined || !(spawnRate > 0) || spawnRate > RUN_LIMITS.spawnRateMax) {
    errors.push('spawn_rate 必须大于 0 且不超过 ' + RUN_LIMITS.spawnRateMax);
  }

  const duration = parseInteger(input.durationSeconds);
  if (duration === undefined) errors.push('duration_seconds 必须是整数');
  else if (duration < 0 || duration > RUN_LIMITS.durationMax) {
    errors.push('duration_seconds 必须在 0 到 ' + RUN_LIMITS.durationMax + ' 之间（0 表示手动停止）');
  }

  if (input.thinkEnabled) {
    const min = parseInteger(input.thinkMin);
    const max = parseInteger(input.thinkMax);
    if (min === undefined || max === undefined) errors.push('思考时间必须是整数毫秒');
    else if (min < 0 || max < min || max > RUN_LIMITS.thinkMax) {
      errors.push('思考时间需满足 0 ≤ 最小 ≤ 最大 ≤ ' + RUN_LIMITS.thinkMax + ' ms');
    }
  }

  const timeout = parseInteger(input.timeoutMs);
  if (timeout === undefined || timeout < RUN_LIMITS.timeoutMin || timeout > RUN_LIMITS.timeoutMax) {
    errors.push('HTTP timeout 必须在 ' + RUN_LIMITS.timeoutMin + ' 到 ' + RUN_LIMITS.timeoutMax + ' ms 之间');
  }
  const connectTimeout = parseInteger(input.connectTimeoutMs);
  if (
    connectTimeout === undefined ||
    connectTimeout < RUN_LIMITS.timeoutMin ||
    connectTimeout > RUN_LIMITS.timeoutMax
  ) {
    errors.push('连接超时必须在 ' + RUN_LIMITS.timeoutMin + ' 到 ' + RUN_LIMITS.timeoutMax + ' ms 之间');
  }

  const maxConnsText = String(input.maxConns ?? '').trim();
  if (maxConnsText) {
    const maxConns = parseInteger(maxConnsText);
    if (maxConns === undefined || maxConns < 1 || maxConns > RUN_LIMITS.maxConnsMax) {
      errors.push('max_conns 必须是 1 到 ' + RUN_LIMITS.maxConnsMax + ' 之间的整数');
    }
  }

  const headersResult = parseHeadersText(input.headersText);
  if (headersResult.error) errors.push(headersResult.error);

  const variablesResult = parseKeyValueLines(input.variablesText);
  if (variablesResult.errors.length > 0) errors.push.apply(errors, variablesResult.errors);
  const variableEntries = Object.entries(variablesResult.values);
  if (variableEntries.length > RUN_LIMITS.variableCountMax) {
    errors.push('variables 最多 ' + RUN_LIMITS.variableCountMax + ' 个');
  }
  for (const [key, value] of variableEntries) {
    if (key.length > RUN_LIMITS.variableKeyMax) {
      errors.push('变量名过长（最多 ' + RUN_LIMITS.variableKeyMax + ' 字符）：' + key);
    }
    if (value.length > RUN_LIMITS.variableValueMax) {
      errors.push('变量值过长（最多 ' + RUN_LIMITS.variableValueMax + ' 字符）：' + key);
    }
  }

  const seedText = String(input.seed ?? '').trim();
  if (seedText) {
    const seed = parseInteger(seedText);
    if (seed === undefined) errors.push('seed 必须是安全范围内的整数（最多 16 位十进制）');
  }

  const thresholdResult = parseThresholdsText(input.thresholdsText);
  errors.push.apply(errors, thresholdResult.errors);
  const profileResult = buildProfile(input);
  errors.push.apply(errors, profileResult.errors);
  const warmupText = String(input.warmupSeconds ?? '').trim();
  if (warmupText) {
    const warmup = parseInteger(warmupText);
    if (warmup === undefined || warmup < 0 || warmup > 14400) {
      errors.push('warmup_seconds 必须是 0 – 14400 的整数');
    }
  }

  return errors;
}

/** Build the POST /runs payload from form values. */
export function buildRunConfig(values) {
  const input = values || {};
  const errors = validateRunForm(input);
  const headersResult = parseHeadersText(input.headersText);
  const variablesResult = parseKeyValueLines(input.variablesText);

  const maxConnsText = String(input.maxConns ?? '').trim();
  const maxConns = parseInteger(maxConnsText);

  const config = {
    script_id: String(input.scriptId || '').trim(),
    users: parseInteger(input.users) ?? 0,
    spawn_rate: toNumber(input.spawnRate) ?? 0,
    duration_seconds: parseInteger(input.durationSeconds) ?? 0,
    http: {
      timeout_ms: parseInteger(input.timeoutMs) ?? 0,
      connect_timeout_ms: parseInteger(input.connectTimeoutMs) ?? 0,
      max_conns_per_host: maxConns === undefined ? 0 : maxConns,
      follow_redirects: Boolean(input.followRedirects),
      http2: Boolean(input.http2),
      tls_insecure_skip_verify: Boolean(input.tlsSkip),
    },
  };

  const name = String(input.name ?? '').trim();
  if (name) config.name = name;
  const baseUrl = String(input.baseUrl ?? '').trim();
  if (baseUrl) config.base_url = baseUrl;
  const wsBaseUrl = String(input.wsBaseUrl ?? '').trim();
  if (wsBaseUrl) config.ws_base_url = wsBaseUrl;

  if (input.thinkEnabled) {
    config.think_time_ms = {
      min_ms: parseInteger(input.thinkMin) ?? 0,
      max_ms: parseInteger(input.thinkMax) ?? 0,
    };
  }

  if (Object.keys(headersResult.headers).length > 0) config.http.headers = headersResult.headers;
  if (Object.keys(variablesResult.values).length > 0) config.variables = variablesResult.values;

  const seedText = String(input.seed ?? '').trim();
  if (seedText) {
    const seed = parseInteger(seedText);
    if (seed !== undefined) config.seed = seed;
  }

  const thresholdResult = parseThresholdsText(input.thresholdsText);
  if (thresholdResult.thresholds.length > 0) config.thresholds = thresholdResult.thresholds;
  const profileResult = buildProfile(input);
  if (profileResult.profile) config.profile = profileResult.profile;
  const warmupText = String(input.warmupSeconds ?? '').trim();
  if (warmupText) {
    const warmup = parseInteger(warmupText);
    if (warmup !== undefined) config.warmup_seconds = warmup;
  }

  return { config, errors };
}

/** Random non-zero seed for the "随机 seed" button. */
export function randomSeed() {
  return String(Math.floor(Math.random() * 0x7ffffffe) + 1);
}
