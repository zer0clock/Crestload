// Early theme bootstrap: runs as a classic blocking script in <head> so the
// correct theme is applied before the first paint. Kept dependency-free.
(function () {
  var KEY = 'crestload.theme';
  var THEMES = ['light', 'dark'];

  function resolveTheme(stored) {
    return stored === 'light' || stored === 'dark' ? stored : 'dark';
  }

  function applyInitialTheme(stored) {
    var theme = resolveTheme(stored);
    document.documentElement.setAttribute('data-theme', theme);
    return theme;
  }

  function readStoredTheme() {
    try {
      return window.localStorage.getItem(KEY);
    } catch (error) {
      /* storage can be unavailable in private mode */
      return 'dark';
    }
  }

  // Test hook: lets the Node unit suite drive every branch of the bootstrap
  // without changing how the browser loads this classic script.
  window.__crestloadThemeInit = {
    themes: THEMES,
    resolveTheme: resolveTheme,
    applyInitialTheme: applyInitialTheme,
    readStoredTheme: readStoredTheme,
  };

  applyInitialTheme(readStoredTheme());
})();
