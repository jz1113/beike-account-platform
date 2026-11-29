/* global document, localStorage, window */
/**
 * 管理端首屏主题同步脚本（同步执行，勿加 async/defer）。
 * 与创作端 creator/src/client/public/theme-init.js 共用 localStorage 键 beike_agi_theme，
 * 在首帧绘制前写入 html.dark / color-scheme / 背景兜底，消除跨端跳转的深色闪白。
 */
(function () {
  var root = document.documentElement;
  var isDark = false;
  try {
    var saved = localStorage.getItem('beike_agi_theme');
    var prefersDark =
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-color-scheme: dark)').matches;
    // 与创作端一致：仅 'dark' 或 'system'+系统深色 时为深色，空值/异常值按浅色处理
    if (saved === 'dark') isDark = true;
    else if (saved === 'system') isDark = prefersDark;
  } catch (e) {
    /* 存储被禁用时保持浅色，应用启动后会再次对齐 */
  }
  root.classList.toggle('dark', isDark);
  root.style.colorScheme = isDark ? 'dark' : 'light';
  root.style.backgroundColor = isDark ? '#121214' : '#f8fafc';
  try {
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute('content', isDark ? '#121214' : '#f8fafc');
  } catch (e) {
    /* ignore */
  }
})();
