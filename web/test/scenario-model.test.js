import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import {
  CONNECTION_KINDS,
  PROTOCOLS,
  PROTOCOL_LABELS,
  addConnection,
  addEndpoint,
  addTransaction,
  addTransactionStep,
  cloneScenario,
  connectionNames,
  createDefaultScenario,
  endpointDetail,
  endpointNames,
  exportFilename,
  findConnection,
  findEndpoint,
  insertTransactionStep,
  kindOf,
  moveTransactionStep,
  moveTransactionStepTo,
  normalizeScenario,
  parseScenario,
  protocolOf,
  removeConnection,
  removeEndpoint,
  removeTransaction,
  removeTransactionStep,
  renameEndpoint,
  scenarioSummary,
  serializeScenario,
  transactionShares,
} from '../static/js/scenario-model.js';

test('exports protocol and connection metadata', () => {
  assert.deepEqual(PROTOCOLS, ['http', 'websocket', 'mysql', 'clickhouse', 'kafka']);
  assert.deepEqual(CONNECTION_KINDS, ['mysql', 'clickhouse', 'kafka']);
  assert.equal(PROTOCOL_LABELS.mysql, 'MySQL');
});

test('createDefaultScenario builds a runnable v2 draft', () => {
  const model = createDefaultScenario();
  assert.equal(model.version, 2);
  assert.equal(model.endpoints.length, 1);
  assert.equal(model.transactions.length, 1);
  assert.equal(model.transactions[0].steps[0].endpoint, 'health');
  const parsed = parseScenario(serializeScenario(model));
  assert.equal(parsed.error, '');
  assert.equal(parsed.model.name, '新场景');
});

test('protocolOf and kindOf infer from blocks and fall back to declared values', () => {
  assert.equal(protocolOf({ protocol: 'http', http: {} }), 'http');
  assert.equal(protocolOf({ protocol: 'mysql' }), 'mysql');
  assert.equal(protocolOf(null), '');
  assert.equal(kindOf({ kind: 'kafka', kafka: {} }), 'kafka');
  assert.equal(kindOf({ kind: 'clickhouse' }), 'clickhouse');
  assert.equal(kindOf(undefined), '');
});

test('parseScenario rejects empty, YAML, invalid JSON and non-objects', () => {
  assert.match(parseScenario('').error, /为空/);
  assert.match(parseScenario('version: 1').error, /手写 YAML/);
  assert.match(parseScenario('{bad').error, /解析失败/);
  assert.match(parseScenario('[]').error, /手写 YAML/);
  const parsed = parseScenario(JSON.stringify({ version: 2, name: 'x', endpoints: [], transactions: [] }));
  assert.equal(parsed.error, '');
  assert.equal(parsed.model.version, 2);
});

test('normalizeScenario repairs malformed optional structures', () => {
  const model = normalizeScenario({
    version: 1,
    name: 1,
    defaults: { base_url: 2, timeout_ms: 'x', headers: [] },
    variables: [],
    connections: [
      null,
      { name: 'db', kind: 'mysql' },
      { name: 'ck', kind: 'clickhouse', clickhouse: {} },
      { name: 'k', kind: 'kafka' },
    ],
    endpoints: [
      null,
      { name: 'e', protocol: 'http' },
      { name: 'w', protocol: 'websocket', websocket: {} },
      { name: 'q', protocol: 'mysql' },
      { name: 'c', protocol: 'clickhouse' },
      { name: 'k', protocol: 'kafka' },
      { name: 'bad' },
    ],
    transactions: [null, { name: 't' }, { name: 't2', wait_ms: null, steps: 'x' }],
  });
  assert.equal(model.version, 2);
  assert.equal(model.name, '');
  assert.equal(model.defaults.base_url, '');
  assert.equal(model.defaults.timeout_ms, 10000);
  assert.deepEqual(model.defaults.headers, {});
  assert.deepEqual(model.variables, {});
  assert.equal(model.connections[1].mysql.host, '127.0.0.1');
  assert.equal(model.connections[2].clickhouse.base_url, 'http://127.0.0.1:8123');
  assert.equal(model.connections[3].kafka.brokers.length, 1);
  assert.equal(model.endpoints[1].http.method, 'GET');
  assert.equal(model.endpoints[2].websocket.send_type, 'text');
  assert.equal(model.endpoints[3].mysql.mode, 'query');
  assert.equal(model.endpoints[4].clickhouse.query, '');
  assert.equal(model.endpoints[5].kafka.action, 'produce');
  assert.equal(model.endpoints[6].protocol, '');
  assert.deepEqual(model.transactions[1].wait_ms, { min_ms: 0, max_ms: 0 });
  assert.deepEqual(model.transactions[1].steps, []);
  assert.deepEqual(model.transactions[2].steps, []);
});

