/* global document, localStorage, window */
(function () {
  var dark = false;
  try {
    var theme = (localStorage.getItem('beike_agi_theme') ?? localStorage.getItem('beike_theme'));
    dark =
      theme === 'dark' ||
      (theme === 'system' &&
        typeof window.matchMedia === 'function' &&
        window.matchMedia('(prefers-color-scheme: dark)').matches);
  } catch {
    /* Storage can be blocked; the app still applies the theme after launch. */
  }
  var root = document.documentElement;
  root.classList.toggle('dark', dark);
  root.style.colorScheme = dark ? 'dark' : 'light';
  root.style.backgroundColor = dark ? '#121214' : '#f8fafc';
  try {
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute('content', dark ? '#121214' : '#f8fafc');
  } catch {
    /* ignore */
  }
})();
