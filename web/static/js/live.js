// Realtime transports for run and host pages.
//
// Both clients share one policy: EventSource when available, exponential
// backoff reconnect, full snapshot backfill after every reconnect, 2s polling
// fallback when EventSource is unavailable, and a visibility refresh.

import { api, hostStreamUrl, streamUrl } from './api.js';

const BACKOFF_MS = [1000, 2000, 4000, 8000, 15000, 30000];

export function isTerminalStatus(status) {
  return status === 'completed' || status === 'aborted' || status === 'failed' || status === 'interrupted';
}

export class BaseLive {
  constructor(url, handlers = {}, options = {}) {
    this.url = url;
    this.handlers = handlers;
    this.pollInterval = options.pollInterval || 2000;
    this.idleTimeoutMs = options.idleTimeoutMs || 12000;
    this.stopped = true;
    this.finalized = false;
    this.attempt = 0;
    this.es = null;
    this.reconnectTimer = null;
    this.idleTimer = null;
    this.pollTimer = null;
    this.refreshing = null;
    this.lastMessageAt = 0;
    this.hadDisconnect = false;
    this._onVisibility = () => {
      if (!document.hidden && !this.stopped && !this.finalized) this.refresh();
    };
  }

  emitConnection(state) {
    if (typeof this.handlers.onConnection === 'function') this.handlers.onConnection(state);
  }

  emitError(error) {
    if (typeof this.handlers.onError === 'function') this.handlers.onError(error);
  }

  start() {
    if (!this.stopped) return this;
    this.stopped = false;
    this.finalized = false;
    this.attempt = 0;
    this.lastMessageAt = Date.now();
    this.emitConnection({ state: 'connecting' });
    this.refresh();
    if (typeof EventSource === 'function') {
      this.connect();
    } else {
      this.startPolling();
    }
    document.addEventListener('visibilitychange', this._onVisibility);
    return this;
  }

  connect() {
    if (this.stopped || this.finalized) return;
    this.closeStream();
    let source;
    try {
      source = new EventSource(this.url);
    } catch (error) {
      this.scheduleReconnect('无法创建 EventSource');
      return;
    }
    this.es = source;
    this.emitConnection({ state: 'connecting', attempt: this.attempt });

    source.addEventListener('open', () => {
      if (this.stopped || this.finalized || source !== this.es) return;
      this.attempt = 0;
      this.lastMessageAt = Date.now();
      this.emitConnection({ state: 'live' });
      this.startIdleWatch();
      if (this.hadDisconnect) {
        this.hadDisconnect = false;
        this.refresh();
      }
    });

    this.bindEvents(source);

    source.onerror = () => {
      if (this.stopped || this.finalized || source !== this.es) return;
      this.closeStream();
      this.hadDisconnect = true;
      this.emitConnection({ state: 'disconnected' });
      this.refresh();
      this.scheduleReconnect('连接中断');
    };
  }

  bindEvents() {
    throw new Error('bindEvents must be implemented');
  }

  parseEvent(event) {
    try {
      return JSON.parse(event.data);
    } catch (error) {
      return null;
    }
  }

  scheduleReconnect(reason) {
    if (this.stopped || this.finalized) return;
    const base = BACKOFF_MS[Math.min(this.attempt, BACKOFF_MS.length - 1)];
    this.attempt += 1;
    const jitter = Math.round(base * 0.2 * Math.random());
    const delay = base + jitter;
    this.emitConnection({ state: 'reconnecting', attempt: this.attempt, delay, reason });
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (this.stopped || this.finalized) return;
      if (typeof EventSource === 'function') this.connect();
      else this.startPolling();
    }, delay);
  }

  startPolling() {
    if (this.stopped || this.finalized) return;
    this.emitConnection({ state: 'polling', interval: this.pollInterval });
    this.refresh();
    if (this.pollTimer) clearInterval(this.pollTimer);
    this.pollTimer = setInterval(() => {
      if (this.stopped || this.finalized) return;
      if (document.hidden) return;
      this.refresh();
    }, this.pollInterval);
  }

  startIdleWatch() {
    if (this.idleTimer) clearInterval(this.idleTimer);
    this.idleTimer = setInterval(() => {
      if (this.stopped || this.finalized) return;
      if (Date.now() - this.lastMessageAt < this.idleTimeoutMs) return;
      this.refresh();
    }, 10000);
  }

  /** Fetch a full snapshot for initial load / reconnect backfill. */
  refresh() {
    if (this.stopped || this.finalized) return Promise.resolve(null);
    if (this.refreshing) return this.refreshing;
    this.refreshing = this.fetchSnapshot()
      .then((payload) => {
        this.refreshing = null;
        if (this.stopped) return payload;
        this.lastMessageAt = Date.now();
        if (payload) this.handleSnapshot(payload, { backfill: true });
        return payload;
      })
      .catch((error) => {
        this.refreshing = null;
        if (this.stopped || this.finalized) return null;
        if (error && error.name === 'AbortError') return null;
        this.emitError(error);
        return null;
      });
    return this.refreshing;
  }

  fetchSnapshot() {
    throw new Error('fetchSnapshot must be implemented');
  }

  handleSnapshot() {
    throw new Error('handleSnapshot must be implemented');
  }

  closeStream() {
    if (this.es) {
      try {
        this.es.close();
      } catch (error) {
        /* ignore */
      }
      this.es = null;
    }
  }

  clearTimers() {
    if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
    if (this.idleTimer) clearInterval(this.idleTimer);
    if (this.pollTimer) clearInterval(this.pollTimer);
    this.reconnectTimer = null;
    this.idleTimer = null;
    this.pollTimer = null;
  }

  stop() {
    this.stopped = true;
    this.finalized = true;
    this.clearTimers();
    this.closeStream();
    document.removeEventListener('visibilitychange', this._onVisibility);
    this.emitConnection({ state: 'closed' });
  }
}

