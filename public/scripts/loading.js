/**
 * loading 占位 & 开发态 :5174 端口自愈收敛至统一入口 :5173
 * 解决首次加载时白屏及误入子开发服端口跳转失配的问题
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
      nextPath = '/manage/dashboard/workplace';
    } else if (isLegacyManage) {
      nextPath = `/manage${pathname}`;
    }
    window.location.replace(
      `${window.location.protocol}//${window.location.hostname}:5173${nextPath}${search}${hash}`,
    );
    return;
  }

  let isDarkTheme = false;
  try {
    const savedTheme = window.localStorage.getItem('beike_agi_theme');
    isDarkTheme =
      savedTheme === 'dark' ||
      (savedTheme === 'system' &&
        window.matchMedia('(prefers-color-scheme: dark)').matches);
  } catch {
    /* ignore */
  }
  const pageBg = isDarkTheme ? '#121214' : '#f8fafc';
  const siderBg = isDarkTheme ? '#16161a' : '#ffffff';
  const headerBg = isDarkTheme ? '#141418' : '#eef2f6';
  const borderColor = isDarkTheme ? 'rgba(255,255,255,0.08)' : '#e2e8f0';
  const skeletonFill = isDarkTheme ? 'rgba(255,255,255,0.06)' : '#f1f5f9';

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
        .beike-shell-skeleton {
          display: flex;
          width: 100%;
          height: 100vh;
          background: ${pageBg};
        }
        .beike-shell-sider {
          width: 224px;
          flex-shrink: 0;
          background: ${siderBg};
          border-right: 1px solid ${borderColor};
          padding: 16px 14px;
          box-sizing: border-box;
        }
        .beike-shell-main {
          flex: 1;
          min-width: 0;
          display: flex;
          flex-direction: column;
        }
        .beike-shell-header {
          height: 50px;
          background: ${headerBg};
          border-bottom: 1px solid ${borderColor};
        }
        .beike-shell-line {
          height: 14px;
          border-radius: 6px;
          background: ${skeletonFill};
          margin-bottom: 12px;
        }
        @media (max-width: 767px) {
          .beike-shell-sider { display: none; }
        }
      </style>
      <div class="beike-shell-skeleton" aria-hidden="true">
        <div class="beike-shell-sider">
          <div class="beike-shell-line" style="width: 112px; height: 24px; margin-bottom: 24px;"></div>
          <div class="beike-shell-line" style="width: 82%;"></div>
          <div class="beike-shell-line" style="width: 76%;"></div>
          <div class="beike-shell-line" style="width: 68%;"></div>
          <div class="beike-shell-line" style="width: 74%; margin-top: 22px;"></div>
          <div class="beike-shell-line" style="width: 64%;"></div>
        </div>
        <div class="beike-shell-main">
          <div class="beike-shell-header"></div>
        </div>
      </div>
    `;
  }
})();
