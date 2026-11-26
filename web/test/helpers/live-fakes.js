// Controllable EventSource stand-in for transport tests.

export function installEventSource() {
  const instances = [];
  class FakeEventSource {
    static throwOnConstruct = null;
    constructor(url) {
      if (FakeEventSource.throwOnConstruct) throw FakeEventSource.throwOnConstruct;
      this.url = url;
      this.listeners = new Map();
      this.closed = false;
      this.onerror = null;
      instances.push(this);
    }
    addEventListener(type, listener) {
      const list = this.listeners.get(type) || [];
      list.push(listener);
      this.listeners.set(type, list);
    }
    emit(type, payload) {
      const event = { data: payload === undefined ? '' : JSON.stringify(payload) };
      for (const listener of this.listeners.get(type) || []) listener(event);
    }
    emitRaw(type, data) {
      for (const listener of this.listeners.get(type) || []) listener({ data });
    }
    fail() {
      if (this.onerror) this.onerror();
    }
    close() {
      this.closed = true;
    }
  }
  globalThis.EventSource = FakeEventSource;
  if (globalThis.window) globalThis.window.EventSource = FakeEventSource;
  return { instances, FakeEventSource };
}

export function removeEventSource() {
  delete globalThis.EventSource;
  if (globalThis.window) delete globalThis.window.EventSource;
}

export function installFetch(handler) {
  const calls = [];
  globalThis.fetch = async (url, init = {}) => {
    const call = { url: String(url), init, method: init.method || 'GET' };
    calls.push(call);
    return handler(call);
  };
  return calls;
}

export function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } });
}