/** Live run dashboard stream (snapshot + per-second point events). */
export class RunLive extends BaseLive {
  constructor(runId, handlers = {}, options = {}) {
    super(streamUrl(runId), handlers, Object.assign({ idleTimeoutMs: 12000 }, options));
    this.runId = runId;
    this.backfillSeries = options.backfillSeries || 600;
  }

  fetchSnapshot() {
    return api.run(this.runId, this.backfillSeries);
  }

  handleSnapshot(snapshot, meta) {
    if (!snapshot) return;
    if (typeof this.handlers.onSnapshot === 'function') this.handlers.onSnapshot(snapshot, meta || {});
    if (isTerminalStatus(snapshot.status)) this.finish(snapshot.status, true);
  }

  bindEvents(source) {
    source.addEventListener('snapshot', (event) => {
      if (this.stopped || source !== this.es) return;
      const snapshot = this.parseEvent(event);
      if (!snapshot) return;
      this.lastMessageAt = Date.now();
      this.handleSnapshot(snapshot, { live: true });
    });

    source.addEventListener('point', (event) => {
      if (this.stopped || source !== this.es) return;
      const point = this.parseEvent(event);
      if (!point) return;
      this.lastMessageAt = Date.now();
      if (typeof this.handlers.onPoint === 'function') this.handlers.onPoint(point);
    });

    source.addEventListener('state', (event) => {
      if (this.stopped || source !== this.es) return;
      const payload = this.parseEvent(event) || {};
      if (typeof this.handlers.onState === 'function') this.handlers.onState(payload);
      if (payload.status && isTerminalStatus(payload.status)) this.finish(payload.status, false);
    });

    source.addEventListener('warning', (event) => {
      if (this.stopped || source !== this.es) return;
      const payload = this.parseEvent(event);
      if (!payload) return;
      this.lastMessageAt = Date.now();
      if (typeof this.handlers.onWarning === 'function') this.handlers.onWarning(payload);
    });

    source.addEventListener('done', (event) => {
      if (this.stopped || source !== this.es) return;
      const payload = this.parseEvent(event) || {};
      this.finish(payload.status || 'completed', false);
    });
  }

  finish(status, haveSnapshot) {
    if (this.finalized) return;
    this.finalized = true;
    this.closeStream();
    this.clearTimers();
    const done = (snapshot) => {
      if (typeof this.handlers.onDone === 'function') {
        this.handlers.onDone({ run_id: this.runId, status, snapshot: snapshot || null });
      }
    };
    if (haveSnapshot) {
      this.emitConnection({ state: 'done', status });
      done(null);
      return;
    }
    // Fetch the final snapshot so the UI never keeps a stale running state.
    api
      .run(this.runId, this.backfillSeries)
      .then((snapshot) => {
        if (snapshot) {
          if (typeof this.handlers.onSnapshot === 'function') this.handlers.onSnapshot(snapshot, { final: true });
        }
        this.emitConnection({ state: 'done', status });
        done(snapshot);
      })
      .catch(() => {
        this.emitConnection({ state: 'done', status });
        done(null);
      });
  }
}

/** Live host monitoring stream (GET /host + SSE /host/stream). */
export class HostLive extends BaseLive {
  constructor(handlers = {}, options = {}) {
    super(hostStreamUrl(), handlers, Object.assign({ pollInterval: 2000, idleTimeoutMs: 12000 }, options));
    this.window = options.window || 300;
  }

  fetchSnapshot() {
    return api.host(this.window);
  }

  handleSnapshot(host, meta) {
    if (!host) return;
    if (typeof this.handlers.onSnapshot === 'function') this.handlers.onSnapshot(host, meta || {});
    if (host.current && typeof this.handlers.onHost === 'function') {
      this.handlers.onHost({ current: host.current, point: null }, meta || {});
    }
  }

  bindEvents(source) {
    source.addEventListener('host', (event) => {
      if (this.stopped || source !== this.es) return;
      const payload = this.parseEvent(event);
      if (!payload) return;
      this.lastMessageAt = Date.now();
      if (typeof this.handlers.onHost === 'function') this.handlers.onHost(payload, { live: true });
    });
  }

  setWindow(seconds) {
    const next = Number(seconds);
    if (!Number.isFinite(next) || next <= 0) return;
    this.window = next;
    if (!this.stopped && !this.finalized) this.refresh();
  }
}
