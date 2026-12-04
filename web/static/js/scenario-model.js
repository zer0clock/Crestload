// Pure scenario model helpers for the graphical builder. No DOM access, so
// every function is unit-testable under Node.

export const PROTOCOLS = ['http', 'websocket', 'mysql', 'clickhouse', 'kafka'];
export const CONNECTION_KINDS = ['mysql', 'clickhouse', 'kafka'];

export const PROTOCOL_LABELS = {
  http: 'HTTP',
  websocket: 'WebSocket',
  mysql: 'MySQL',
  clickhouse: 'ClickHouse',
  kafka: 'Kafka',
};

export const LIMITS = {
  nameMax: 120,
  endpointNameMax: 200,
  flowMax: 1000,
  timeoutMin: 100,
  timeoutMax: 300000,
  waitMax: 600000,
  weightMax: 1000000,
  maxRowsMax: 10000,
  maxRecordsMax: 1000,
  brokersMax: 20,
  headersMax: 100,
  argsMax: 100,
  extractMax: 50,
  variableCountMax: 200,
  variableKeyMax: 128,
  variableValueMax: 4096,
  bodyMax: 1 << 20,
};

const EMPTY_DEFAULTS = () => ({
  base_url: '{{env.BASE_URL|http://127.0.0.1:8080}}',
  timeout_ms: 10000,
  headers: { 'Content-Type': 'application/json' },
});

function protocolBlock(protocol) {
  switch (protocol) {
    case 'http':
      return {
        method: 'GET',
        path: '/',
        headers: {},
        body: '',
        expect: {},
        extract: {},
        timeout_ms: 0,
        continue_on_error: false,
      };
    case 'websocket':
      return {
        url: 'ws://127.0.0.1:8080/ws',
        headers: {},
        send_type: 'text',
        send: '',
        expect: {},
        extract: {},
        timeout_ms: 0,
        reuse: false,
        continue_on_error: false,
      };
    case 'mysql':
      return {
        connection: '',
        mode: 'query',
        sql: '',
        args: [],
        max_rows: 100,
        expect: {},
        extract: {},
        timeout_ms: 0,
        continue_on_error: false,
      };
    case 'clickhouse':
      return {
        connection: '',
        query: '',
        expect: {},
        extract: {},
        timeout_ms: 0,
        continue_on_error: false,
      };
    case 'kafka':
      return {
        connection: '',
        action: 'produce',
        topic: '',
        key: '',
        value: '',
        headers: {},
        group: '',
        start: 'latest',
        max_records: 1,
        min_records: 1,
        expect: {},
        extract: {},
        timeout_ms: 0,
        continue_on_error: false,
      };
    default:
      return {};
  }
}

function connectionBlock(kind) {
  switch (kind) {
    case 'mysql':
      return {
        host: '127.0.0.1',
        port: 3306,
        user: 'root',
        password: '',
        database: '',
        params: {},
        tls: 'disabled',
        max_open: 32,
        max_idle: 8,
        conn_max_lifetime_ms: 300000,
        dial_timeout_ms: 5000,
      };
    case 'clickhouse':
      return {
        base_url: 'http://127.0.0.1:8123',
        database: '',
        username: 'default',
        password: '',
        headers: {},
        params: {},
        tls_skip_verify: false,
      };
    case 'kafka':
      return {
        brokers: ['127.0.0.1:9092'],
        client_id: 'crestload',
        tls_skip_verify: false,
        acks: 'all',
        dial_timeout_ms: 5000,
      };
    default:
      return {};
  }
}

export function protocolOf(endpoint) {
  if (!endpoint || typeof endpoint !== 'object') return '';
  for (const protocol of PROTOCOLS) {
    if (endpoint[protocol] && typeof endpoint[protocol] === 'object') return protocol;
  }
  return typeof endpoint.protocol === 'string' ? endpoint.protocol : '';
}

