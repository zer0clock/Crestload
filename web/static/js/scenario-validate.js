// Client-side validation for the graphical scenario builder. The server remains
// authoritative; this catches obvious mistakes before save/run and gives
// field-level messages.

import {
  CONNECTION_KINDS,
  LIMITS,
  PROTOCOLS,
  kindOf,
  protocolOf,
} from './scenario-model.js';

const VAR_NAME_RE = /^[A-Za-z_][A-Za-z0-9_.-]{0,127}$/;
const METHOD_RE = /^[A-Z][A-Z0-9_-]{0,15}$/;
const PLACEHOLDER_RE = /\{\{([^}]*)\}\}/g;

function isInt(value) {
  return Number.isInteger(Number(value)) && String(value).trim() !== '';
}

function checkRange(errors, path, value, min, max, label) {
  if (!isInt(value)) {
    errors.push({ path, message: label + '必须是整数' });
    return;
  }
  const number = Number(value);
  if (number < min || number > max) {
    errors.push({ path, message: label + '必须在 ' + min + ' 到 ' + max + ' 之间' });
  }
}

function checkUrl(errors, path, value, schemes, label) {
  const text = String(value || '').trim();
  if (!text) return;
  if (text.includes('{{')) return;
  let parsed;
  try {
    parsed = new URL(text);
  } catch (error) {
    errors.push({ path, message: label + '不是合法 URL' });
    return;
  }
  if (!schemes.includes(parsed.protocol)) {
    errors.push({ path, message: label + '必须以 ' + schemes.join(' 或 ') + ' 开头' });
  }
  if (!parsed.host) errors.push({ path, message: label + '必须包含主机名' });
}

function checkEnvOnly(errors, path, value) {
  const text = String(value == null ? '' : value);
  let index = 0;
  PLACEHOLDER_RE.lastIndex = 0;
  let match;
  while ((match = PLACEHOLDER_RE.exec(text)) !== null) {
    index += 1;
    const name = String(match[1].split('|')[0] || '').trim();
    if (!name.startsWith('env.')) {
      errors.push({ path, message: '连接字段只允许 {{env.X}} 占位符（发现 {{' + name + '}}）' });
    }
  }
  if (text.includes('{{') && index === 0) {
    errors.push({ path, message: '占位符未闭合' });
  }
}

function checkHeaders(errors, path, headers) {
  if (!headers || typeof headers !== 'object' || Array.isArray(headers)) {
    if (headers !== undefined) errors.push({ path, message: 'headers 必须是对象' });
    return;
  }
  const keys = Object.keys(headers);
  if (keys.length > LIMITS.headersMax) {
    errors.push({ path, message: 'headers 最多 ' + LIMITS.headersMax + ' 个' });
  }
  for (const key of keys) {
    if (!String(key).trim()) errors.push({ path, message: 'header 名称不能为空' });
  }
}

function checkVariables(errors, variables) {
  if (!variables || typeof variables !== 'object' || Array.isArray(variables)) return;
  const entries = Object.entries(variables);
  if (entries.length > LIMITS.variableCountMax) {
    errors.push({ path: 'variables', message: '变量最多 ' + LIMITS.variableCountMax + ' 个' });
  }
  for (const [key, value] of entries) {
    if (!VAR_NAME_RE.test(key)) errors.push({ path: 'variables.' + key, message: '变量名不合法' });
    if (String(value).length > LIMITS.variableValueMax) {
      errors.push({ path: 'variables.' + key, message: '变量值过长' });
    }
  }
}

function checkExtract(errors, path, extract) {
  if (!extract || typeof extract !== 'object' || Array.isArray(extract)) return;
  const entries = Object.entries(extract);
  if (entries.length > LIMITS.extractMax) {
    errors.push({ path, message: '提取器最多 ' + LIMITS.extractMax + ' 个' });
  }
  for (const [name, item] of entries) {
    if (!VAR_NAME_RE.test(name)) errors.push({ path: path + '.' + name, message: '提取变量名不合法' });
    if (!item || typeof item !== 'object') {
      errors.push({ path: path + '.' + name, message: '提取器必须是对象' });
      continue;
    }
    const kinds = ['json', 'header', 'regex'].filter((kind) => item[kind] !== undefined && item[kind] !== '');
    if (kinds.length !== 1) errors.push({ path: path + '.' + name, message: '提取器必须设置 json/header/regex 之一' });
  }
}

