import { test } from 'node:test';
import assert from 'node:assert/strict';
import { validateScenario } from '../static/js/scenario-validate.js';
import { createDefaultScenario } from '../static/js/scenario-model.js';

function fullModel() {
  const model = createDefaultScenario();
  model.name = 'full';
  model.defaults.base_url = 'http://127.0.0.1:8080';
  model.defaults.headers = { 'Content-Type': 'application/json' };
  model.variables = { user: 'u-{{vu.id}}' };
  model.connections = [
    { name: 'db', kind: 'mysql', mysql: { host: 'h', port: 3306, user: 'u', password: '', database: 'd', params: {}, tls: 'disabled', max_open: 4, max_idle: 2, conn_max_lifetime_ms: 1000, dial_timeout_ms: 1000 } },
    { name: 'ck', kind: 'clickhouse', clickhouse: { base_url: 'http://127.0.0.1:8123', database: '', username: '', password: '', headers: {}, params: {}, tls_skip_verify: false } },
    { name: 'k', kind: 'kafka', kafka: { brokers: ['127.0.0.1:9092'], client_id: 'c', tls_skip_verify: false, acks: 'all', dial_timeout_ms: 1000 } },
  ];
  model.endpoints = [
    { name: 'http', protocol: 'http', http: { method: 'GET', path: '/x', headers: {}, body: '', expect: { status: [200], body_contains: 'ok', json: { a: '1' } }, extract: { x: { json: 'a' } }, timeout_ms: 1000, continue_on_error: false } },
    { name: 'ws', protocol: 'websocket', websocket: { url: 'ws://127.0.0.1/ws', headers: {}, send_type: 'text', send: 'hi', expect: { body_contains: 'pong' }, extract: {}, timeout_ms: 1000, reuse: false, continue_on_error: false } },
    { name: 'mysql', protocol: 'mysql', mysql: { connection: 'db', mode: 'query', sql: 'SELECT 1', args: ['1'], max_rows: 10, expect: {}, extract: {}, timeout_ms: 1000, continue_on_error: false } },
    { name: 'ck', protocol: 'clickhouse', clickhouse: { connection: 'ck', query: 'SELECT 1', expect: { status: [200] }, extract: {}, timeout_ms: 1000, continue_on_error: false } },
    { name: 'produce', protocol: 'kafka', kafka: { connection: 'k', action: 'produce', topic: 't', key: '', value: 'v', headers: {}, group: '', start: 'latest', max_records: 1, min_records: 1, expect: {}, extract: {}, timeout_ms: 1000, continue_on_error: false } },
    { name: 'consume', protocol: 'kafka', kafka: { connection: 'k', action: 'consume', topic: 't', key: '', value: '', headers: {}, group: 'g', start: 'latest', max_records: 1, min_records: 0, expect: {}, extract: {}, timeout_ms: 1000, continue_on_error: false } },
  ];
  model.transactions = [
    { name: 't', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: model.endpoints.map((endpoint) => ({ endpoint: endpoint.name })) },
  ];
  return model;
}

function firstError(model, fragment) {
  const result = validateScenario(model);
  assert.ok(result.errors.some((error) => error.message.includes(fragment) || error.path.includes(fragment)), JSON.stringify(result.errors));
  return result;
}

test('full model validates cleanly', () => {
  const result = validateScenario(fullModel());
  assert.deepEqual(result.errors, []);
  assert.deepEqual(result.warnings, []);
});

test('non-object and version/name checks', () => {
  assert.match(validateScenario(null).errors[0].message, /无效/);
  firstError(Object.assign(fullModel(), { version: 1 }), '版本');
  const model = fullModel();
  model.name = '';
  firstError(model, '名称');
  model.name = 'x'.repeat(121);
  firstError(model, '过长');
});