export function kindOf(connection) {
  if (!connection || typeof connection !== 'object') return '';
  for (const kind of CONNECTION_KINDS) {
    if (connection[kind] && typeof connection[kind] === 'object') return kind;
  }
  return typeof connection.kind === 'string' ? connection.kind : '';
}

function uniqueName(used, base) {
  if (!used.has(base)) return base;
  let i = 2;
  while (used.has(base + '-' + i)) i += 1;
  return base + '-' + i;
}

export function createDefaultScenario() {
  const scenario = {
    version: 2,
    name: '新场景',
    description: '',
    defaults: EMPTY_DEFAULTS(),
    variables: {},
    connections: [],
    endpoints: [],
    transactions: [],
  };
  scenario.endpoints.push({
    name: 'health',
    protocol: 'http',
    http: protocolBlock('http'),
  });
  scenario.transactions.push({
    name: '默认事务',
    weight: 1,
    wait_ms: { min_ms: 0, max_ms: 0 },
    continue_on_error: false,
    steps: [{ endpoint: 'health' }],
  });
  return scenario;
}

export function cloneScenario(model) {
  return JSON.parse(JSON.stringify(model || {}));
}

export function normalizeScenario(input) {
  const model = cloneScenario(input);
  model.version = 2;
  if (typeof model.name !== 'string') model.name = '';
  if (typeof model.description !== 'string') model.description = '';
  if (!model.defaults || typeof model.defaults !== 'object' || Array.isArray(model.defaults)) {
    model.defaults = EMPTY_DEFAULTS();
  }
  if (typeof model.defaults.base_url !== 'string') model.defaults.base_url = '';
  if (!Number.isFinite(Number(model.defaults.timeout_ms))) model.defaults.timeout_ms = 10000;
  if (!model.defaults.headers || typeof model.defaults.headers !== 'object' || Array.isArray(model.defaults.headers)) {
    model.defaults.headers = {};
  }
  if (!model.variables || typeof model.variables !== 'object' || Array.isArray(model.variables)) model.variables = {};
  model.connections = Array.isArray(model.connections) ? model.connections : [];
  model.connections = model.connections.map((connection) => {
    if (!connection || typeof connection !== 'object') return connection;
    if (typeof connection.kind !== 'string') connection.kind = '';
    const kind = kindOf(connection);
    if (kind) {
      const base = connectionBlock(kind);
      const existing = connection[kind] && typeof connection[kind] === 'object' ? connection[kind] : {};
      connection[kind] = Object.assign(base, existing);
      if (!connection[kind].params || typeof connection[kind].params !== 'object') connection[kind].params = {};
      if (!connection[kind].headers || typeof connection[kind].headers !== 'object') connection[kind].headers = {};
      if (kind === 'kafka' && !Array.isArray(connection[kind].brokers)) connection[kind].brokers = [];
      connection.kind = kind;
    }
    return connection;
  });
  model.endpoints = Array.isArray(model.endpoints) ? model.endpoints : [];
  model.endpoints = model.endpoints.map((endpoint) => {
    if (!endpoint || typeof endpoint !== 'object') return endpoint;
    if (typeof endpoint.protocol !== 'string') endpoint.protocol = '';
    const protocol = protocolOf(endpoint);
    if (protocol) {
      const base = protocolBlock(protocol);
      const existing = endpoint[protocol] && typeof endpoint[protocol] === 'object' ? endpoint[protocol] : {};
      endpoint[protocol] = Object.assign(base, existing);
      const block = endpoint[protocol];
      if (!block.headers || typeof block.headers !== 'object') block.headers = {};
      if (!block.extract || typeof block.extract !== 'object') block.extract = {};
      if (!block.expect || typeof block.expect !== 'object') block.expect = {};
      if (protocol === 'mysql' && !Array.isArray(block.args)) block.args = [];
      endpoint.protocol = protocol;
    }
    return endpoint;
  });
  model.transactions = Array.isArray(model.transactions) ? model.transactions : [];
  model.transactions = model.transactions.map((transaction) => {
    if (!transaction || typeof transaction !== 'object') return transaction;
    if (!transaction.wait_ms || typeof transaction.wait_ms !== 'object') {
      transaction.wait_ms = { min_ms: 0, max_ms: 0 };
    }
    if (!Array.isArray(transaction.steps)) transaction.steps = [];
    return transaction;
  });
  return model;
}