test('cloneScenario deep-clones without sharing arrays', () => {
  const source = createDefaultScenario();
  const clone = cloneScenario(source);
  clone.endpoints[0].name = 'changed';
  assert.notEqual(source.endpoints[0].name, 'changed');
  assert.deepEqual(cloneScenario(null), {});
});

test('name helpers deduplicate and filter empty values', () => {
  const model = createDefaultScenario();
  assert.deepEqual(endpointNames(model), ['health']);
  assert.deepEqual(connectionNames(model), []);
  const first = addEndpoint(model, 'http');
  assert.equal(first.name, 'http');
  const second = addEndpoint(model, 'http');
  assert.equal(second.name, 'http-2');
  const connection = addConnection(model, 'kafka');
  assert.equal(connection.name, 'kafka');
  assert.equal(addConnection(model, 'kafka').name, 'kafka-2');
  assert.deepEqual(connectionNames(model), ['kafka', 'kafka-2']);
  model.endpoints.push(null, { name: '  ' });
  assert.deepEqual(endpointNames(model), ['health', 'http', 'http-2']);
  assert.equal(addEndpoint(model, 'http').name, 'http-3');
  assert.equal(addEndpoint(model, 'unknown').name, 'unknown');
  assert.deepEqual(addConnection(model, 'unknown').unknown, {});
});

test('removeEndpoint drops transaction references and rename updates them', () => {
  const model = createDefaultScenario();
  renameEndpoint(model, 'health', 'health-renamed');
  assert.equal(model.endpoints[0].name, 'health-renamed');
  assert.equal(model.transactions[0].steps[0].endpoint, 'health-renamed');
  renameEndpoint(model, 'missing', 'x');
  addTransactionStep(model, 0, 'health-renamed');
  removeEndpoint(model, 'health-renamed');
  assert.equal(model.endpoints.length, 0);
  assert.equal(model.transactions[0].steps.length, 0);
});

test('removeConnection clears endpoint references', () => {
  const model = createDefaultScenario();
  const connection = addConnection(model, 'mysql');
  const endpoint = addEndpoint(model, 'mysql');
  endpoint.mysql.connection = connection.name;
  removeConnection(model, connection.name);
  assert.equal(model.connections.length, 0);
  assert.equal(endpoint.mysql.connection, '');
  removeConnection(model, 'missing');
});

test('transaction step helpers handle add/remove/move and bounds', () => {
  const model = createDefaultScenario();
  addTransaction(model);
  assert.equal(model.transactions[1].name, '事务');
  addTransactionStep(model, 1, 'health');
  addTransactionStep(model, 1, 'health');
  assert.equal(model.transactions[1].steps.length, 2);
  assert.equal(moveTransactionStep(model, 1, 0, 1), 1);
  assert.equal(moveTransactionStep(model, 1, 0, -1), 0);
  assert.equal(moveTransactionStep(model, 1, 9, 1), 9);
  removeTransactionStep(model, 1, 0);
  assert.equal(model.transactions[1].steps.length, 1);
  addTransactionStep(model, 9, 'health');
  removeTransactionStep(model, 9, 0);
  moveTransactionStep(model, 9, 0, 1);
  removeTransaction(model, 1);
  assert.equal(model.transactions.length, 1);
});

