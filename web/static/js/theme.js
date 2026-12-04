// Theme state, persistence and change notifications. The early inline-free
// bootstrap lives in theme-init.js; this module owns runtime switching.

const STORAGE_KEY = 'crestload.theme';
const THEMES = ['dark', 'light'];
const listeners = new Set();

function normalize(theme) {
  return theme === 'light' ? 'light' : 'dark';
}

export function getTheme() {
  const attr = document.documentElement.getAttribute('data-theme');
  return normalize(attr);
}

function apply(theme) {
  const next = normalize(theme);
  document.documentElement.setAttribute('data-theme', next);
  document.documentElement.style.colorScheme = next;
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute('content', next === 'light' ? '#F5F7FA' : '#070B12');
}

export function setTheme(theme, options = {}) {
  const next = normalize(theme);
  apply(next);
  if (options.persist !== false) {
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch (error) {
      /* ignore quota/private-mode failures */
    }
  }
  for (const listener of listeners) {
    try {
      listener(next);
    } catch (error) {
      console.error('theme listener failed', error);
    }
  }
  return next;
}

export function toggleTheme() {
  return setTheme(getTheme() === 'dark' ? 'light' : 'dark');
}

export function onThemeChange(listener) {
  if (typeof listener !== 'function') return () => {};
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function initTheme() {
  apply(getTheme());
  return getTheme();
}

export { THEMES };
