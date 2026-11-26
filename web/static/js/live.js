// Real-time run updates: EventSource with exponential backoff and a polling
// fallback when EventSource is unavailable. Every (re)connection backfills the
// snapshot with series=600 so charts never lose points.

import { api, streamUrl } from './api.js';

const BACKOFF_MS = [1000, 2000, 4000, 8000, 15000, 30000];

export function isTerminalStatus(status) {
  return status === 'completed' || status === 'aborted' || status === 'failed' || status === 'interrupted';
}

export class LiveRun {
  constructor(runId, handlers = {}, options = {}) {
    this.runId = runId;
    this.handlers = handlers;
    this.pollInterval = options.pollInterval || 2000;
    this.backfillSeries = options.backfillSeries || 600;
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
    this._onVisibilityChange = () => {
      if (!document.hidden && !this.stopped && !this.finalized) this.refresh();
    };
  }

  emitConnection(state) {
    if (typeof this.handlers.onConnection === 'function') this.handlers.onConnection(state);
  }

  setTerminal(status) {
    this.finalized = true;
    this.closeStream();
    this.clearTimers();
    this.emitConnection({ state: 'done', status });
    if (typeof this.handlers.onDone === 'function') this.handlers.onDone({ run_id: this.runId, status });
  }

  finish(status, haveSnapshot) {
    if (this.finalized) return;
    this.finalized = true;
    this.closeStream();
    this.clearTimers();
    if (haveSnapshot) {
      this.emitConnection({ state: 'done', status });
      if (typeof this.handlers.onDone === 'function') this.handlers.onDone({ run_id: this.runId, status });
      return;
    }
    api
      .run(this.runId, this.backfillSeries)
      .then((snapshot) => {
        if (snapshot) this.emitSnapshot(snapshot, { final: true });
        this.emitConnection({ state: 'done', status });
        if (typeof this.handlers.onDone === 'function') this.handlers.onDone({ run_id: this.runId, status, snapshot });
      })
      .catch(() => {
        this.emitConnection({ state: 'done', status });
        if (typeof this.handlers.onDone === 'function') this.handlers.onDone({ run_id: this.runId, status });
      });
  }

  emitSnapshot(snapshot, meta) {
    if (typeof this.handlers.onSnapshot === 'function') this.handlers.onSnapshot(snapshot, meta || {});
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
    document.addEventListener('visibilitychange', this._onVisibilityChange);
    return this;
  }

  connect() {
    if (this.stopped || this.finalized) return;
    this.closeStream();
    let source;
    try {
      source = new EventSource(streamUrl(this.runId));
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
      if (this.hadDisconnect) {
        this.hadDisconnect = false;
        this.refresh();
      }
      this.startIdleWatch();
    });

    source.addEventListener('snapshot', (event) => {
      if (this.stopped || source !== this.es) return;
      const snapshot = this.parseEvent(event);
      if (!snapshot) return;
      this.lastMessageAt = Date.now();
      this.emitSnapshot(snapshot, { live: true });
      if (isTerminalStatus(snapshot.status)) this.finish(snapshot.status, true);
    });

    source.addEventListener('state', (event) => {
      if (this.stopped || source !== this.es) return;
      const payload = this.parseEvent(event) || {};
      const status = payload.status || '';
      if (typeof this.handlers.onState === 'function') this.handlers.onState(payload);
      if (status && isTerminalStatus(status)) this.finish(status, false);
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

    source.onerror = () => {
      if (this.stopped || this.finalized || source !== this.es) return;
      this.closeStream();
      this.hadDisconnect = true;
      if (typeof this.handlers.onConnection === 'function') {
        this.emitConnection({ state: 'disconnected' });
      }
      this.refresh().catch(() => {});
      this.scheduleReconnect('连接中断');
    };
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
      this.refresh();
    }, this.pollInterval);
  }

  startIdleWatch() {
    if (this.idleTimer) clearInterval(this.idleTimer);
    this.idleTimer = setInterval(() => {
      if (this.stopped || this.finalized) return;
      if (Date.now() - this.lastMessageAt < 12000) return;
      this.refresh();
    }, 10000);
  }

  /** Fetch a fresh snapshot (series backfill). Safe to call concurrently. */
  refresh() {
    if (this.stopped || this.finalized) return Promise.resolve(null);
    if (this.refreshing) return this.refreshing;
    this.refreshing = api
      .run(this.runId, this.backfillSeries)
      .then((snapshot) => {
        this.refreshing = null;
        if (this.stopped) return snapshot;
        this.lastMessageAt = Date.now();
        if (snapshot) {
          this.emitSnapshot(snapshot, { backfill: true });
          if (isTerminalStatus(snapshot.status)) this.finish(snapshot.status, true);
        }
        return snapshot;
      })
      .catch((error) => {
        this.refreshing = null;
        if (!this.stopped && typeof this.handlers.onError === 'function') this.handlers.onError(error);
        return null;
      });
    return this.refreshing;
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
    document.removeEventListener('visibilitychange', this._onVisibilityChange);
    this.emitConnection({ state: 'closed' });
  }
}
