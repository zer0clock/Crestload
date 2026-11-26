// Early theme bootstrap: runs as a classic blocking script in <head> so the
// correct theme is applied before the first paint. Kept dependency-free.
(function () {
  var KEY = 'gostress.theme';
  var theme = 'dark';
  try {
    var stored = window.localStorage.getItem(KEY);
    if (stored === 'light' || stored === 'dark') theme = stored;
  } catch (error) {
    /* storage can be unavailable in private mode */
  }
  document.documentElement.setAttribute('data-theme', theme);
})();