test('base_url, headers and variables checks', () => {
  let model = fullModel();
  model.defaults.base_url = 'ftp://x';
  firstError(model, 'base_url');
  model.defaults.base_url = 'not a url';
  firstError(model, 'base_url');
  model.defaults.base_url = 'http://';
  firstError(model, 'base_url');
  model = fullModel();
  model.defaults.base_url = '';
  model.endpoints[0].http.path = '/relative';
  firstError(model, 'base_url');
  model.endpoints[0].http.path = 'https://example.test/x';
  assert.deepEqual(validateScenario(model).errors, []);
  model.endpoints[0].http.path = '{{env.PATH}}';
  firstError(model, 'base_url');
  model = fullModel();
  model.defaults.headers = [];
  firstError(model, 'headers');
  model.defaults.headers = { '': 'x' };
  firstError(model, 'header 名称');
  model = fullModel();
  model.variables = { 'bad name': 'x' };
  firstError(model, '变量名');
  model.variables = { x: 'y'.repeat(5000) };
  firstError(model, '变量值');
  model.variables = Array.from({ length: 201 }, (_, i) => ['v' + i, 'x']).reduce((acc, pair) => { acc[pair[0]] = pair[1]; return acc; }, {});
  firstError(model, '变量最多');
});

test('connection validation covers mysql, clickhouse and kafka', () => {
  const cases = [
    ['name missing', (m) => { m.connections[0].name = ''; }, '连接名不能为空'],
    ['name long', (m) => { m.connections[0].name = 'x'.repeat(121); }, '连接名过长'],
    ['kind bad', (m) => { m.connections[0].kind = 'redis'; m.connections[0].mysql = null; }, '连接类型'],
    ['mysql host', (m) => { m.connections[0].mysql.host = ''; }, 'host 不能为空'],
    ['mysql user', (m) => { m.connections[0].mysql.user = ''; }, 'user 不能为空'],
    ['mysql database', (m) => { m.connections[0].mysql.database = ''; }, 'database 不能为空'],
    ['mysql port', (m) => { m.connections[0].mysql.port = 70000; }, '端口'],
    ['mysql port type', (m) => { m.connections[0].mysql.port = 'x'; }, '必须是整数'],
    ['mysql max open', (m) => { m.connections[0].mysql.max_open = 0; }, 'max_open'],
    ['mysql max idle', (m) => { m.connections[0].mysql.max_idle = 500; }, 'max_idle'],
    ['mysql tls', (m) => { m.connections[0].mysql.tls = 'bad'; }, 'tls'],
    ['mysql env', (m) => { m.connections[0].mysql.host = '{{vu.id}}'; }, 'env'],
    ['mysql env unclosed', (m) => { m.connections[0].mysql.host = '{{unclosed'; }, '未闭合'],
    ['ck url', (m) => { m.connections[1].clickhouse.base_url = ''; }, 'base_url 不能为空'],
    ['ck scheme', (m) => { m.connections[1].clickhouse.base_url = 'ftp://x'; }, 'base_url'],
    ['ck env', (m) => { m.connections[1].clickhouse.password = '{{vars.x}}'; }, 'env'],
    ['ck headers', (m) => { m.connections[1].clickhouse.headers = 'x'; }, 'headers'],
    ['headers too many', (m) => { m.defaults.headers = {}; for (let i = 0; i < 101; i += 1) m.defaults.headers['h' + i] = 'v'; }, 'headers 最多'],
    ['kafka brokers empty', (m) => { m.connections[2].kafka.brokers = []; }, 'brokers'],
    ['kafka broker blank', (m) => { m.connections[2].kafka.brokers = [' ']; }, 'broker 地址'],
    ['kafka broker env', (m) => { m.connections[2].kafka.brokers = ['{{vars.x}}']; }, 'env'],
    ['kafka acks', (m) => { m.connections[2].kafka.acks = 'bad'; }, 'acks'],
    ['kafka client env', (m) => { m.connections[2].kafka.client_id = '{{x}}'; }, 'env'],
  ];
  for (const [name, mutate, fragment] of cases) {
    const model = fullModel();
    mutate(model);
    firstError(model, fragment);
  }
  const model = fullModel();
  model.connections[2].kafka.sasl = { mechanism: 'bad', username: '', password: '' };
  firstError(model, 'SASL');
  model.connections[2].kafka.sasl = { mechanism: 'plain', username: '{{x}}', password: '{{y}}' };
  firstError(model, 'env');
});