test('transactionShares and scenarioSummary handle zero weights and steps', () => {
  const model = createDefaultScenario();
  model.transactions = [
    { name: 'a', weight: 3, steps: [{ endpoint: 'health' }, {}] },
    { name: 'b', weight: 0, steps: [] },
    { name: 'c', weight: 'x' },
  ];
  const shares = transactionShares(model);
  assert.equal(shares.length, 3);
  assert.equal(shares[0].percent, 100);
  assert.equal(shares[1].percent, 0);
  assert.equal(shares[2].weight, 0);
  const summary = scenarioSummary(model);
  assert.equal(summary.steps, 2);
  assert.equal(summary.totalWeight, 3);
  assert.deepEqual(transactionShares({ transactions: [] }), []);
  assert.equal(scenarioSummary({}).endpoints, 0);
});

test('endpointDetail describes every protocol and falls back', () => {
  assert.match(endpointDetail({ name: 'a', protocol: 'http', http: { method: 'POST', path: '/x' } }), /POST \/x/);
  assert.match(endpointDetail({ name: 'b', protocol: 'websocket', websocket: { url: 'ws://x' } }), /ws:\/\/x/);
  assert.match(endpointDetail({ name: 'c', protocol: 'mysql', mysql: { mode: 'exec', sql: 'UPDATE' } }), /exec/);
  assert.match(endpointDetail({ name: 'd', protocol: 'clickhouse', clickhouse: { query: 'SELECT' } }), /SELECT/);
  assert.match(endpointDetail({ name: 'e', protocol: 'kafka', kafka: { action: 'consume', topic: 't' } }), /consume/);
  assert.match(endpointDetail({ name: 'f', protocol: 'bogus' }), /未配置协议/);
  assert.match(endpointDetail(null), /未配置协议/);
  assert.match(endpointDetail({ protocol: 'http', http: {} }), /GET \//);
  assert.match(endpointDetail({ protocol: 'websocket', websocket: {} }), /未配置 URL/);
  assert.match(endpointDetail({ protocol: 'mysql', mysql: {} }), /未配置 SQL/);
  assert.match(endpointDetail({ protocol: 'clickhouse', clickhouse: {} }), /未配置查询/);
  assert.match(endpointDetail({ protocol: 'kafka', kafka: {} }), /未配置 topic/);
});

test('finders return matching objects or null', () => {
  const model = createDefaultScenario();
  assert.equal(findEndpoint(model, 'health').name, 'health');
  assert.equal(findEndpoint(model, 'missing'), null);
  assert.equal(findConnection(model, 'missing'), null);
  addConnection(model, 'mysql');
  assert.equal(findConnection(model, 'mysql').kind, 'mysql');
});

test('exportFilename sanitises names and falls back', () => {
  assert.equal(exportFilename('my scenario'), 'my-scenario.scenario.json');
  assert.equal(exportFilename('a/b:c*d?'), 'a-b-c-d.scenario.json');
  assert.equal(exportFilename('  '), 'scenario.scenario.json');
  assert.equal(exportFilename(''), 'scenario.scenario.json');
  assert.equal(exportFilename(null), 'scenario.scenario.json');
});

test('example multi-protocol JSON parses through the builder model', () => {
  const content = fs.readFileSync('examples/multi-protocol.scenario.json', 'utf8');
  const parsed = parseScenario(content);
  assert.equal(parsed.error, '');
  assert.equal(parsed.model.connections.length, 3);
  assert.equal(parsed.model.endpoints.length, 7);
  assert.equal(parsed.model.transactions.length, 2);
  const roundTrip = parseScenario(serializeScenario(parsed.model));
  assert.equal(roundTrip.error, '');
  assert.deepEqual(roundTrip.model, parsed.model);
});
test('fallback branches tolerate malformed models and missing arrays', () => {
  assert.equal(protocolOf({ protocol: 1 }), '');
  assert.equal(kindOf({ kind: 1 }), '');
  assert.equal(parseScenario(null).error, '场景内容为空');
  assert.deepEqual(endpointNames(null), []);
  assert.deepEqual(endpointNames({}), []);
  assert.deepEqual(connectionNames(null), []);
  assert.deepEqual(connectionNames({ connections: [null, { name: ' ' }] }), []);
  const normalized = normalizeScenario({ connections: 'x', endpoints: 'y', transactions: 'z' });
  assert.deepEqual(normalized.connections, []);
  assert.deepEqual(normalized.endpoints, []);
  assert.deepEqual(normalized.transactions, []);
  const numericKind = normalizeScenario({ connections: [{ name: 'c', kind: 5, mysql: {} }] });
  assert.equal(numericKind.connections[0].kind, 'mysql');
  assert.equal(addEndpoint({}, 'http').name, 'http');
  assert.equal(addConnection({}, 'kafka').name, 'kafka');
  const noArrays = {};
  renameEndpoint({ endpoints: [{ name: 'e' }] }, 'e', 'f');
  renameEndpoint({ endpoints: [{ name: 'e' }], transactions: [null, { name: 't' }] }, 'e', 'f');
  renameEndpoint({ endpoints: [{ name: 'e' }], transactions: [{ name: 't', steps: [{ endpoint: 'e' }] }] }, 'e', 'f');
  removeEndpoint(noArrays, 'x');
  renameEndpoint(noArrays, 'x', 'y');
  removeConnection(noArrays, 'x');
  addTransaction(noArrays);
  assert.equal(noArrays.transactions.length, 1);
  assert.deepEqual(noArrays.endpoints, []);
  const weirdTransactions = { endpoints: [{ name: 'e' }], transactions: [null, { name: 't', steps: 'x' }] };
  removeEndpoint(weirdTransactions, 'e');
  renameEndpoint(weirdTransactions, 'e', 'f');
  assert.equal(weirdTransactions.endpoints.length, 0);
  assert.deepEqual(transactionShares(null), []);
  const zero = transactionShares({ transactions: [null, { name: undefined, weight: 0 }] });
  assert.equal(zero.length, 1);
  assert.equal(zero[0].percent, 0);
  assert.equal(findEndpoint({}, 'x'), null);
  assert.equal(findConnection({}, 'x'), null);
  assert.equal(scenarioSummary({}).steps, 0);
});

test('normalize repairs non-object nested maps and arrays', () => {
  const model = normalizeScenario({
    connections: [
      { name: 'c', kind: 'mysql', mysql: { params: 'x', headers: null } },
      { name: 'k', kind: 'kafka', kafka: { brokers: 'x', params: 'x', headers: 'x' } },
    ],
    endpoints: [
      { name: 'e', protocol: 'mysql', mysql: { extract: 'x', expect: null, args: 'x' } },
      { name: 'h', protocol: 'http', http: { extract: null, expect: 'x' } },
    ],
  });
  assert.deepEqual(model.connections[0].mysql.params, {});
  assert.deepEqual(model.connections[1].kafka.brokers, []);
  assert.deepEqual(model.endpoints[0].mysql.args, []);
  assert.deepEqual(model.endpoints[0].mysql.extract, {});
  assert.deepEqual(model.endpoints[0].mysql.expect, {});
  assert.deepEqual(model.endpoints[1].http.expect, {});
  renameEndpoint({}, 'a', 'b');
  removeConnection({}, 'c');
});

test('drag helpers insert and move steps with bounds', () => {
  const model = createDefaultScenario();
  addTransaction(model);
  model.transactions[1].steps = [{ endpoint: 'health' }];
  assert.equal(insertTransactionStep(model, 0, 0, 'health'), 0);
  assert.equal(model.transactions[0].steps.length, 2);
  assert.equal(insertTransactionStep(model, 0, 99, 'health'), 2);
  assert.equal(insertTransactionStep(model, 99, 0, 'health'), -1);
  assert.equal(insertTransactionStep(model, 0, 0, ''), -1);
  assert.equal(moveTransactionStepTo(model, 0, 0, 1, 0), true);
  assert.equal(model.transactions[1].steps[0].endpoint, 'health');
  assert.equal(model.transactions[0].steps.length, 2);
  assert.equal(moveTransactionStepTo(model, 2, 0, 0, 0), false);
  assert.equal(moveTransactionStepTo(model, 0, 99, 0, 0), false);
  assert.equal(moveTransactionStepTo(model, 0, 0, 0, 0), false);
  assert.equal(moveTransactionStepTo(model, 0, 1, 0, 0), true);
  assert.equal(moveTransactionStepTo(model, 0, 0, 0, 99), true);
});
