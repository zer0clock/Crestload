// crestload Web UI bootstrap: shell interactions, hash router and live shell
// state (active run pill, API connection, theme, mobile drawer).

import { api } from './api.js';
import { showToast } from './dom.js';
import { homePage } from './pages/home.js';
import { hostPage } from './pages/host.js';
import { comparePage } from './pages/compare.js';
import { historyPage } from './pages/history.js';
import { reportPage } from './pages/report.js';
import { runPage } from './pages/run.js';
import { scenarioPage } from './pages/scenario.js';
import { scriptsPage } from './pages/scripts.js';
import { Router } from './router.js';
import { getTheme, initTheme, onThemeChange, toggleTheme } from './theme.js';

const NAV_MATCHERS = {
  home: (path) => path === '/',
  scenario: (path) => path === '/scenario' || path.startsWith('/scenario/'),
  scripts: (path) => path === '/scripts' || path.startsWith('/scripts/'),
  host: (path) => path === '/host',
  history: (path) => path === '/history' || path.startsWith('/report/') || path.startsWith('/runs/'),
};

const CONNECTION_LABELS = {
  ok: '已连接',
  danger: '连接中断',
  unknown: '连接中',
};

export function updateNav(current) {
  const path = current && current.path ? current.path : '/';
  for (const link of document.querySelectorAll('#side-nav a[data-nav]')) {
    const key = link.getAttribute('data-nav');
    const matcher = NAV_MATCHERS[key];
    if (matcher && matcher(path)) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
}

export function crumbFor(current) {
  const path = current && current.path ? current.path : '/';
  const params = (current && current.params) || {};
  if (path === '/') return '概览';
  if (path === '/scenario') return '场景';
  if (path === '/scenario/new') return '场景 / 新建';
  if (path.startsWith('/scenario/')) return '场景 / 编辑';
  if (path === '/scripts') return '脚本';
  if (path === '/scripts/new') return '脚本 / 新建';
  if (path.startsWith('/scripts/')) return '脚本 / 编辑';
  if (path === '/host') return '压测机';
  if (path === '/history') return '历史';
  if (path.startsWith('/runs/')) return '运行 / ' + shorten(params.id);
  if (path.startsWith('/report/')) return '报告 / ' + shorten(params.id);
  return '未找到页面';
}

function shorten(value) {
  const text = String(value || '');
  return text.length > 18 ? text.slice(0, 16) + '…' : text;
}

let refreshActiveRun = null;

function updateShell(current) {
  updateNav(current);
  const crumb = crumbFor(current);
  const crumbNode = document.getElementById('crumb-current');
  if (crumbNode) crumbNode.textContent = crumb;
  document.title = crumb + ' · Crestload Mission Control';
  closeDrawer();
  window.scrollTo(0, 0);
  if (refreshActiveRun) refreshActiveRun();
}

function setupDrawer() {
  const menuButton = document.getElementById('menu-btn');
  const backdrop = document.getElementById('sidebar-backdrop');
  if (!menuButton || !backdrop) return;
  const setOpen = (open) => {
    document.body.classList.toggle('sidebar-open', open);
    menuButton.setAttribute('aria-expanded', open ? 'true' : 'false');
    backdrop.hidden = !open;
  };
  menuButton.addEventListener('click', () => {
    setOpen(!document.body.classList.contains('sidebar-open'));
  });
  backdrop.addEventListener('click', () => setOpen(false));
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && document.body.classList.contains('sidebar-open')) setOpen(false);
  });
  for (const link of document.querySelectorAll('#side-nav a')) {
    link.addEventListener('click', () => setOpen(false));
  }
  window.addEventListener('resize', () => {
    if (window.innerWidth > 1024) setOpen(false);
  });
}

function closeDrawer() {
  if (document.body.classList.contains('sidebar-open')) {
    document.body.classList.remove('sidebar-open');
    const menuButton = document.getElementById('menu-btn');
    if (menuButton) menuButton.setAttribute('aria-expanded', 'false');
    const backdrop = document.getElementById('sidebar-backdrop');
    if (backdrop) backdrop.hidden = true;
  }
}

function setupTheme() {
  const button = document.getElementById('theme-toggle');
  const label = document.getElementById('theme-label');
  const sync = (theme) => {
    if (label) label.textContent = theme === 'light' ? '浅色' : '深色';
    if (button) {
      button.setAttribute('aria-label', theme === 'light' ? '切换到深色主题' : '切换到浅色主题');
      button.title = theme === 'light' ? '切换到深色主题' : '切换到浅色主题';
    }
  };
  initTheme();
  sync(getTheme());
  if (button) {
    button.addEventListener('click', () => {
      const next = toggleTheme();
      sync(next);
    });
  }
  onThemeChange(sync);
}