test('literal passwords warn', () => {
  const model = fullModel();
  model.connections[0].mysql.password = 'secret';
  model.connections[2].kafka.sasl = { mechanism: 'plain', username: 'u', password: 'secret' };
  const result = validateScenario(model);
  assert.equal(result.warnings.length, 2);
});

test('endpoint common checks', () => {
  const cases = [
    ['name', (m) => { m.endpoints[0].name = ''; }, '接口名不能为空'],
    ['name long', (m) => { m.endpoints[0].name = 'x'.repeat(201); }, '接口名过长'],
    ['duplicate', (m) => { m.endpoints[1].name = 'http'; }, '接口名重复'],
    ['protocol', (m) => { m.endpoints[0].protocol = 'grpc'; m.endpoints[0].http = null; }, '协议'],
    ['http path', (m) => { m.endpoints[0].http.path = ''; }, 'path'],
    ['http method', (m) => { m.endpoints[0].http.method = 'get!'; }, 'method'],
    ['http status unsupported', (m) => { m.endpoints[2].mysql.expect.status = [200]; }, '状态码'],
    ['timeout', (m) => { m.endpoints[0].http.timeout_ms = 1; }, '超时'],
    ['headers', (m) => { m.endpoints[0].http.headers = []; }, 'headers'],
    ['expect json', (m) => { m.endpoints[0].http.expect.json = []; }, 'expect.json'],
    ['expect json key', (m) => { m.endpoints[0].http.expect.json = { ' ': 'x' }; }, 'JSON 路径'],
    ['extract max', (m) => { m.endpoints[0].http.extract = {}; for (let i = 0; i < 51; i += 1) m.endpoints[0].http.extract['v' + i] = { json: 'x' }; }, '提取器最多'],
    ['extract name', (m) => { m.endpoints[0].http.extract = { 'bad name': { json: 'x' } }; }, '提取变量名'],
    ['extract object', (m) => { m.endpoints[0].http.extract = { x: null }; }, '提取器必须是对象'],
    ['extract kind', (m) => { m.endpoints[0].http.extract = { x: {} }; }, 'json/header/regex'],
    ['ws url', (m) => { m.endpoints[1].websocket.url = ''; }, 'url 不能为空'],
    ['ws scheme', (m) => { m.endpoints[1].websocket.url = 'http://x'; }, 'WebSocket URL'],
    ['ws send type', (m) => { m.endpoints[1].websocket.send_type = 'json'; }, 'send_type'],
    ['ws send/expect', (m) => { m.endpoints[1].websocket.send = ''; m.endpoints[1].websocket.expect = {}; m.endpoints[1].websocket.extract = {}; }, '必须发送消息'],
    ['mysql connection', (m) => { m.endpoints[2].mysql.connection = ''; }, '请选择连接'],
    ['mysql connection missing', (m) => { m.endpoints[2].mysql.connection = 'nope'; }, '连接不存在'],
    ['mysql connection kind', (m) => { m.endpoints[2].mysql.connection = 'k'; }, '必须选择 MySQL'],
    ['mysql mode', (m) => { m.endpoints[2].mysql.mode = 'bad'; }, 'mode'],
    ['mysql sql', (m) => { m.endpoints[2].mysql.sql = ''; }, 'SQL'],
    ['mysql max rows', (m) => { m.endpoints[2].mysql.max_rows = 0; }, 'max_rows'],
    ['mysql args', (m) => { m.endpoints[2].mysql.args = new Array(101).fill('x'); }, 'args'],
    ['ck connection', (m) => { m.endpoints[3].clickhouse.connection = ''; }, '请选择连接'],
    ['ck conn kind', (m) => { m.endpoints[3].clickhouse.connection = 'db'; }, '必须选择 ClickHouse'],
    ['ck query', (m) => { m.endpoints[3].clickhouse.query = ''; }, '查询不能为空'],
    ['kafka connection', (m) => { m.endpoints[4].kafka.connection = ''; }, '请选择连接'],
    ['kafka conn kind', (m) => { m.endpoints[4].kafka.connection = 'db'; }, '必须选择 Kafka'],
    ['kafka action', (m) => { m.endpoints[4].kafka.action = 'bad'; }, 'action'],
    ['kafka topic', (m) => { m.endpoints[4].kafka.topic = ''; }, 'topic 不能为空'],
    ['kafka consume dynamic topic', (m) => { m.endpoints[5].kafka.topic = '{{x}}'; }, '静态字符串'],
    ['kafka start', (m) => { m.endpoints[5].kafka.start = 'bad'; }, 'start'],
    ['kafka max records', (m) => { m.endpoints[5].kafka.max_records = 0; }, 'max_records'],
    ['kafka min records', (m) => { m.endpoints[5].kafka.min_records = 2; }, 'min_records'],
  ];
  for (const [name, mutate, fragment] of cases) {
    const model = fullModel();
    mutate(model);
    firstError(model, fragment);
  }
});