function checkExpect(errors, path, expect) {
  if (!expect || typeof expect !== 'object' || Array.isArray(expect)) return;
  if (expect.json !== undefined) {
    if (!expect.json || typeof expect.json !== 'object' || Array.isArray(expect.json)) {
      errors.push({ path: path + '.json', message: 'expect.json 必须是对象' });
    } else {
      for (const key of Object.keys(expect.json)) {
        if (!String(key).trim()) errors.push({ path: path + '.json', message: 'JSON 路径不能为空' });
      }
    }
  }
}

function checkCommonEndpoint(errors, prefix, block, allowStatus) {
  checkHeaders(errors, prefix + '.headers', block.headers);
  checkExtract(errors, prefix + '.extract', block.extract);
  checkExpect(errors, prefix + '.expect', block.expect);
  if (block.expect && block.expect.status !== undefined && !allowStatus) {
    errors.push({ path: prefix + '.expect.status', message: '该协议不支持状态码断言' });
  }
  if (block.timeout_ms !== undefined && Number(block.timeout_ms) !== 0) {
    checkRange(errors, prefix + '.timeout_ms', block.timeout_ms, LIMITS.timeoutMin, LIMITS.timeoutMax, '超时');
  }
}

function validateConnection(errors, warnings, connection, index) {
  const prefix = 'connections[' + index + ']';
  if (!connection || typeof connection !== 'object') {
    errors.push({ path: prefix, message: '连接无效' });
    return;
  }
  const name = String((connection && connection.name) || '').trim();
  if (!name) errors.push({ path: prefix + '.name', message: '连接名不能为空' });
  if (name.length > LIMITS.nameMax) errors.push({ path: prefix + '.name', message: '连接名过长' });
  const kind = kindOf(connection);
  if (!CONNECTION_KINDS.includes(kind)) {
    errors.push({ path: prefix + '.kind', message: '连接类型必须是 mysql/clickhouse/kafka' });
    return;
  }
  const block = connection[kind] || {};
  if (kind === 'mysql') {
    for (const field of ['host', 'user', 'database']) {
      if (!String(block[field] || '').trim()) errors.push({ path: prefix + '.mysql.' + field, message: field + ' 不能为空' });
    }
    checkRange(errors, prefix + '.mysql.port', block.port, 1, 65535, '端口');
    checkRange(errors, prefix + '.mysql.max_open', block.max_open, 1, 100000, 'max_open');
    if (Number(block.max_idle) < 0 || Number(block.max_idle) > Number(block.max_open)) {
      errors.push({ path: prefix + '.mysql.max_idle', message: 'max_idle 必须满足 0 <= max_idle <= max_open' });
    }
    if (!['disabled', 'true', 'skip-verify'].includes(block.tls)) {
      errors.push({ path: prefix + '.mysql.tls', message: 'tls 必须是 disabled/true/skip-verify' });
    }
    for (const field of ['host', 'user', 'password', 'database']) checkEnvOnly(errors, prefix + '.mysql.' + field, block[field]);
  } else if (kind === 'clickhouse') {
    checkUrl(errors, prefix + '.clickhouse.base_url', block.base_url, ['http:', 'https:'], 'base_url ');
    if (!String(block.base_url || '').trim()) errors.push({ path: prefix + '.clickhouse.base_url', message: 'base_url 不能为空' });
    for (const field of ['base_url', 'database', 'username', 'password']) checkEnvOnly(errors, prefix + '.clickhouse.' + field, block[field]);
    checkHeaders(errors, prefix + '.clickhouse.headers', block.headers);
  } else {
    const brokers = Array.isArray(block.brokers) ? block.brokers : [];
    if (brokers.length < 1 || brokers.length > LIMITS.brokersMax) {
      errors.push({ path: prefix + '.kafka.brokers', message: 'brokers 必须有 1 到 ' + LIMITS.brokersMax + ' 个地址' });
    }
    for (const broker of brokers) {
      if (!String(broker || '').trim()) errors.push({ path: prefix + '.kafka.brokers', message: 'broker 地址不能为空' });
      checkEnvOnly(errors, prefix + '.kafka.brokers', broker);
    }
    if (!['all', '1', '0'].includes(block.acks)) {
      errors.push({ path: prefix + '.kafka.acks', message: 'acks 必须是 all/1/0' });
    }
    checkEnvOnly(errors, prefix + '.kafka.client_id', block.client_id);
    if (block.sasl) {
      if (!['plain', 'scram-sha-256', 'scram-sha-512'].includes(block.sasl.mechanism)) {
        errors.push({ path: prefix + '.kafka.sasl.mechanism', message: 'SASL mechanism 不合法' });
      }
      checkEnvOnly(errors, prefix + '.kafka.sasl.username', block.sasl.username);
      checkEnvOnly(errors, prefix + '.kafka.sasl.password', block.sasl.password);
    }
  }
  const password = kind === 'kafka' ? block.sasl && block.sasl.password : block.password;
  if (password && !String(password).includes('{{')) {
    warnings.push('连接 ' + (name || prefix) + ' 的密码是明文字面量；建议改用 {{env.NAME}}，因为脚本会随报告保存。');
  }
}

