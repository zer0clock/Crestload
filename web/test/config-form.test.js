import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  RUN_FORM_DEFAULTS,
  RUN_LIMITS,
  buildRunConfig,
  formatHeadersText,
  formatVariablesText,
  initialRunFormValues,
  parseHeadersText,
  parseKeyValueLines,
  randomSeed,
  validateRunForm,
} from '../static/js/config-form.js';

test('initialRunFormValues returns the documented defaults without system info', () => {
  assert.deepEqual(initialRunFormValues(null), RUN_FORM_DEFAULTS);
  assert.deepEqual(initialRunFormValues(undefined), RUN_FORM_DEFAULTS);
  assert.deepEqual(initialRunFormValues('nope'), RUN_FORM_DEFAULTS);
  const copy = initialRunFormValues(null);
  copy.users = 1;
  assert.equal(RUN_FORM_DEFAULTS.users, 100);
});

test('initialRunFormValues maps system defaults including http/think/variables', () => {
  const values = initialRunFormValues({
    users: 250,
    spawn_rate: 25,
    duration_seconds: 120,
    http: {
      timeout_ms: 20000,
      connect_timeout_ms: 3000,
      max_conns_per_host: 64,
      follow_redirects: false,
      http2: true,
      tls_insecure_skip_verify: true,
      headers: { 'X-Token': 'abc' },
    },
    think_time_ms: { min_ms: 50, max_ms: 80 },
    variables: { host: 'example.com', token: 'abc' },
  });
  assert.equal(values.users, 250);
  assert.equal(values.spawnRate, 25);
  assert.equal(values.durationSeconds, 120);
  assert.equal(values.timeoutMs, 20000);
  assert.equal(values.connectTimeoutMs, 3000);
  assert.equal(values.maxConns, '64');
  assert.equal(values.followRedirects, false);
  assert.equal(values.http2, true);
  assert.equal(values.tlsSkip, true);
  assert.equal(values.headersText, '{\n  "X-Token": "abc"\n}');
  assert.equal(values.thinkEnabled, true);
  assert.equal(values.thinkMin, 50);
  assert.equal(values.thinkMax, 80);
  assert.equal(values.variablesText, 'host=example.com\ntoken=abc');
});

test('initialRunFormValues ignores partial and invalid sections', () => {
  const values = initialRunFormValues({
    users: 'many',
    duration_seconds: NaN,
    http: 'bad',
    think_time_ms: {},
    variables: null,
  });
  assert.equal(values.users, RUN_FORM_DEFAULTS.users);
  assert.equal(values.durationSeconds, RUN_FORM_DEFAULTS.durationSeconds);
  assert.equal(values.timeoutMs, RUN_FORM_DEFAULTS.timeoutMs);
  assert.equal(values.thinkEnabled, true);
  assert.equal(values.thinkMin, 0);
  assert.equal(values.thinkMax, 0);
  const zeroConns = initialRunFormValues({ http: { max_conns_per_host: 0 } });
  assert.equal(zeroConns.maxConns, '');
  assert.equal(initialRunFormValues({ http: { headers: {} } }).headersText, '');
});

test('formatHeadersText/formatVariablesText are tolerant of bad input', () => {
  assert.equal(formatHeadersText(null), '');
  assert.equal(formatHeadersText('x'), '');
  assert.equal(formatHeadersText({}), '');
  assert.equal(formatHeadersText({ a: 1 }), '{\n  "a": 1\n}');
  const circular = {};
  circular.self = circular;
  assert.equal(formatHeadersText(circular), '');
  assert.equal(formatVariablesText(null), '');
  assert.equal(formatVariablesText('x'), '');
  assert.equal(formatVariablesText({ a: 1, b: 'x' }), 'a=1\nb=x');
});

