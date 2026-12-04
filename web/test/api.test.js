import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { API_BASE, ApiError, api, exportManyUrl, exportUrl, hostStreamUrl, streamUrl } from '../static/js/api.js';

const originalFetch = globalThis.fetch;
let calls = [];

function json(body, status = 200) {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  });
}

function text(body, status = 200) {
  return new Response(body, { status, headers: { 'content-type': 'text/plain' } });
}

function installFetch(handler) {
  calls = [];
  globalThis.fetch = async (url, init = {}) => {
    const call = {
      url: String(url),
      method: init.method || 'GET',
      headers: init.headers || {},
      body: init.body,
      signal: init.signal,
    };
    calls.push(call);
    return handler(call);
  };
}

beforeEach(() => {
  installFetch(() => json({ ok: true }));
});

afterEach(() => {
  globalThis.fetch = originalFetch;
});

test('ApiError fills defaults and explicit server details', () => {
  const plain = new ApiError('boom');
  assert.equal(plain.name, 'ApiError');
  assert.equal(plain.message, 'boom');
  assert.equal(plain.status, 0);
  assert.equal(plain.code, '');
  assert.equal(plain.payload, null);
  assert.equal(plain.url, '');
  assert.equal(plain.serverMessage, 'boom');
  const detailed = new ApiError('translated', { status: 409, code: 'run_active', payload: { a: 1 }, url: '/x', serverMessage: 'busy' });
  assert.equal(detailed.status, 409);
  assert.equal(detailed.code, 'run_active');
  assert.deepEqual(detailed.payload, { a: 1 });
  assert.equal(detailed.url, '/x');
  assert.equal(detailed.serverMessage, 'busy');
});

test('request serialises JSON bodies and merges headers', async () => {
  installFetch(() => json({ ok: 1 }));
  const payload = await api.request('/thing', { method: 'POST', headers: { 'X-Test': '1' }, body: { a: 1 } });
  assert.deepEqual(payload, { ok: 1 });
  assert.equal(calls[0].url, API_BASE + '/thing');
  assert.equal(calls[0].method, 'POST');
  assert.equal(calls[0].headers.Accept, 'application/json');
  assert.equal(calls[0].headers['Content-Type'], 'application/json');
  assert.equal(calls[0].headers['X-Test'], '1');
  assert.equal(calls[0].body, '{"a":1}');
});

test('request returns text payloads, null for 204 and null for unparsable JSON', async () => {
  installFetch(() => text('hello'));
  assert.equal(await api.request('/text'), 'hello');
  installFetch(() => new Response(null, { status: 204 }));
  assert.equal(await api.request('/none'), null);
  installFetch(() => new Response('{broken', { status: 200, headers: { 'content-type': 'application/json' } }));
  assert.equal(await api.request('/broken'), null);
  installFetch(() => new Response('', { status: 200 }));
  assert.equal(await api.request('/empty'), '');
});

test('request maps network failures to ApiError but rethrows aborts', async () => {
  installFetch(() => {
    throw new Error('boom');
  });
  await assert.rejects(api.request('/x'), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.code, 'network_error');
    assert.equal(error.url, API_BASE + '/x');
    assert.match(error.message, /无法连接 Crestload 服务（boom）/);
    return true;
  });
  installFetch(() => {
    throw new Error('');
  });
  await assert.rejects(api.request('/x'), /网络错误/);
  const abort = new Error('aborted');
  abort.name = 'AbortError';
  installFetch(() => {
    throw abort;
  });
  await assert.rejects(api.request('/x'), (error) => error === abort);
});

test('request translates structured server errors', async () => {
  installFetch(() => json({ error: { code: 'run_active', message: 'busy' } }, 409));
  await assert.rejects(api.request('/x'), (error) => {
    assert.equal(error.message, '已有运行在进行中，请先停止当前运行');
    assert.equal(error.status, 409);
    assert.equal(error.code, 'run_active');
    assert.equal(error.serverMessage, 'busy');
    assert.deepEqual(error.payload, { error: { code: 'run_active', message: 'busy' } });
    return true;
  });

  installFetch(() => json({ error: { code: 'invalid_json', message: 'bad body' } }, 400));
  await assert.rejects(api.request('/x'), /请求体 JSON 格式错误：bad body/);

  installFetch(() => json({ error: { code: 'weird', message: 'raw detail' } }, 500));
  await assert.rejects(api.request('/x'), /raw detail/);

  installFetch(() => json({ error: { code: 'internal' } }, 500));
  await assert.rejects(api.request('/x'), (error) => {
    assert.equal(error.message, '服务端内部错误');
    assert.equal(error.serverMessage, 'HTTP 500');
    return true;
  });
});