function validateEndpoint(errors, warnings, model, endpoint, index) {
  const prefix = 'endpoints[' + index + ']';
  if (!endpoint || typeof endpoint !== 'object') {
    errors.push({ path: prefix, message: '接口无效' });
    return;
  }
  const name = String((endpoint && endpoint.name) || '').trim();
  if (!name) errors.push({ path: prefix + '.name', message: '接口名不能为空' });
  if (name.length > LIMITS.endpointNameMax) errors.push({ path: prefix + '.name', message: '接口名过长' });
  const protocol = protocolOf(endpoint);
  if (!PROTOCOLS.includes(protocol)) {
    errors.push({ path: prefix + '.protocol', message: '协议必须是 http/websocket/mysql/clickhouse/kafka' });
    return;
  }
  const block = endpoint[protocol] || {};
  if (protocol === 'http') {
    if (!String(block.path || '').trim()) errors.push({ path: prefix + '.http.path', message: 'path 不能为空' });
    const method = String(block.method || 'GET').toUpperCase();
    if (!METHOD_RE.test(method)) errors.push({ path: prefix + '.http.method', message: 'HTTP method 不合法' });
    checkCommonEndpoint(errors, prefix + '.http', { ...block, headers: block.headers }, true);
  } else if (protocol === 'websocket') {
    if (!String(block.url || '').trim()) errors.push({ path: prefix + '.websocket.url', message: 'url 不能为空' });
    checkUrl(errors, prefix + '.websocket.url', block.url, ['ws:', 'wss:'], 'WebSocket URL ');
    if (!['text', 'binary'].includes(block.send_type || 'text')) {
      errors.push({ path: prefix + '.websocket.send_type', message: 'send_type 必须是 text/binary' });
    }
    if (!String(block.send || '') && (!block.expect || Object.keys(block.expect).length === 0) && (!block.extract || Object.keys(block.extract).length === 0)) {
      errors.push({ path: prefix + '.websocket.send', message: '必须发送消息或等待回应' });
    }
    checkCommonEndpoint(errors, prefix + '.websocket', block, false);
  } else if (protocol === 'mysql') {
    const connection = String(block.connection || '').trim();
    if (!connection) errors.push({ path: prefix + '.mysql.connection', message: '请选择连接' });
    else {
      const conn = (model.connections || []).find((item) => item && item.name === connection);
      if (!conn) errors.push({ path: prefix + '.mysql.connection', message: '连接不存在' });
      else if (kindOf(conn) !== 'mysql') errors.push({ path: prefix + '.mysql.connection', message: '必须选择 MySQL 连接' });
    }
    if (!['query', 'exec'].includes(block.mode || 'query')) {
      errors.push({ path: prefix + '.mysql.mode', message: 'mode 必须是 query/exec' });
    }
    if (!String(block.sql || '').trim()) errors.push({ path: prefix + '.mysql.sql', message: 'SQL 不能为空' });
    checkRange(errors, prefix + '.mysql.max_rows', block.max_rows, 1, LIMITS.maxRowsMax, 'max_rows');
    if (Array.isArray(block.args) && block.args.length > LIMITS.argsMax) {
      errors.push({ path: prefix + '.mysql.args', message: 'args 最多 ' + LIMITS.argsMax + ' 个' });
    }
    checkCommonEndpoint(errors, prefix + '.mysql', block, false);
  } else if (protocol === 'clickhouse') {
    const connection = String(block.connection || '').trim();
    if (!connection) errors.push({ path: prefix + '.clickhouse.connection', message: '请选择连接' });
    else {
      const conn = (model.connections || []).find((item) => item && item.name === connection);
      if (!conn) errors.push({ path: prefix + '.clickhouse.connection', message: '连接不存在' });
      else if (kindOf(conn) !== 'clickhouse') errors.push({ path: prefix + '.clickhouse.connection', message: '必须选择 ClickHouse 连接' });
    }
    if (!String(block.query || '').trim()) errors.push({ path: prefix + '.clickhouse.query', message: '查询不能为空' });
    checkCommonEndpoint(errors, prefix + '.clickhouse', block, true);
  } else {
    const connection = String(block.connection || '').trim();
    if (!connection) errors.push({ path: prefix + '.kafka.connection', message: '请选择连接' });
    else {
      const conn = (model.connections || []).find((item) => item && item.name === connection);
      if (!conn) errors.push({ path: prefix + '.kafka.connection', message: '连接不存在' });
      else if (kindOf(conn) !== 'kafka') errors.push({ path: prefix + '.kafka.connection', message: '必须选择 Kafka 连接' });
    }
    if (!['produce', 'consume'].includes(block.action || 'produce')) {
      errors.push({ path: prefix + '.kafka.action', message: 'action 必须是 produce/consume' });
    }
    if (!String(block.topic || '').trim()) errors.push({ path: prefix + '.kafka.topic', message: 'topic 不能为空' });
    if ((block.action || 'produce') === 'consume') {
      if (String(block.topic || '').includes('{{')) {
        errors.push({ path: prefix + '.kafka.topic', message: 'consume 的 topic 必须是静态字符串' });
      }
      if (!['latest', 'earliest'].includes(block.start || 'latest')) {
        errors.push({ path: prefix + '.kafka.start', message: 'start 必须是 latest/earliest' });
      }
      checkRange(errors, prefix + '.kafka.max_records', block.max_records, 1, LIMITS.maxRecordsMax, 'max_records');
      const min = Number(block.min_records);
      const max = Number(block.max_records);
      if (!Number.isInteger(min) || min < 0 || min > max) {
        errors.push({ path: prefix + '.kafka.min_records', message: 'min_records 必须满足 0 <= min_records <= max_records' });
      }
    }
    checkCommonEndpoint(errors, prefix + '.kafka', block, false);
  }
  if (!name) return;
}