test('parseKeyValueLines parses pairs, quotes, comments and reports errors', () => {
  const parsed = parseKeyValueLines('a=1\n# comment\n\nb = "two words"\nc=');
  assert.deepEqual(parsed.values, { a: '1', b: 'two words', c: '' });
  assert.deepEqual(parsed.errors, []);

  const empty = parseKeyValueLines(undefined);
  assert.deepEqual(empty, { values: {}, errors: [] });

  const broken = parseKeyValueLines('novalue\n=a\n   =b\nok=1');
  assert.equal(broken.values.ok, '1');
  assert.equal(broken.errors.length, 3);
  assert.match(broken.errors[0], /第 1 行格式应为 key=value/);
  assert.match(broken.errors[1], /第 2 行格式应为 key=value/);
  assert.match(broken.errors[2], /第 3 行格式应为 key=value/);
});

test('parseHeadersText accepts strings/numbers/booleans and rejects bad shapes', () => {
  assert.deepEqual(parseHeadersText(''), { headers: {}, error: '' });
  assert.deepEqual(parseHeadersText('   '), { headers: {}, error: '' });
  assert.match(parseHeadersText('{bad').error, /JSON 解析失败/);
  assert.match(parseHeadersText('null').error, /必须是 JSON 对象/);
  assert.match(parseHeadersText('[1]').error, /必须是 JSON 对象/);
  assert.deepEqual(parseHeadersText('{"A":1,"B":false,"C":"x"}').headers, { A: '1', B: 'false', C: 'x' });
  assert.match(parseHeadersText('{"  ":1}').error, /名称不能为空/);
  assert.match(parseHeadersText('{"A":{"b":1}}').error, /值必须是字符串/);
  const many = {};
  for (let i = 0; i <= RUN_LIMITS.headerCountMax; i += 1) many['H' + i] = 'v';
  assert.match(parseHeadersText(JSON.stringify(many)).error, /最多 100 个/);
});

test('validateRunForm accepts a valid minimal form', () => {
  const errors = validateRunForm({
    scriptId: 's1',
    name: 'smoke',
    baseUrl: 'http://127.0.0.1:8080',
    users: 100,
    spawnRate: '10',
    durationSeconds: '60',
    thinkEnabled: false,
    timeoutMs: 10000,
    connectTimeoutMs: 5000,
    maxConns: '',
    headersText: '',
    variablesText: '',
    seed: '',
  });
  assert.deepEqual(errors, []);
});

test('validateRunForm reports every scalar validation failure', () => {
  const errors = validateRunForm({
    scriptId: '',
    name: 'x'.repeat(RUN_LIMITS.nameMax + 1),
    baseUrl: 'ftp://example.com',
    users: 'many',
    spawnRate: 0,
    durationSeconds: -1,
    timeoutMs: 50,
    connectTimeoutMs: 400000,
    maxConns: '0',
    seed: 'abc',
  });
  assert.ok(errors.includes('请选择要运行的脚本'));
  assert.ok(errors.includes('运行名称最多 ' + RUN_LIMITS.nameMax + ' 个字符'));
  assert.ok(errors.includes('base_url 必须以 http:// 或 https:// 开头'));
  assert.ok(errors.includes('users 必须是整数'));
  assert.ok(errors.includes('duration_seconds 必须在 0 到 ' + RUN_LIMITS.durationMax + ' 之间（0 表示手动停止）'));
  assert.ok(errors.some((message) => message.startsWith('HTTP timeout')));
  assert.ok(errors.some((message) => message.startsWith('连接超时')));
  assert.ok(errors.includes('max_conns 必须是 1 到 ' + RUN_LIMITS.maxConnsMax + ' 之间的整数'));
  assert.ok(errors.includes('seed 必须是安全范围内的整数（最多 16 位十进制）'));
  assert.ok(errors.some((message) => message.startsWith('spawn_rate')));
});

