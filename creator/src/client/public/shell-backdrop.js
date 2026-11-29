/* global document, localStorage, sessionStorage, window */
/**
 * 创作端首帧静默壳层底板（无灰条骨架）：
 * 当处于已登录工作区路径且 #root 尚为空时，0ms 预绘与管理端 1:1 对齐的侧栏/顶栏/画布底色，
 * 消除从 /manage/* 切回创作空间瞬间的空屏闪白与侧栏宽度跳变。
 */
(function () {
  if (typeof window === 'undefined' || typeof document === 'undefined') return;
  var pathname = window.location.pathname || '/';
  var WORKSPACE_PREFIXES = ['/home', '/canvas', '/skills', '/library', '/assets', '/generate'];
  var isWorkspace = WORKSPACE_PREFIXES.some(function (prefix) {
    return pathname === prefix || pathname.indexOf(prefix + '/') === 0;
  });
  if (!isWorkspace) return;

  var rootEl = document.getElementById('root');
  if (!rootEl || rootEl.innerHTML !== '') return;

  var hasSession = false;
  var hasTabs =
    pathname.indexOf('/canvas') === 0 ||
    pathname.indexOf('/skills') === 0 ||
    pathname.indexOf('/library') === 0 ||
    pathname.indexOf('/assets') === 0 ||
    pathname.indexOf('/generate') === 0;
  try {
    var sessionRaw = sessionStorage.getItem('beike_agi_session_cache_v1');
    var cached = sessionRaw ? JSON.parse(sessionRaw) : null;
    var age = cached && Date.now() - cached.ts;
    hasSession = Boolean(cached && typeof cached.ts === 'number' && age >= 0 && age < 5 * 60 * 1000);
    var userKey = cached && typeof cached.userKey === 'string' ? cached.userKey : '';
    if (!hasTabs && hasSession && userKey) {
      var tabsRaw = sessionStorage.getItem('beike_unified_tabs_v1_' + userKey);
      hasTabs = Boolean(tabsRaw && tabsRaw !== '[]');
    }
  } catch {
    /* ignore */
  }
  if (!hasSession) return;

  var dark = document.documentElement.classList.contains('dark');
  var collapsed = false;
  try {
    var cRaw = localStorage.getItem('beike.sidebar.collapsed');
    collapsed = cRaw === '1' || cRaw === 'true';
  } catch {
    /* ignore */
  }

  var pageBg = dark ? '#121214' : '#f8fafc';
  var siderBg = dark ? '#16161a' : '#ffffff';
  var headerBg = dark ? '#141519' : '#eef2f6';
  var borderColor = dark ? 'rgba(255,255,255,0.1)' : 'rgba(226,232,240,0.85)';

  rootEl.innerHTML =
    '<style>' +
    'html,body,#root{height:100%;margin:0;padding:0;background:' + pageBg + ';}' +
    '.beike-creator-backdrop{display:flex;width:100%;height:100vh;background:' + pageBg + ';--cb-sider:' + (collapsed ? '64px' : '240px') + ';--cb-header:52px;}' +
    '@media (min-width:1536px){.beike-creator-backdrop{--cb-sider:' + (collapsed ? '64px' : '250px') + ';--cb-header:54px;}}' +
    '@media (min-width:1920px){.beike-creator-backdrop{--cb-sider:' + (collapsed ? '64px' : '266px') + ';--cb-header:56px;}}' +
    '@media (min-width:2400px){.beike-creator-backdrop{--cb-sider:' + (collapsed ? '64px' : '282px') + ';--cb-header:58px;}}' +
    '.beike-creator-sider{width:var(--cb-sider);flex-shrink:0;background:' + siderBg + ';border-right:1px solid ' + borderColor + ';box-sizing:border-box;}' +
    '.beike-creator-main{flex:1;min-width:0;display:flex;flex-direction:column;background:' + pageBg + ';}' +
    '.beike-creator-header{height:var(--cb-header);background:' + (hasTabs ? headerBg : 'transparent') + ';flex-shrink:0;}' +
    '@media (max-width:767px){.beike-creator-sider{width:52px;}}' +
    '</style>' +
    '<div class="beike-creator-backdrop" aria-hidden="true">' +
    '<div class="beike-creator-sider"></div>' +
    '<div class="beike-creator-main"><div class="beike-creator-header"></div></div>' +
    '</div>';
})();
