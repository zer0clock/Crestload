import fs from 'node:fs';

import { createDefaultScenario } from '../../static/js/scenario-model.js';

export function makeScenario(overrides = {}) {
  const model = createDefaultScenario();
  model.name = 'smoke';
  model.connections = [
    {
      name: 'mysql-main',
      kind: 'mysql',
      mysql: {
        host: '127.0.0.1', port: 3306, user: 'root', password: '',
        database: 'app', params: {}, tls: 'disabled',
        max_open: 32, max_idle: 8, conn_max_lifetime_ms: 300000, dial_timeout_ms: 5000,
      },
    },
  ];
  model.endpoints = [
    { name: 'health', protocol: 'http', http: { method: 'GET', path: '/health', headers: {}, body: '', expect: { status: [200] }, extract: {}, timeout_ms: 0, continue_on_error: false } },
    { name: 'db', protocol: 'mysql', mysql: { connection: 'mysql-main', mode: 'query', sql: 'SELECT 1', args: [], max_rows: 100, expect: {}, extract: {}, timeout_ms: 0, continue_on_error: false } },
  ];
  model.transactions = [
    { name: 'browse', weight: 3, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'health' }] },
    { name: 'checkout', weight: 1, wait_ms: { min_ms: 0, max_ms: 0 }, continue_on_error: false, steps: [{ endpoint: 'db' }, { endpoint: 'health' }] },
  ];
  return Object.assign(model, overrides);
}

export const SCENARIO_SCRIPT = {
  id: 'sc1',
  name: 'smoke',
  type: 'yaml',
  content: JSON.stringify(makeScenario(), null, 2),
  hash: 'sha256:abc',
  size: 100,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
};

export const SCENARIO_LIST = {
  items: [
    { id: 'sc1', name: 'smoke', type: 'yaml', hash: 'sha256:abc', size: 100, updated_at: '2026-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z' },
  ],
  total: 1,
};
export const FULL_SCENARIO_CONTENT = fs.readFileSync('examples/multi-protocol.scenario.json', 'utf8');

export const FULL_SCENARIO_SCRIPT = Object.assign({}, SCENARIO_SCRIPT, {
  id: 'sc1',
  name: 'multi-protocol-builder',
  content: FULL_SCENARIO_CONTENT,
});

export const FULL_SCENARIO = JSON.parse(FULL_SCENARIO_CONTENT);
