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
};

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
    if (!key) {
      errors.push('第 ' + (index + 1) + ' 行的 key 不能为空');
      return;
    }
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

/** Validate raw form values; returns human readable error strings. */
export function validateRunForm(values) {
  const input = values || {};
  const errors = [];

  if (!String(input.scriptId || '').trim()) errors.push('请选择要运行的脚本');
  const name = String(input.name ?? '').trim();
  if (name.length > RUN_LIMITS.nameMax) errors.push('运行名称最多 ' + RUN_LIMITS.nameMax + ' 个字符');
  validateBaseUrl(String(input.baseUrl ?? '').trim(), errors);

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

  return { config, errors };
}

/** Random non-zero seed for the "随机 seed" button. */
export function randomSeed() {
  return String(Math.floor(Math.random() * 0x7ffffffe) + 1);
}