test('transaction validation and unused warnings', () => {
  const cases = [
    ['name', (m) => { m.transactions[0].name = ''; }, '事务名不能为空'],
    ['name long', (m) => { m.transactions[0].name = 'x'.repeat(121); }, '事务名过长'],
    ['duplicate', (m) => { m.transactions.push({ name: 't', weight: 1, steps: [] }); }, '事务名重复'],
    ['weight', (m) => { m.transactions[0].weight = 0; }, '权重'],
    ['wait integer', (m) => { m.transactions[0].wait_ms.min_ms = 'x'; }, '思考时间必须是整数'],
    ['wait range', (m) => { m.transactions[0].wait_ms = { min_ms: 10, max_ms: 5 }; }, '思考时间需满足'],
    ['empty steps', (m) => { m.transactions[0].steps = []; }, '至少需要一个步骤'],
    ['invalid step', (m) => { m.transactions[0].steps = [null]; }, '步骤无效'],
    ['unknown endpoint', (m) => { m.transactions[0].steps = [{ endpoint: 'nope' }]; }, '接口不存在'],
    ['sleep', (m) => { m.transactions[0].steps = [{ sleep: { min_ms: 10, max_ms: 5 } }]; }, 'sleep'],
    ['set', (m) => { m.transactions[0].steps = [{ set: { name: 'bad name', value: 'x' } }]; }, 'set 变量名'],
    ['unknown step', (m) => { m.transactions[0].steps = [{}]; }, '只能引用接口'],
  ];
  for (const [name, mutate, fragment] of cases) {
    const model = fullModel();
    mutate(model);
    firstError(model, fragment);
  }
  const model = fullModel();
  model.endpoints.push({ name: 'unused', protocol: 'http', http: { method: 'GET', path: 'https://x/y' } });
  model.connections.push({ name: 'unused-conn', kind: 'kafka', kafka: { brokers: ['b'], acks: 'all', client_id: 'c', dial_timeout_ms: 1000 } });
  const result = validateScenario(model);
  assert.equal(result.warnings.length, 2);
});