function validateTransaction(errors, model, transaction, index) {
  const prefix = 'transactions[' + index + ']';
  if (!transaction || typeof transaction !== 'object') {
    errors.push({ path: prefix, message: '事务无效' });
    return;
  }
  const name = String((transaction && transaction.name) || '').trim();
  if (!name) errors.push({ path: prefix + '.name', message: '事务名不能为空' });
  if (name.length > LIMITS.nameMax) errors.push({ path: prefix + '.name', message: '事务名过长' });
  checkRange(errors, prefix + '.weight', transaction.weight, 1, LIMITS.weightMax, '权重');
  const wait = transaction.wait_ms || {};
  if (!isInt(wait.min_ms) || !isInt(wait.max_ms)) {
    errors.push({ path: prefix + '.wait_ms', message: '思考时间必须是整数毫秒' });
  } else if (Number(wait.min_ms) < 0 || Number(wait.max_ms) < Number(wait.min_ms) || Number(wait.max_ms) > LIMITS.waitMax) {
    errors.push({ path: prefix + '.wait_ms', message: '思考时间需满足 0 <= min <= max <= ' + LIMITS.waitMax });
  }
  const steps = Array.isArray(transaction.steps) ? transaction.steps : [];
  if (steps.length === 0) errors.push({ path: prefix + '.steps', message: '事务至少需要一个步骤' });
  const endpointSet = new Set((model.endpoints || []).map((endpoint) => endpoint && endpoint.name));
  steps.forEach((step, stepIndex) => {
    const stepPath = prefix + '.steps[' + stepIndex + ']';
    if (!step || typeof step !== 'object') {
      errors.push({ path: stepPath, message: '步骤无效' });
      return;
    }
    if (step.endpoint !== undefined) {
      if (!endpointSet.has(step.endpoint)) errors.push({ path: stepPath, message: '引用的接口不存在：' + step.endpoint });
    } else if (step.sleep !== undefined) {
      const sleep = step.sleep || {};
      if (!isInt(sleep.min_ms) || !isInt(sleep.max_ms) || Number(sleep.min_ms) < 0 || Number(sleep.max_ms) < Number(sleep.min_ms) || Number(sleep.max_ms) > LIMITS.waitMax) {
        errors.push({ path: stepPath, message: 'sleep 需满足 0 <= min_ms <= max_ms <= ' + LIMITS.waitMax });
      }
    } else if (step.set !== undefined) {
      const set = step.set || {};
      if (!VAR_NAME_RE.test(String(set.name || ''))) errors.push({ path: stepPath, message: 'set 变量名不合法' });
    } else {
      errors.push({ path: stepPath, message: '步骤只能引用接口、sleep 或 set' });
    }
  });
}

