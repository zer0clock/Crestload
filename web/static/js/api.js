// HTTP client for the crestload v1 REST API. All failures become ApiError so
// pages can show the server-provided code/message.

export const API_BASE = '/api/v1';

export class ApiError extends Error {
  constructor(message, info = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = info.status ?? 0;
    this.code = info.code ?? '';
    this.payload = info.payload ?? null;
    this.url = info.url ?? '';
    this.serverMessage = info.serverMessage ?? message;
  }
}

// Known server error codes translated for the Chinese UI. Unknown codes keep
// the server-provided message so debugging information is never hidden.
const ERROR_CODE_MESSAGES = {
  run_active: '已有运行在进行中，请先停止当前运行',
  run_not_found: '运行不存在或已被删除',
  not_found: '资源不存在',
  store_error: '服务端存储读写失败',
  script_too_large: '脚本超过大小限制',
  stream_unsupported: '服务端不支持流式推送',
  compiler_unavailable: '脚本编译器不可用',
  internal: '服务端内部错误',
  invalid_json: '请求体 JSON 格式错误',
  method_not_allowed: '请求方法不被允许',
  network_error: '无法连接 Crestload 服务',
};

function translateError(code, serverMessage) {
  const base = ERROR_CODE_MESSAGES[code];
  if (!base) return serverMessage;
  if (code === 'invalid_run' || code === 'invalid_script' || code === 'invalid_json') {
    return base + '：' + serverMessage;
  }
  return base;
}

function describeNetworkError(error) {
  if (error && error.name === 'AbortError') return null;
  const detail = error && error.message ? error.message : '网络错误';
  return '无法连接 Crestload 服务（' + detail + '）';
}

async function request(path, options = {}) {
  const method = options.method || 'GET';
  const url = API_BASE + path;
  const headers = Object.assign({ Accept: 'application/json' }, options.headers || {});
  const init = { method, headers, signal: options.signal };
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(options.body);
  }

  let response;
  try {
    response = await fetch(url, init);
  } catch (error) {
    const message = describeNetworkError(error);
    if (message === null) throw error;
    throw new ApiError(message, { code: 'network_error', url });
  }

  const contentType = response.headers.get('content-type') || '';
  let payload = null;
  if (response.status !== 204) {
    try {
      if (contentType.includes('application/json')) payload = await response.json();
      else payload = await response.text();
    } catch (error) {
      payload = null;
    }
  }

  if (!response.ok) {
    const detail =
      payload && typeof payload === 'object' && payload.error && typeof payload.error === 'object'
        ? payload.error
        : null;
    let serverMessage = detail && detail.message ? detail.message : '';
    if (!serverMessage && typeof payload === 'string' && payload.trim()) serverMessage = payload.trim();
    if (!serverMessage) serverMessage = 'HTTP ' + response.status;
    const code = detail ? detail.code || '' : '';
    throw new ApiError(translateError(code, serverMessage), {
      status: response.status,
      code,
      payload,
      url,
      serverMessage,
    });
  }
  return payload;
}

function withQuery(path, params) {
  if (!params) return path;
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue;
    search.set(key, String(value));
  }
  const query = search.toString();
  return query ? path + '?' + query : path;
}

function encodeId(id) {
  return encodeURIComponent(String(id));
}

export const api = {
  request,

  about(options = {}) {
    return request('/about', options);
  },
  system(options = {}) {
    return request('/system', options);
  },
  healthz(options = {}) {
    return request('/healthz', options);
  },

  host(windowSeconds = 300, options = {}) {
    return request(withQuery('/host', { window: windowSeconds }), options);
  },

  scripts(params = {}, options = {}) {
    return request(withQuery('/scripts', params), options);
  },
  script(id, options = {}) {
    return request('/scripts/' + encodeId(id), options);
  },
  createScript(input, options = {}) {
    return request('/scripts', Object.assign({}, options, { method: 'POST', body: input }));
  },
  updateScript(id, input, options = {}) {
    return request('/scripts/' + encodeId(id), Object.assign({}, options, { method: 'PUT', body: input }));
  },
  deleteScript(id, options = {}) {
    return request('/scripts/' + encodeId(id), Object.assign({}, options, { method: 'DELETE' }));
  },
  validateScript(input, options = {}) {
    return request('/scripts/validate', Object.assign({}, options, { method: 'POST', body: input }));
  },

  runs(params = {}, options = {}) {
    return request(withQuery('/runs', params), options);
  },
  run(id, series = 600, options = {}) {
    return request(withQuery('/runs/' + encodeId(id), { series }), options);
  },
  activeRun(options = {}) {
    return request('/runs/active', options);
  },
  startRun(config, options = {}) {
    return request('/runs', Object.assign({}, options, { method: 'POST', body: config }));
  },
  stopRun(id, options = {}) {
    return request('/runs/' + encodeId(id) + '/stop', Object.assign({}, options, { method: 'POST' }));
  },
  abortRun(id, options = {}) {
    return request('/runs/' + encodeId(id) + '/abort', Object.assign({}, options, { method: 'POST' }));
  },
  report(id, options = {}) {
    return request('/runs/' + encodeId(id) + '/report', options);
  },
  deleteRun(id, options = {}) {
    return request('/runs/' + encodeId(id), Object.assign({}, options, { method: 'DELETE' }));
  },
};

export function streamUrl(runId) {
  return API_BASE + '/runs/' + encodeId(runId) + '/stream';
}

export function hostStreamUrl() {
  return API_BASE + '/host/stream';
}

export function exportUrl(runId) {
  return API_BASE + '/runs/' + encodeId(runId) + '/export.zip';
}

/** Bulk export of several runs as one zip; `runIds` is joined into one query. */
export function exportManyUrl(runIds) {
  const ids = (Array.isArray(runIds) ? runIds : []).map((id) => encodeURIComponent(String(id))).join(',');
  return API_BASE + '/runs/export.zip?ids=' + ids;
}
