// Timer helpers shared by DOM/page tests.

/** Wait for real (unmocked) macrotasks; use when fake timers are not enabled. */
export function tick(ms = 0) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** Let pending promise callbacks and 0ms timers run. */
export async function settle(rounds = 6) {
  for (let i = 0; i < rounds; i += 1) await tick(0);
}

/** Drain the microtask queue without touching timers (safe with fake timers). */
export async function flushMicrotasks(rounds = 12) {
  for (let i = 0; i < rounds; i += 1) await Promise.resolve();
}

/** Fake-timer friendly macrotask drain. */
export async function drainTimers(rounds = 6, step = 0) {
  const context = globalThis.__mockTimers;
  for (let i = 0; i < rounds; i += 1) {
    if (context) context.tick(step);
    await flushMicrotasks();
  }
}
