// gostress Web UI bootstrap: hash router, top-nav state, version badge and
// global error reporting. No build step: this file is served as an ES module.

import { api } from './api.js';
import { Router } from './router.js';
import { showToast } from './dom.js';
import { homePage } from './pages/home.js';
import { scriptsPage } from './pages/scripts.js';
import { runPage } from './pages/run.js';
import { historyPage } from './pages/history.js';
import { reportPage } from './pages/report.js';

const NAV_MATCHERS = {
  home: (path) => path === '/',
  scripts: (path) => path === '/scripts' || path.startsWith('/scripts/'),
  history: (path) => path === '/history' || path.startsWith('/report/') || path.startsWith('/runs/'),
};

function updateNav(current) {
  const path = current && current.path ? current.path : '/';
  const links = document.querySelectorAll('#main-nav a[data-nav]');
  for (const link of links) {
    const key = link.getAttribute('data-nav');
    const matcher = NAV_MATCHERS[key];
    if (matcher && matcher(path)) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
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

async function loadAbout() {
  const host = document.getElementById('app-version');
  if (!host) return;
  try {
    const about = await api.about();
    if (!about) return;
    const version = about.ui_version || about.version || '';
    host.textContent = version ? 'v' + version : '';
    const details = [
      about.version ? 'gostress ' + about.version : '',
      about.go_version ? 'Go ' + about.go_version : '',
      about.commit ? 'commit ' + String(about.commit).slice(0, 8) : '',
      about.build_date ? 'build ' + about.build_date : '',
    ]
      .filter(Boolean)
      .join(' · ');
    if (details) host.title = details;
  } catch (error) {
    /* version badge is optional */
  }
}

function startActiveRunPolling() {
  const link = document.getElementById('active-run-link');
  const text = document.getElementById('active-run-text');
  if (!link || !text) return;
  const refresh = async () => {
    if (document.hidden) return;
    try {
      const active = await api.activeRun();
      if (active && active.run_id) {
        link.hidden = false;
        link.href = '#/runs/' + encodeURIComponent(active.run_id);
        const label = active.name || active.run_id;
        text.textContent = '运行中 · ' + String(label).slice(0, 28);
      } else {
        link.hidden = true;
      }
    } catch (error) {
      link.hidden = true;
    }
  };
  refresh();
  setInterval(refresh, 15000);
}

const router = new Router({
  container: document.getElementById('app-main'),
  onNavigate: updateNav,
});

router
  .add('/', homePage)
  .add('/scripts', scriptsPage)
  .add('/scripts/:id', scriptsPage)
  .add('/runs/:id', runPage)
  .add('/history', historyPage)
  .add('/report/:id', reportPage);

setupGlobalErrors();
router.start();
loadAbout();
startActiveRunPolling();