test('validateRunForm validates ranges and base_url edge cases', () => {
  assert.ok(validateRunForm({ scriptId: 's', users: 0, spawnRate: 1, durationSeconds: 0, timeoutMs: 1000, connectTimeoutMs: 1000, baseUrl: 'not a url' }).includes('base_url 不是合法 URL'));
  assert.ok(validateRunForm({ scriptId: 's', users: RUN_LIMITS.usersMax + 1, spawnRate: 1, durationSeconds: 0, timeoutMs: 1000, connectTimeoutMs: 1000 }).some((m) => m.startsWith('users 必须在')));
  assert.ok(validateRunForm({ scriptId: 's', users: 1, spawnRate: RUN_LIMITS.spawnRateMax + 1, durationSeconds: 1, timeoutMs: 1000, connectTimeoutMs: 1000 }).some((m) => m.startsWith('spawn_rate')));
  assert.ok(validateRunForm({ scriptId: 's', users: 1, spawnRate: 1, durationSeconds: RUN_LIMITS.durationMax + 1, timeoutMs: 1000, connectTimeoutMs: 1000 }).some((m) => m.startsWith('duration_seconds')));
  assert.ok(validateRunForm({ scriptId: 's', users: 1, spawnRate: 1, durationSeconds: 1, timeoutMs: 1000, connectTimeoutMs: 1000, baseUrl: 'http://' }).length > 0);
  assert.ok(validateRunForm({ scriptId: 's', users: 1, spawnRate: 1, durationSeconds: 1, timeoutMs: 1000, connectTimeoutMs: 1000, baseUrl: 'mailto:a@b' }).includes('base_url 必须以 http:// 或 https:// 开头'));
});

test('validateRunForm validates think time and variables limits', () => {
  const base = { scriptId: 's', users: 1, spawnRate: 1, durationSeconds: 1, timeoutMs: 1000, connectTimeoutMs: 1000 };
  assert.ok(validateRunForm(Object.assign({}, base, { thinkEnabled: true, thinkMin: 'a', thinkMax: 2 })).includes('思考时间必须是整数毫秒'));
  assert.ok(validateRunForm(Object.assign({}, base, { thinkEnabled: true, thinkMin: -1, thinkMax: 2 })).some((m) => m.startsWith('思考时间需满足')));
  assert.ok(validateRunForm(Object.assign({}, base, { thinkEnabled: true, thinkMin: 5, thinkMax: 2 })).some((m) => m.startsWith('思考时间需满足')));
  assert.ok(validateRunForm(Object.assign({}, base, { thinkEnabled: true, thinkMin: 0, thinkMax: RUN_LIMITS.thinkMax + 1 })).some((m) => m.startsWith('思考时间需满足')));

  const variables = [];
  for (let i = 0; i <= RUN_LIMITS.variableCountMax; i += 1) variables.push('k' + i + '=v');
  assert.ok(validateRunForm(Object.assign({}, base, { variablesText: variables.join('\n') })).some((m) => m.startsWith('variables 最多')));

  const longKey = 'k'.repeat(RUN_LIMITS.variableKeyMax + 1) + '=v';
  const longValue = 'k=' + 'v'.repeat(RUN_LIMITS.variableValueMax + 1);
  const errors = validateRunForm(Object.assign({}, base, { variablesText: longKey + '\n' + longValue }));
  assert.ok(errors.some((m) => m.startsWith('变量名过长')));
  assert.ok(errors.some((m) => m.startsWith('变量值过长')));
  assert.ok(validateRunForm(Object.assign({}, base, { headersText: '{bad' })).some((m) => m.startsWith('Headers JSON')));
});