test('empty endpoints and transactions are reported', () => {
  const model = fullModel();
  model.endpoints = [];
  model.transactions = [];
  const result = validateScenario(model);
  assert.ok(result.errors.some((error) => error.message.includes('至少需要一个接口')));
  assert.ok(result.errors.some((error) => error.message.includes('至少需要一个事务')));
});
test('fallback branches tolerate missing blocks and non-array sections', () => {
  const model = fullModel();
  model.defaults.base_url = 'file:///x';
  firstError(model, 'base_url');
  model.connections[0].mysql.host = null;
  model.connections[0].mysql.password = 'secret';
  firstError(model, 'host 不能为空');
  const emptyName = fullModel();
  emptyName.connections[0].name = '';
  emptyName.connections[0].mysql.password = 'secret';
  emptyName.connections[0].mysql.host = '{{}}';
  assert.ok(validateScenario(emptyName).warnings.some((warning) => warning.includes('connections[0]')));
  const noVariables = fullModel();
  noVariables.variables = 'x';
  assert.deepEqual(validateScenario(noVariables).errors, []);
  const noBlock = fullModel();
  noBlock.connections.push({ name: 'bad-mysql', kind: 'mysql' });
  noBlock.connections.push({ name: 'bad-ck', kind: 'clickhouse' });
  noBlock.connections.push({ name: 'bad-kafka', kind: 'kafka' });
  noBlock.connections[4].clickhouse = {};
  noBlock.connections[5].kafka = {};
  firstError(noBlock, 'host 不能为空');
  const noBrokers = fullModel();
  noBrokers.connections[2].kafka.brokers = 'x';
  firstError(noBrokers, 'brokers');
  const noEndpointBlock = fullModel();
  noEndpointBlock.endpoints[0] = { name: 'http', protocol: 'http' };
  noEndpointBlock.endpoints[0].http = undefined;
  firstError(noEndpointBlock, 'path');
  const emptyMethods = fullModel();
  emptyMethods.endpoints[0].http.method = '';
  emptyMethods.endpoints[1].websocket.send_type = '';
  emptyMethods.endpoints[2].mysql.mode = '';
  emptyMethods.endpoints[4].kafka.action = '';
  emptyMethods.endpoints[4].kafka.topic = 't';
  assert.deepEqual(validateScenario(emptyMethods).errors, []);
  const unknownConnections = fullModel();
  unknownConnections.endpoints[3].clickhouse.connection = 'nope';
  unknownConnections.endpoints[5].kafka.connection = 'nope';
  const unknownResult = validateScenario(unknownConnections);
  assert.ok(unknownResult.errors.some((error) => error.path.includes('clickhouse.connection')));
  assert.ok(unknownResult.errors.some((error) => error.path.includes('kafka.connection')));
  const consumeEmpty = fullModel();
  consumeEmpty.endpoints[5].kafka.topic = undefined;
  consumeEmpty.endpoints[5].kafka.start = '';
  firstError(consumeEmpty, 'topic 不能为空');
  const noSteps = fullModel();
  noSteps.transactions[0].steps = 'x';
  firstError(noSteps, '至少需要一个步骤');
  const noSleep = fullModel();
  noSleep.transactions[0].steps = [{ sleep: null }];
  firstError(noSleep, 'sleep');
  const noSet = fullModel();
  noSet.transactions[0].steps = [{ set: null }];
  firstError(noSet, 'set 变量名');
  const noDefaults = fullModel();
  noDefaults.defaults = undefined;
  noDefaults.connections = undefined;
  noDefaults.endpoints = undefined;
  noDefaults.transactions = undefined;
  const noDefaultsResult = validateScenario(noDefaults);
  assert.ok(noDefaultsResult.errors.length > 0);
  const nullTransaction = fullModel();
  nullTransaction.transactions = [null];
  firstError(nullTransaction, '事务无效');
  const nullEntries = fullModel();
  nullEntries.connections = [null];
  nullEntries.endpoints = [null];
  nullEntries.transactions = [null];
  const nullResult = validateScenario(nullEntries);
  assert.ok(nullResult.errors.some((error) => error.message === '连接无效'));
  assert.ok(nullResult.errors.some((error) => error.message === '接口无效'));
  const duplicateConnection = fullModel();
  duplicateConnection.connections[1].name = duplicateConnection.connections[0].name;
  firstError(duplicateConnection, '连接名重复');
  const noStepsArray = fullModel();
  noStepsArray.transactions[0] = null;
  validateScenario(noStepsArray);
});

test('validation tolerates missing connection/endpoint arrays on endpoints', () => {
  const model = fullModel();
  model.connections = undefined;
  model.endpoints[2].mysql.connection = 'db';
  const result = validateScenario(model);
  assert.ok(result.errors.some((error) => error.path.includes('mysql.connection')));
  model.endpoints[3].clickhouse.connection = 'ck';
  model.endpoints[5].kafka.connection = 'k';
  const result2 = validateScenario(model);
  assert.ok(result2.errors.some((error) => error.path.includes('clickhouse.connection')));
  assert.ok(result2.errors.some((error) => error.path.includes('kafka.connection')));
  const noEndpoints = fullModel();
  noEndpoints.endpoints = undefined;
  noEndpoints.transactions[0].steps = [];
  validateScenario(noEndpoints);
});