export function validateScenario(model) {
  const errors = [];
  const warnings = [];
  if (!model || typeof model !== 'object') {
    return { errors: [{ path: '', message: '场景模型无效' }], warnings };
  }
  if (Number(model.version) !== 2) errors.push({ path: 'version', message: '场景版本必须是 2' });
  const name = String(model.name || '').trim();
  if (!name) errors.push({ path: 'name', message: '场景名称不能为空' });
  if (name.length > LIMITS.nameMax) errors.push({ path: 'name', message: '场景名称过长' });

  const defaults = model.defaults || {};
  checkUrl(errors, 'defaults.base_url', defaults.base_url, ['http:', 'https:'], 'base_url ');
  checkHeaders(errors, 'defaults.headers', defaults.headers);
  checkVariables(errors, model.variables);

  const connections = Array.isArray(model.connections) ? model.connections : [];
  const connectionNames = new Set();
  connections.forEach((connection, index) => {
    const nameValue = String((connection && connection.name) || '').trim();
    if (nameValue && connectionNames.has(nameValue)) errors.push({ path: 'connections[' + index + '].name', message: '连接名重复' });
    connectionNames.add(nameValue);
    validateConnection(errors, warnings, connection, index);
  });

  const endpoints = Array.isArray(model.endpoints) ? model.endpoints : [];
  const endpointNames = new Set();
  if (endpoints.length === 0) errors.push({ path: 'endpoints', message: '至少需要一个接口' });
  endpoints.forEach((endpoint, index) => {
    const nameValue = String((endpoint && endpoint.name) || '').trim();
    if (nameValue && endpointNames.has(nameValue)) errors.push({ path: 'endpoints[' + index + '].name', message: '接口名重复' });
    endpointNames.add(nameValue);
    validateEndpoint(errors, warnings, model, endpoint, index);
  });

  const transactions = Array.isArray(model.transactions) ? model.transactions : [];
  const transactionNames = new Set();
  if (transactions.length === 0) errors.push({ path: 'transactions', message: '至少需要一个事务' });
  transactions.forEach((transaction, index) => {
    const nameValue = String((transaction && transaction.name) || '').trim();
    if (nameValue && transactionNames.has(nameValue)) errors.push({ path: 'transactions[' + index + '].name', message: '事务名重复' });
    transactionNames.add(nameValue);
    validateTransaction(errors, model, transaction, index);
  });

  const usedEndpoints = new Set();
  for (const transaction of transactions) {
    for (const step of (transaction && transaction.steps) || []) {
      if (step && step.endpoint !== undefined) usedEndpoints.add(step.endpoint);
    }
  }
  for (const endpoint of endpoints) {
    const endpointName = String((endpoint && endpoint.name) || '').trim();
    if (endpointName && !usedEndpoints.has(endpointName)) warnings.push('接口 ' + endpointName + ' 没有被任何事务引用');
  }
  const usedConnections = new Set();
  for (const endpoint of endpoints) {
    const protocol = protocolOf(endpoint);
    if (protocol && protocol !== 'http' && protocol !== 'websocket' && endpoint[protocol]) {
      const connection = String(endpoint[protocol].connection || '').trim();
      if (connection) usedConnections.add(connection);
    }
  }
  for (const connection of connections) {
    const connectionName = String((connection && connection.name) || '').trim();
    if (connectionName && !usedConnections.has(connectionName)) warnings.push('连接 ' + connectionName + ' 没有被任何接口引用');
  }

  const hasRelativeHTTP = endpoints.some((endpoint) => {
    if (protocolOf(endpoint) !== 'http') return false;
    const path = String((endpoint.http && endpoint.http.path) || '').trim();
    if (!path) return false;
    if (path.includes('{{')) return true;
    return !/^https?:\/\//i.test(path);
  });
  if (hasRelativeHTTP && !String(defaults.base_url || '').trim()) {
    errors.push({ path: 'defaults.base_url', message: 'HTTP 相对路径需要 base_url' });
  }

  return { errors, warnings };
}