test('buildRunConfig converts valid form values into the API payload', () => {
  const { config, errors } = buildRunConfig({
    name: ' smoke ',
    scriptId: ' s1 ',
    baseUrl: ' http://127.0.0.1:8080 ',
    users: '10',
    spawnRate: '2.5',
    durationSeconds: '30',
    thinkEnabled: true,
    thinkMin: '10',
    thinkMax: '20',
    timeoutMs: '5000',
    connectTimeoutMs: '1000',
    maxConns: '8',
    followRedirects: true,
    http2: true,
    tlsSkip: true,
    headersText: '{"X-Token":"abc"}',
    variablesText: 'host=example.com',
    seed: '42',
  });
  assert.deepEqual(errors, []);
  assert.deepEqual(config, {
    script_id: 's1',
    users: 10,
    spawn_rate: 2.5,
    duration_seconds: 30,
    http: {
      timeout_ms: 5000,
      connect_timeout_ms: 1000,
      max_conns_per_host: 8,
      follow_redirects: true,
      http2: true,
      tls_insecure_skip_verify: true,
      headers: { 'X-Token': 'abc' },
    },
    name: 'smoke',
    base_url: 'http://127.0.0.1:8080',
    think_time_ms: { min_ms: 10, max_ms: 20 },
    variables: { host: 'example.com' },
    seed: 42,
  });
});

test('buildRunConfig still returns defaults and errors for invalid input', () => {
  const { config, errors } = buildRunConfig({
    scriptId: '',
    users: 'abc',
    spawnRate: '',
    durationSeconds: 'x',
    timeoutMs: '',
    connectTimeoutMs: '',
    maxConns: '',
    followRedirects: false,
    http2: false,
    tlsSkip: false,
    headersText: '',
    variablesText: '',
    seed: 'abc',
  });
  assert.ok(errors.length > 0);
  assert.equal(config.script_id, '');
  assert.equal(config.users, 0);
  assert.equal(config.spawn_rate, 0);
  assert.equal(config.duration_seconds, 0);
  assert.equal(config.http.timeout_ms, 0);
  assert.equal(config.http.max_conns_per_host, 0);
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'name'), false);
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'base_url'), false);
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'think_time_ms'), false);
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'headers'), false);
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'variables'), false);
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'seed'), false);
});

test('omitted and malformed optional values hit the fallback paths', () => {
  const emptyErrors = validateRunForm();
  assert.ok(emptyErrors.includes('请选择要运行的脚本'));
  assert.ok(emptyErrors.includes('users 必须是整数'));

  const nonIntegerNumber = validateRunForm({ scriptId: 's', users: 1.5, spawnRate: 1, durationSeconds: 0, timeoutMs: 1000, connectTimeoutMs: 1000 });
  assert.ok(nonIntegerNumber.includes('users 必须是整数'));

  const unsafe = validateRunForm({ scriptId: 's', users: '9007199254740993', spawnRate: 1, durationSeconds: 0, timeoutMs: 1000, connectTimeoutMs: 1000 });
  assert.ok(unsafe.includes('users 必须是整数'));

  const brokenVariables = validateRunForm({ scriptId: 's', users: 1, spawnRate: 1, durationSeconds: 0, timeoutMs: 1000, connectTimeoutMs: 1000, variablesText: 'bad' });
  assert.ok(brokenVariables.includes('第 1 行格式应为 key=value'));

  const empty = buildRunConfig();
  assert.ok(empty.errors.length > 0);
  assert.equal(empty.config.http.max_conns_per_host, 0);
  assert.equal(Object.prototype.hasOwnProperty.call(empty.config, 'seed'), false);

  const thinkWithoutValues = buildRunConfig({ scriptId: 's', users: 1, spawnRate: 1, durationSeconds: 0, timeoutMs: 1000, connectTimeoutMs: 1000, thinkEnabled: true });
  assert.deepEqual(thinkWithoutValues.config.think_time_ms, { min_ms: 0, max_ms: 0 });
});

test('randomSeed returns a positive integer string', () => {
  const original = Math.random;
  Math.random = () => 0;
  try {
    assert.equal(randomSeed(), '1');
  } finally {
    Math.random = original;
  }
  const value = Number(randomSeed());
  assert.ok(Number.isInteger(value));
  assert.ok(value >= 1 && value <= 0x7ffffffe);
});