test('request handles error details without a code and empty queries', async () => {
  installFetch(() => json({ error: { message: 'no code' } }, 400));
  await assert.rejects(api.request('/x'), (error) => {
    assert.equal(error.message, 'no code');
    assert.equal(error.code, '');
    return true;
  });
  installFetch(() => json({ ok: true }));
  await api.scripts(null);
  await api.scripts({ limit: '', status: null, offset: undefined });
  assert.equal(calls[0].url, API_BASE + '/scripts');
  assert.equal(calls[1].url, API_BASE + '/scripts');
});

test('request falls back to HTTP status and plain-text error bodies', async () => {
  installFetch(() => new Response('', { status: 502 }));
  await assert.rejects(api.request('/x'), (error) => {
    assert.equal(error.message, 'HTTP 502');
    assert.equal(error.serverMessage, 'HTTP 502');
    assert.equal(error.status, 502);
    assert.equal(error.code, '');
    return true;
  });
  installFetch(() => text('  upstream exploded  ', 503));
  await assert.rejects(api.request('/x'), (error) => {
    assert.equal(error.message, 'upstream exploded');
    assert.equal(error.serverMessage, 'upstream exploded');
    return true;
  });
  installFetch(() => json({ message: 'no error wrapper' }, 500));
  await assert.rejects(api.request('/x'), (error) => {
    assert.equal(error.serverMessage, 'HTTP 500');
    assert.equal(error.payload.message, 'no error wrapper');
    return true;
  });
});

test('every REST helper builds the documented request', async () => {
  const realFetch = globalThis.fetch;
  const seen = [];
  globalThis.fetch = async (url, init = {}) => {
    seen.push({ url: String(url), method: init.method || 'GET', body: init.body, headers: init.headers, signal: init.signal });
    return json({ ok: true });
  };
  const options = { signal: new AbortController().signal };
  try {
    await api.about(options);
    await api.system(options);
    await api.healthz(options);
    await api.host(undefined, options);
    await api.host(60, options);
    await api.scripts({ limit: 10, status: '', cursor: null, offset: undefined }, options);
    await api.script('a/b', options);
    await api.createScript({ name: 'x' }, options);
    await api.updateScript('a/b', { name: 'y' }, options);
    await api.deleteScript('a/b', options);
    await api.validateScript({ type: 'yaml', content: 'x' }, options);
    await api.runs({ limit: 5 }, options);
    await api.run('a/b', undefined, options);
    await api.run('a/b', 10, options);
    await api.activeRun(options);
    await api.startRun({ users: 1 }, options);
    await api.stopRun('a/b', options);
    await api.abortRun('a/b', options);
    await api.report('a/b', options);
    await api.deleteRun('a/b', options);
  } finally {
    globalThis.fetch = realFetch;
  }
  const urls = seen.map((call) => call.method + ' ' + call.url);
  assert.deepEqual(urls, [
    'GET /api/v1/about',
    'GET /api/v1/system',
    'GET /api/v1/healthz',
    'GET /api/v1/host?window=300',
    'GET /api/v1/host?window=60',
    'GET /api/v1/scripts?limit=10',
    'GET /api/v1/scripts/a%2Fb',
    'POST /api/v1/scripts',
    'PUT /api/v1/scripts/a%2Fb',
    'DELETE /api/v1/scripts/a%2Fb',
    'POST /api/v1/scripts/validate',
    'GET /api/v1/runs?limit=5',
    'GET /api/v1/runs/a%2Fb?series=600',
    'GET /api/v1/runs/a%2Fb?series=10',
    'GET /api/v1/runs/active',
    'POST /api/v1/runs',
    'POST /api/v1/runs/a%2Fb/stop',
    'POST /api/v1/runs/a%2Fb/abort',
    'GET /api/v1/runs/a%2Fb/report',
    'DELETE /api/v1/runs/a%2Fb',
  ]);
  assert.equal(seen[0].signal, options.signal);
  assert.equal(seen[0].method, 'GET');
  assert.equal(seen[7].body, '{"name":"x"}');
  assert.equal(seen[18].body, undefined);
});

test('stream/export URLs encode ids and match the API base', () => {
  assert.equal(streamUrl('a/b'), '/api/v1/runs/a%2Fb/stream');
  assert.equal(hostStreamUrl(), '/api/v1/host/stream');
  assert.equal(exportUrl('a/b'), '/api/v1/runs/a%2Fb/export.zip');
  assert.equal(exportManyUrl(['a/b', 'c']), '/api/v1/runs/export.zip?ids=a%2Fb,c');
  assert.equal(exportManyUrl('not-an-array'), '/api/v1/runs/export.zip?ids=');
});