function setupRefresh(router) {
  const button = document.getElementById('refresh-btn');
  if (!button) return;
  button.addEventListener('click', () => {
    button.classList.add('is-busy');
    router.handle();
    setTimeout(() => button.classList.remove('is-busy'), 500);
  });
}

function setupGlobalErrors() {
  let lastToastAt = 0;
  const report = (message) => {
    const now = Date.now();
    if (now - lastToastAt < 4000) return;
    lastToastAt = now;
    showToast(message, 'error');
  };
  window.addEventListener('unhandledrejection', (event) => {
    const reason = event.reason;
    if (reason && (reason.name === 'AbortError' || reason.code === 'ABORTED')) return;
    console.error('未处理的 Promise 异常', reason);
    report('页面异常：' + (reason && reason.message ? reason.message : String(reason)));
  });
  window.addEventListener('error', (event) => {
    if (event && event.message) report('页面异常：' + event.message);
  });
}

export function setConnection(state) {
  const node = document.getElementById('conn-status');
  const text = document.getElementById('conn-text');
  if (!node || !text) return;
  node.className = 'conn-status conn-' + state;
  text.textContent = CONNECTION_LABELS[state] || CONNECTION_LABELS.unknown;
}

function startConnectionProbe() {
  const probe = async () => {
    if (document.hidden) return;
    try {
      await api.healthz();
      setConnection('ok');
    } catch (error) {
      setConnection('danger');
    }
  };
  probe();
  setInterval(probe, 15000);
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) probe();
  });
}

function startActiveRunPill() {
  const pill = document.getElementById('active-run-pill');
  const label = document.getElementById('active-run-label');
  if (!pill || !label) return;
  let refreshing = false;
  const refresh = async () => {
    if (refreshing || document.hidden) return;
    refreshing = true;
    try {
      const active = await api.activeRun();
      if (active && active.run_id) {
        pill.hidden = false;
        pill.href = '#/runs/' + encodeURIComponent(active.run_id);
        label.textContent = '运行中 · ' + String(active.name || active.run_id).slice(0, 24);
      } else {
        pill.hidden = true;
      }
    } catch (error) {
      pill.hidden = true;
    } finally {
      refreshing = false;
    }
  };
  refreshActiveRun = refresh;
  window.addEventListener('app:active-run-changed', refresh);
  refresh();
  setInterval(refresh, 5000);
}

async function loadShellInfo() {
  try {
    const about = await api.about();
    if (about) {
      const version = String(about.version || about.ui_version || '').replace(/^v/i, '');
      const versionText = version ? 'v' + version : '';
      for (const id of ['app-version', 'footer-version']) {
        const node = document.getElementById(id);
        if (node) node.textContent = versionText || node.textContent;
      }
      const details = [
        about.version ? 'Crestload ' + about.version : '',
        about.go_version ? 'Go ' + about.go_version : '',
        about.commit ? 'commit ' + String(about.commit).slice(0, 8) : '',
        about.build_date ? 'build ' + about.build_date : '',
      ]
        .filter(Boolean)
        .join(' · ');
      const versionNode = document.getElementById('app-version');
      if (versionNode && details) versionNode.title = details;
      window.__crestload.version = window.__crestload.version || about.version || '';
    }
  } catch (error) {
    /* version badge is optional */
  }
  try {
    const system = await api.system();
    const hostNode = document.getElementById('side-host-name');
    if (hostNode && system && system.hostname) {
      hostNode.textContent = system.hostname;
      const host = document.getElementById('side-host');
      if (host) host.title = '压测机：' + system.hostname + (system.os ? ' · ' + system.os + '/' + system.arch : '');
    }
  } catch (error) {
    /* host name is optional */
  }
}

export function main() {
  if (!window.echarts) {
    showToast('ECharts 图表库加载失败，趋势图不可用', 'error');
  }
  setupTheme();
  setupDrawer();
  setupGlobalErrors();
  startConnectionProbe();
  startActiveRunPill();
  loadShellInfo();

  const router = new Router({
    container: document.getElementById('app-main'),
    onNavigate: updateShell,
  });

  router
    .add('/', homePage)
    .add('/scenario', scenarioPage)
    .add('/scenario/:id', scenarioPage)
    .add('/scripts', scriptsPage)
    .add('/scripts/:id', scriptsPage)
    .add('/host', hostPage)
    .add('/runs/:id', runPage)
    .add('/history', historyPage)
    .add('/report/:id', reportPage)
    .add('/compare/:a/:b', comparePage);

  setupRefresh(router);
  router.start();
  window.__crestload = window.__crestload || {};
  window.__crestload.router = router;
  window.__crestload.ready = true;
}

if (typeof window !== 'undefined' && typeof document !== 'undefined' && !window.__crestloadTestMode) {
  main();
}