export function parseScenario(content) {
  const text = String(content == null ? '' : content).trim();
  if (!text) return { model: null, error: '场景内容为空' };
  if (!text.startsWith('{')) {
    return { model: null, error: '这不是图形化场景（JSON）；手写 YAML 请在脚本编辑器中使用。' };
  }
  let parsed;
  try {
    parsed = JSON.parse(text);
  } catch (error) {
    return { model: null, error: '场景 JSON 解析失败：' + error.message };
  }
  return { model: normalizeScenario(parsed), error: '' };
}

export function serializeScenario(model) {
  return JSON.stringify(normalizeScenario(model), null, 2) + '\n';
}

export function exportFilename(name) {
  const clean = String(name || 'scenario')
    .trim()
    .replace(/[\\/:*?"<>|\s]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return (clean || 'scenario') + '.scenario.json';
}

export function endpointNames(model) {
  return (model && Array.isArray(model.endpoints) ? model.endpoints : [])
    .map((endpoint) => String((endpoint && endpoint.name) || '').trim())
    .filter(Boolean);
}

export function connectionNames(model) {
  return (model && Array.isArray(model.connections) ? model.connections : [])
    .map((connection) => String((connection && connection.name) || '').trim())
    .filter(Boolean);
}

export function addEndpoint(model, protocol) {
  if (!Array.isArray(model.endpoints)) model.endpoints = [];
  const used = new Set(endpointNames(model));
  const name = uniqueName(used, protocol);
  const endpoint = { name, protocol, [protocol]: protocolBlock(protocol) };
  model.endpoints.push(endpoint);
  return endpoint;
}

export function removeEndpoint(model, name) {
  model.endpoints = (model.endpoints || []).filter((endpoint) => endpoint && endpoint.name !== name);
  for (const transaction of model.transactions || []) {
    if (!transaction || !Array.isArray(transaction.steps)) continue;
    transaction.steps = transaction.steps.filter((step) => !(step && step.endpoint === name));
  }
}

export function renameEndpoint(model, oldName, newName) {
  const target = (model.endpoints || []).find((endpoint) => endpoint && endpoint.name === oldName);
  if (!target) return;
  target.name = newName;
  for (const transaction of model.transactions || []) {
    for (const step of (transaction && transaction.steps) || []) {
      if (step && step.endpoint === oldName) step.endpoint = newName;
    }
  }
}

export function addConnection(model, kind) {
  if (!Array.isArray(model.connections)) model.connections = [];
  const used = new Set(connectionNames(model));
  const name = uniqueName(used, kind);
  const connection = { name, kind, [kind]: connectionBlock(kind) };
  model.connections.push(connection);
  return connection;
}

export function removeConnection(model, name) {
  model.connections = (model.connections || []).filter((connection) => connection && connection.name !== name);
  for (const endpoint of model.endpoints || []) {
    const protocol = protocolOf(endpoint);
    if (protocol && endpoint[protocol] && endpoint[protocol].connection === name) {
      endpoint[protocol].connection = '';
    }
  }
}

export function addTransaction(model) {
  if (!Array.isArray(model.transactions)) model.transactions = [];
  const used = new Set(model.transactions.map((transaction) => transaction && transaction.name));
  const name = uniqueName(used, '事务');
  const transaction = {
    name,
    weight: 1,
    wait_ms: { min_ms: 0, max_ms: 0 },
    continue_on_error: false,
    steps: [],
  };
  model.transactions.push(transaction);
  return transaction;
}

export function removeTransaction(model, index) {
  model.transactions.splice(index, 1);
}

export function addTransactionStep(model, transactionIndex, endpointName) {
  const transaction = model.transactions[transactionIndex];
  if (!transaction || !endpointName) return;
  transaction.steps.push({ endpoint: endpointName });
}

export function insertTransactionStep(model, transactionIndex, stepIndex, endpointName) {
  const transaction = model.transactions[transactionIndex];
  if (!transaction || !endpointName) return -1;
  const index = Math.max(0, Math.min(Number(stepIndex), transaction.steps.length));
  transaction.steps.splice(index, 0, { endpoint: endpointName });
  return index;
}

export function moveTransactionStepTo(model, fromTransactionIndex, fromStepIndex, toTransactionIndex, toStepIndex) {
  const from = model.transactions[fromTransactionIndex];
  const to = model.transactions[toTransactionIndex];
  if (!from || !to || !from.steps[fromStepIndex]) return false;
  const target = Math.max(0, Math.min(Number(toStepIndex), to.steps.length));
  if (from === to && fromStepIndex === target) return false;
  const [step] = from.steps.splice(fromStepIndex, 1);
  const adjusted = from === to && fromStepIndex < target ? target - 1 : target;
  to.steps.splice(adjusted, 0, step);
  return true;
}

export function removeTransactionStep(model, transactionIndex, stepIndex) {
  const transaction = model.transactions[transactionIndex];
  if (!transaction) return;
  transaction.steps.splice(stepIndex, 1);
}

export function moveTransactionStep(model, transactionIndex, stepIndex, delta) {
  const transaction = model.transactions[transactionIndex];
  if (!transaction) return stepIndex;
  const target = stepIndex + delta;
  if (target < 0 || target >= transaction.steps.length) return stepIndex;
  const [step] = transaction.steps.splice(stepIndex, 1);
  transaction.steps.splice(target, 0, step);
  return target;
}

export function transactionShares(model) {
  const transactions = (model && Array.isArray(model.transactions) ? model.transactions : []).filter(Boolean);
  const total = transactions.reduce((sum, transaction) => sum + Math.max(0, Number(transaction.weight) || 0), 0);
  return transactions.map((transaction) => {
    const weight = Math.max(0, Number(transaction.weight) || 0);
    return {
      name: String(transaction.name || ''),
      weight,
      percent: total > 0 ? (weight / total) * 100 : 0,
    };
  });
}

export function scenarioSummary(model) {
  const transactions = (model && Array.isArray(model.transactions) ? model.transactions : []).filter(Boolean);
  let steps = 0;
  for (const transaction of transactions) steps += Array.isArray(transaction.steps) ? transaction.steps.length : 0;
  return {
    connections: (model && Array.isArray(model.connections) ? model.connections : []).length,
    endpoints: (model && Array.isArray(model.endpoints) ? model.endpoints : []).length,
    transactions: transactions.length,
    steps,
    totalWeight: transactions.reduce((sum, transaction) => sum + Math.max(0, Number(transaction.weight) || 0), 0),
  };
}

export function endpointDetail(endpoint) {
  const protocol = protocolOf(endpoint);
  const block = protocol ? endpoint[protocol] || {} : {};
  switch (protocol) {
    case 'http':
      return (block.method || 'GET') + ' ' + (block.path || '/');
    case 'websocket':
      return block.url || '未配置 URL';
    case 'mysql':
      return (block.mode || 'query') + ': ' + (block.sql || '未配置 SQL');
    case 'clickhouse':
      return block.query || '未配置查询';
    case 'kafka':
      return (block.action || 'produce') + ': ' + (block.topic || '未配置 topic');
    default:
      return '未配置协议';
  }
}

export function findEndpoint(model, name) {
  return (model.endpoints || []).find((endpoint) => endpoint && endpoint.name === name) || null;
}

export function findConnection(model, name) {
  return (model.connections || []).find((connection) => connection && connection.name === name) || null;
}