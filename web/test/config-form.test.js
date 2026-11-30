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
  parseStagesText,
  parseThresholdsText,
  buildProfile,
  PROFILE_EXECUTORS,
  THRESHOLD_SCOPES,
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
    wsBaseUrl: 'ws://127.0.0.1:8080',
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
    wsBaseUrl: 'ftp://example.com',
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
  assert.ok(errors.includes('ws_base_url 必须以 ws:// 或 wss:// 开头'));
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

test('validateRunForm validates ws_base_url', () => {
  const base = { scriptId: 's', users: 1, spawnRate: 1, durationSeconds: 1, timeoutMs: 1000, connectTimeoutMs: 1000 };
  assert.deepEqual(validateRunForm(Object.assign({}, base, { wsBaseUrl: 'ws://127.0.0.1:8080' })), []);
  assert.deepEqual(validateRunForm(Object.assign({}, base, { wsBaseUrl: 'wss://example.test/' })), []);
  assert.ok(validateRunForm(Object.assign({}, base, { wsBaseUrl: 'not a url' })).includes('ws_base_url 不是合法 URL'));
  assert.ok(validateRunForm(Object.assign({}, base, { wsBaseUrl: 'ws://' })).includes('ws_base_url 不是合法 URL'));
  assert.ok(validateRunForm(Object.assign({}, base, { wsBaseUrl: 'http://127.0.0.1:8080' })).includes('ws_base_url 必须以 ws:// 或 wss:// 开头'));
  const mailtoErrors = validateRunForm(Object.assign({}, base, { wsBaseUrl: 'mailto:a@b' }));
  assert.ok(mailtoErrors.includes('ws_base_url 必须以 ws:// 或 wss:// 开头'));
  assert.ok(mailtoErrors.includes('ws_base_url 必须包含主机名'));
  for (const value of ['ws://127.0.0.1:8080/ws', 'ws://127.0.0.1:8080?x=1', 'ws://127.0.0.1:8080#f']) {
    assert.ok(validateRunForm(Object.assign({}, base, { wsBaseUrl: value })).includes('ws_base_url 只支持 ws(s)://host:port，不能带 path/query/fragment'));
  }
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
    wsBaseUrl: ' ws://127.0.0.1:8080 ',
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
    ws_base_url: 'ws://127.0.0.1:8080',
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
  assert.equal(Object.prototype.hasOwnProperty.call(config, 'ws_base_url'), false);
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

test('parseThresholdsText parses global and scoped assertions', () => {
  const result = parseThresholdsText([
    '# comment',
    '',
    'latency_request_p95 < 300',
    'failure_rate <= 0.01 abort',
    'qps >= 100',
    'tps > 50',
    'request:login.p99 < 500',
    'transaction:checkout.avg <= 250 abort',
    'group:api.p95 > 100',
    'custom:orders.p50 >= 1',
  ].join('\n'));
  assert.deepEqual(result.errors, []);
  assert.equal(result.thresholds.length, 8);
  assert.deepEqual(result.thresholds[0], { stat: 'latency_request_p95', op: 'lt', value: 300 });
  assert.deepEqual(result.thresholds[1], { stat: 'failure_rate', op: 'lte', value: 0.01, abort_on_fail: true });
  assert.deepEqual(result.thresholds[2], { stat: 'qps', op: 'gte', value: 100 });
  assert.deepEqual(result.thresholds[3], { stat: 'tps', op: 'gt', value: 50 });
  assert.deepEqual(result.thresholds[4], { scope: 'request', name: 'login', stat: 'p99', op: 'lt', value: 500 });
  assert.equal(result.thresholds[5].scope, 'transaction');
  assert.equal(result.thresholds[5].abort_on_fail, true);
  assert.equal(result.thresholds[6].scope, 'group');
  assert.equal(result.thresholds[7].scope, 'custom');
  assert.deepEqual(parseThresholdsText('').thresholds, []);
  assert.deepEqual(parseThresholdsText(null).errors, []);
});

test('parseThresholdsText rejects malformed lines', () => {
  const cases = [
    ['latency_request_p95', '格式应为'],
    ['latency_request_p95 < 1 2 3', '格式应为'],
    ['latency_request_p95 != 1', '不支持的操作符'],
    ['latency_request_p95 < abc', '阈值必须是数字'],
    ['name.without.scope < 1', '作用域'],
    ['bad:name.p95 < 1', '不支持的作用域'],
    ['request:.p95 < 1', '必须带指标名称'],
    ['request:login.bad < 1', '不支持的统计量'],
    ['nonsense < 1', '不支持的统计量'],
    ['qps < 1 nope', '末尾只能是 abort'],
  ];
  for (const [line, want] of cases) {
    const result = parseThresholdsText(line);
    assert.equal(result.thresholds.length, 0, line);
    assert.ok(result.errors.some((message) => message.includes(want)), line + ' -> ' + result.errors.join(';'));
  }
  const many = Array.from({ length: 51 }, () => 'qps < 1').join('\n');
  const overflow = parseThresholdsText(many);
  assert.equal(overflow.thresholds.length, 0);
  assert.ok(overflow.errors.some((message) => message.includes('最多 50')));
});

test('parseStagesText parses and validates stages', () => {
  const parsed = parseStagesText('5,60\n# note\n10 120\n0,30');
  assert.deepEqual(parsed.errors, []);
  assert.deepEqual(parsed.stages, [
    { target: 5, duration_seconds: 60 },
    { target: 10, duration_seconds: 120 },
    { target: 0, duration_seconds: 30 },
  ]);
  const bad = [
    ['1', '格式应为'],
    ['1,2,3', '格式应为'],
    ['x,10', 'target 必须是'],
    ['-1,10', 'target 必须是'],
    ['1000001,10', 'target 必须是'],
    ['1,x', 'duration_seconds 必须是'],
    ['1,0', 'duration_seconds 必须是'],
    ['1,14401', 'duration_seconds 必须是'],
  ];
  for (const [line, want] of bad) {
    const result = parseStagesText(line);
    assert.equal(result.stages.length, 0, line);
    assert.ok(result.errors.some((message) => message.includes(want)), line);
  }
});

test('buildProfile builds closed and open models', () => {
  assert.deepEqual(buildProfile({}), { profile: undefined, errors: [] });
  const closed = buildProfile({ executor: 'ramping-vus', stagesText: '5,60\n20,120', gracefulStopSeconds: '10' });
  assert.deepEqual(closed.errors, []);
  assert.deepEqual(closed.profile, {
    executor: 'ramping-vus',
    stages: [{ target: 5, duration_seconds: 60 }, { target: 20, duration_seconds: 120 }],
    graceful_stop_seconds: 10,
  });
  const open = buildProfile({ executor: 'constant-arrival-rate', stagesText: '100,60', preAllocatedVUs: '10' });
  assert.deepEqual(open.errors, []);
  assert.deepEqual(open.profile, {
    executor: 'constant-arrival-rate',
    stages: [{ target: 100, duration_seconds: 60 }],
    pre_allocated_vus: 10,
  });
  assert.ok(PROFILE_EXECUTORS.includes('ramping-arrival-rate'));
  assert.ok(THRESHOLD_SCOPES.includes('group'));
});

test('buildProfile rejects invalid configurations', () => {
  const cases = [
    [{ executor: 'nope', stagesText: '1,10' }, '不支持的执行器'],
    [{ executor: 'ramping-vus' }, '至少需要一个阶段'],
    [{ executor: 'ramping-vus', stagesText: '1,14401' }, 'duration_seconds'],
    [{ executor: 'ramping-vus', stagesText: '1,14400\n1,1' }, '总时长'],
    [{ executor: 'constant-vus', stagesText: '1,10\n2,10' }, '只允许一个阶段'],
    [{ executor: 'ramping-vus', stagesText: '1.5,10' }, '整数 VU 数'],
    [{ executor: 'constant-arrival-rate', stagesText: '100,10' }, 'pre_allocated_vus'],
    [{ executor: 'constant-arrival-rate', stagesText: '100,10', preAllocatedVUs: 'x' }, 'pre_allocated_vus'],
    [{ executor: 'ramping-vus', stagesText: '1,10', preAllocatedVUs: '5' }, '只适用于到达率模型'],
    [{ executor: 'ramping-vus', stagesText: '1,10', gracefulStopSeconds: 'x' }, 'graceful_stop_seconds'],
    [{ executor: 'ramping-vus', stagesText: '1,10', gracefulStopSeconds: '4000' }, 'graceful_stop_seconds'],
  ];
  for (const [input, want] of cases) {
    const result = buildProfile(input);
    assert.ok(result.errors.some((message) => message.includes(want)), JSON.stringify(input) + ' -> ' + result.errors.join(';'));
  }
});

test('validateRunForm and buildRunConfig include thresholds and profile', () => {
  const values = Object.assign({}, RUN_FORM_DEFAULTS, {
    scriptId: 'scr_1',
    thresholdsText: 'latency_request_p95 < 300',
    executor: 'ramsing-vus',
    stagesText: '1,10',
    warmupSeconds: 'x',
  });
  const errors = validateRunForm(values);
  assert.ok(errors.some((message) => message.includes('不支持的执行器')));
  assert.ok(errors.some((message) => message.includes('warmup_seconds')));

  const okValues = Object.assign({}, RUN_FORM_DEFAULTS, {
    scriptId: 'scr_1',
    thresholdsText: 'latency_request_p95 < 300\nrequest:login.p95 < 500 abort',
    executor: 'ramping-vus',
    stagesText: '5,60\n10,60',
    gracefulStopSeconds: '5',
    warmupSeconds: '10',
  });
  assert.deepEqual(validateRunForm(okValues), []);
  const built = buildRunConfig(okValues);
  assert.deepEqual(built.errors, []);
  assert.equal(built.config.thresholds.length, 2);
  assert.deepEqual(built.config.thresholds[0], { stat: 'latency_request_p95', op: 'lt', value: 300 });
  assert.equal(built.config.profile.executor, 'ramping-vus');
  assert.equal(built.config.profile.graceful_stop_seconds, 5);
  assert.equal(built.config.warmup_seconds, 10);

  const legacy = buildRunConfig(Object.assign({}, RUN_FORM_DEFAULTS, { scriptId: 'scr_1' }));
  assert.equal(legacy.config.thresholds, undefined);
  assert.equal(legacy.config.profile, undefined);
  assert.equal(legacy.config.warmup_seconds, undefined);
  const badWarmup = Object.assign({}, RUN_FORM_DEFAULTS, { scriptId: 'scr_1', warmupSeconds: '20000' });
  assert.ok(validateRunForm(badWarmup).some((message) => message.includes('warmup_seconds')));
});
