/**
 * loading 静默底板 & 开发态 :5174 端口自愈收敛至统一入口 :5173
 * 0ms 仅输出与真实 ProLayout 1:1 尺寸匹配的纯色壳层底板，轻提示延后 450ms 显现，彻底消除灰条骨架闪烁
 */
(() => {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = 'zh-CN';
    document.documentElement.setAttribute('translate', 'no');
  }
  if (typeof window !== 'undefined' && window.location.port === '5174') {
    const LEGACY_MANAGE_PREFIXES = [
      '/dashboard',
      '/ali',
      '/meituan',
      '/jd',
      '/suppliers',
      '/rules',
      '/datacenter',
      '/tech',
      '/novel',
      '/quark',
      '/ai',
      '/admin',
      '/quark-account',
      '/meituan-novel',
      '/jd-graphic',
      '/jd-video',
      '/ai-center',
      '/account',
      '/user',
    ];
    const pathname = window.location.pathname || '/';
    const search = window.location.search || '';
    const hash = window.location.hash || '';
    const isLegacyManage = LEGACY_MANAGE_PREFIXES.some(
      (prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`),
    );
    let nextPath = pathname;
    if (pathname === '/manage') {
      nextPath = '/manage/';
    } else if (pathname.startsWith('/manage/')) {
      nextPath = pathname;
    } else if (pathname === '/' && !search.includes('auth=')) {
      nextPath = '/manage/';
    } else if (isLegacyManage) {
      nextPath = `/manage${pathname}`;
    }
    window.location.replace(
      `${window.location.protocol}//${window.location.hostname}:5173${nextPath}${search}${hash}`,
    );
    return;
  }

  const pathname = typeof window !== 'undefined' ? window.location.pathname || '' : '';
  if (pathname === '/manage/user/login' || pathname.startsWith('/manage/user/')) {
    return;
  }

  let isDarkTheme = false;
  try {
    const savedTheme = (window.localStorage.getItem('beike_agi_theme') ?? window.localStorage.getItem('beike_theme'));
    isDarkTheme =
      savedTheme === 'dark' ||
      (savedTheme === 'system' &&
        window.matchMedia('(prefers-color-scheme: dark)').matches);
  } catch {
    /* ignore */
  }
  if (!isDarkTheme && document.documentElement.classList.contains('dark')) {
    isDarkTheme = true;
  }

  let sidebarCollapsed = false;
  try {
    const collapsedRaw = window.localStorage.getItem('beike.sidebar.collapsed');
    sidebarCollapsed = collapsedRaw === 'true' || collapsedRaw === '1';
  } catch {
    /* ignore */
  }

  const pageBg = isDarkTheme ? '#121214' : '#f8fafc';
  const siderBg = isDarkTheme ? '#16161a' : '#ffffff';
  const headerBg = isDarkTheme ? '#141519' : '#eef2f6';
  const borderColor = isDarkTheme ? 'rgba(255,255,255,0.08)' : 'rgba(226,232,240,0.85)';
  const hintBg = isDarkTheme ? 'rgba(255,255,255,0.06)' : 'rgba(15,23,42,0.06)';
  const hintText = isDarkTheme ? 'rgba(228,228,231,0.55)' : 'rgba(100,116,139,0.75)';

  const _root = document.querySelector('#root');
  if (_root && _root.innerHTML === '') {
    _root.innerHTML = `
      <style>
        html, body, #root {
          height: 100%;
          margin: 0;
          padding: 0;
          background: ${pageBg};
        }
        @keyframes beikeDelayedHint {
          0%, 82% { opacity: 0; }
          100% { opacity: 1; }
        }
        .beike-shell-backdrop {
          display: flex;
          width: 100%;
          height: 100vh;
          background: ${pageBg};
          --backdrop-sidebar-w: ${sidebarCollapsed ? '64px' : '240px'};
          --backdrop-header-h: 52px;
        }
        @media (min-width: 1536px) {
          .beike-shell-backdrop {
            --backdrop-sidebar-w: ${sidebarCollapsed ? '64px' : '250px'};
            --backdrop-header-h: 54px;
          }
        }
        @media (min-width: 1920px) {
          .beike-shell-backdrop {
            --backdrop-sidebar-w: ${sidebarCollapsed ? '64px' : '266px'};
            --backdrop-header-h: 56px;
          }
        }
        @media (min-width: 2400px) {
          .beike-shell-backdrop {
            --backdrop-sidebar-w: ${sidebarCollapsed ? '64px' : '282px'};
            --backdrop-header-h: 58px;
          }
        }
        .beike-backdrop-sider {
          width: var(--backdrop-sidebar-w, 240px);
          flex-shrink: 0;
          background: ${siderBg};
          border-right: 1px solid ${borderColor};
          box-sizing: border-box;
        }
        .beike-backdrop-main {
          flex: 1;
          min-width: 0;
          display: flex;
          flex-direction: column;
          background: ${pageBg};
        }
        .beike-backdrop-header {
          height: var(--backdrop-header-h, 52px);
          background: ${headerBg};
          flex-shrink: 0;
        }
        .beike-backdrop-body {
          flex: 1;
          padding: 20px 24px;
        }
        .beike-backdrop-hint {
          display: inline-flex;
          align-items: center;
          gap: 8px;
          padding: 6px 12px;
          border-radius: 999px;
          background: ${hintBg};
          color: ${hintText};
          font-size: 12px;
          opacity: 0;
          animation: beikeDelayedHint 0.55s ease forwards;
        }
        @media (max-width: 767px) {
          .beike-backdrop-sider { display: none; }
        }
      </style>
      <div class="beike-shell-backdrop" aria-hidden="true">
        <div class="beike-backdrop-sider"></div>
        <div class="beike-backdrop-main">
          <div class="beike-backdrop-header"></div>
          <div class="beike-backdrop-body">
            <div class="beike-backdrop-hint">正在载入工作台…</div>
          </div>
        </div>
      </div>
    `;
  }
})();
