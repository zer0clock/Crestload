// Deterministic clock for page/app tests: replaces the global timer APIs and
// Date.now so UI intervals can be driven explicitly with clock.tick(ms).

let saved = null;
let savedSetTimeout = null;

export function installClock(options = {}) {
  restoreClock();
  const state = {
    now: options.now || 1700000000000,
    nextId: 1,
    timeouts: new Map(),
    intervals: new Map(),
  };
  const target = options.target || globalThis;
  savedSetTimeout = target.setTimeout;
  saved = {
    target,
    setTimeout: target.setTimeout,
    setInterval: target.setInterval,
    clearTimeout: target.clearTimeout,
    clearInterval: target.clearInterval,
    dateNow: Date.now,
  };
  target.setTimeout = (fn, ms = 0, ...args) => {
    const id = state.nextId++;
    state.timeouts.set(id, { fn, args, at: state.now + Math.max(0, Number(ms) || 0) });
    return id;
  };
  target.setInterval = (fn, ms = 0, ...args) => {
    const id = state.nextId++;
    const period = Math.max(1, Number(ms) || 0);
    state.intervals.set(id, { fn, args, period, at: state.now + period });
    return id;
  };
  target.clearTimeout = (id) => state.timeouts.delete(id);
  target.clearInterval = (id) => state.intervals.delete(id);
  Date.now = () => state.now;

  function runDue() {
    let ran = false;
    let guard = 0;
    while (guard < 100000) {
      guard += 1;
      let next = null;
      for (const [id, timer] of state.timeouts) {
        if (timer.at <= state.now && (next === null || timer.at < next.at)) next = { id, type: 'timeout', timer };
      }
      for (const [id, timer] of state.intervals) {
        if (timer.at <= state.now && (next === null || timer.at < next.at)) next = { id, type: 'interval', timer };
      }
      if (!next) break;
      ran = true;
      if (next.type === 'timeout') {
        state.timeouts.delete(next.id);
        next.timer.fn(...next.timer.args);
      } else {
        next.timer.at = state.now + next.timer.period;
        next.timer.fn(...next.timer.args);
      }
    }
    return ran;
  }

  function hasDueTimers() {
    for (const timer of state.timeouts.values()) if (timer.at <= state.now) return true;
    for (const timer of state.intervals.values()) if (timer.at <= state.now) return true;
    return false;
  }

  async function settle() {
    for (let i = 0; i < 200; i += 1) {
      const ran = runDue();
      for (let j = 0; j < 20; j += 1) await Promise.resolve();
      if (!ran && !hasDueTimers()) {
        for (let j = 0; j < 60; j += 1) await Promise.resolve();
        if (!hasDueTimers()) break;
      }
    }
  }

  const clockApi = {
    get now() {
      return state.now;
    },
    setNow(value) {
      state.now = value;
    },
    /** Advance virtual time and run every timer that becomes due. */
    async tick(ms = 0) {
      state.now += Math.max(0, Number(ms) || 0);
      await settle();
    },
    /** Run pending 0ms timers and microtasks without advancing time. */
    async flush() {
      await settle();
    },
    pendingTimeouts() {
      return state.timeouts.size;
    },
    pendingIntervals() {
      return state.intervals.size;
    },
    /** Wait with the real timer implementation while virtual time is frozen. */
    realDelay(ms = 0) {
      return new Promise((resolve) => savedSetTimeout.call(globalThis, resolve, ms));
    },
    restore() {
      restoreClock();
    },
  };
  state.api = clockApi;
  return clockApi;
}

export function restoreClock() {
  if (!saved) return;
  const { target } = saved;
  target.setTimeout = saved.setTimeout;
  target.setInterval = saved.setInterval;
  target.clearTimeout = saved.clearTimeout;
  target.clearInterval = saved.clearInterval;
  Date.now = saved.dateNow;
  saved = null;
}