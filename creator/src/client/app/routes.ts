import { lazy, type ComponentType } from 'react';
import { normalizeAppView, type AppView } from '@client/store/appView';
import { canonicalManageHref } from '@shared/domain/shell/manageNavigation';

/**
 * React.lazy 动态代码分割与自动容错重试机制
 * （模态框/抽屉按需加载，防无限循环刷新）
 */
export function lazyWithRetry<P = Record<string, unknown>>(
  factory: () => Promise<{ default: ComponentType<P> }>,
) {
  return lazy(async () => {
    try {
      return await factory();
    } catch (err: unknown) {
      console.warn('[Vite Lazy] Chunk import failed, retrying in 300ms...', err);
      await new Promise((r) => setTimeout(r, 300));
      try {
        return await factory();
      } catch (retryErr: unknown) {
        console.warn('[Vite Lazy] Second retry in 800ms...', retryErr);
        await new Promise((r) => setTimeout(r, 800));
        try {
          return await factory();
        } catch (finalErr) {
          if (typeof window !== 'undefined') {
            try {
              const lastReload = Number(sessionStorage.getItem('__vite_lazy_reload_ts') || '0');
              const now = Date.now();
              if (now - lastReload > 10000) {
                sessionStorage.setItem('__vite_lazy_reload_ts', String(now));
                window.location.reload();
              }
            } catch {
              /* ignore storage errors */
            }
          }
          throw finalErr;
        }
      }
    }
  });
}

const VIEW_TO_PATH: Partial<Record<AppView, string>> = {
  home: '/home',
  generate: '/generate',
  assets: '/history',
  asset_library: '/library',
  canvas: '/canvas',
  settings: '/settings',
  skills: '/skill',
};

const PATH_TO_VIEW: Record<string, AppView> = {
  '/': 'home',
  '/portal': 'home',
  '/home': 'home',
  '/generate': 'generate',
  '/canvas': 'canvas',
  '/skill': 'skills',
  '/skills': 'skills',
  '/library': 'asset_library',
  '/assets': 'asset_library',
  '/history': 'assets',
  '/settings': 'settings',
};

export function normalizePathname(pathname: string): string {
  if (!pathname) return '/';
  const cleaned = pathname.trim().toLowerCase();
  return cleaned.length > 1 ? cleaned.replace(/\/+$/, '') : cleaned;
}

export function isWorkspacePathname(pathname: string): boolean {
  const normalized = normalizePathname(pathname);
  return normalized !== '/' && normalized !== '/portal' && normalized in PATH_TO_VIEW;
}

const LEGACY_MANAGE_PATH_PREFIXES = [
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
  '/quark-account',
  '/meituan-novel',
  '/jd-graphic',
  '/jd-video',
  '/ai-center',
  '/account',
];

export function isLegacyManagePathname(pathname: string): boolean {
  const normalized = normalizePathname(pathname);
  return LEGACY_MANAGE_PATH_PREFIXES.some(
    (prefix) => normalized === prefix || normalized.startsWith(`${prefix}/`),
  );
}

export function isAuthPathname(pathname: string): boolean {
  return normalizePathname(pathname) === '/login';
}

export function legalDocFromPathname(pathname: string): 'terms' | 'privacy' | null {
  const normalized = normalizePathname(pathname);
  if (normalized === '/terms') return 'terms';
  if (normalized === '/privacy') return 'privacy';
  return null;
}

export function parseViewFromSearchParams(search: string): AppView {
  const params = new URLSearchParams(search);
  const raw = params.get('view') || 'home';
  const normalized = raw === 'asset_library' && params.get('tab') === 'canvas' ? 'assets' : raw;
  return normalizeAppView(normalized) ?? 'home';
}

export function parseViewFromLocation(pathname: string, search: string): AppView {
  const params = new URLSearchParams(search);
  if (params.has('view')) {
    return parseViewFromSearchParams(search);
  }
  const normalizedPath = normalizePathname(pathname);
  if ((normalizedPath === '/library' || normalizedPath === '/assets') && params.get('tab') === 'canvas') {
    return 'assets';
  }
  return PATH_TO_VIEW[normalizedPath] ?? 'home';
}

export function parseAssetLibraryTab(search: string): 'canvas' | 'media' {
  return new URLSearchParams(search).get('tab') === 'canvas' ? 'canvas' : 'media';
}

export function buildViewSearchParams(view: AppView, extra?: Record<string, string>): string {
  const params = new URLSearchParams();
  if (view !== 'home') {
    params.set('view', view);
  }
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (v) params.set(k, v);
    }
  }
  return params.toString();
}

export function buildRouteUrl(view: AppView, extra?: Record<string, string>, hash = ''): string {
  const isCanvasHome = view === 'home' && extra?.mode === 'canvas';
  const pathname = isCanvasHome ? '/canvas' : (VIEW_TO_PATH[view] || '/home');
  const params = new URLSearchParams();
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (!v || k === 'view') continue;
      if (isCanvasHome && k === 'mode') continue;
      params.set(k, v);
    }
  }
  const query = params.toString();
  return `${pathname}${query ? `?${query}` : ''}${hash}`;
}

export function readRouteSearch(location: Pick<Location, 'search'>, state: unknown): string {
  if (location.search) return location.search;
  if (state && typeof state === 'object' && 'beikeRoute' in state && typeof state.beikeRoute === 'string') {
    return state.beikeRoute;
  }
  return '';
}

export function syncViewToHistory(view: AppView, extra?: Record<string, string>, replace = false) {
  if (typeof window === 'undefined') return;
  const next = buildViewSearchParams(view, extra);
  const { history, location } = window;
  const targetUrl = buildRouteUrl(view, extra, location.hash);
  const currentUrl = `${location.pathname}${location.search}${location.hash}`;
  if (currentUrl === targetUrl && history.state?.beikeRoute === next) return;
  const state = { ...history.state, beikeRoute: next };
  if (replace) history.replaceState(state, '', targetUrl);
  else history.pushState(state, '', targetUrl);
}

/** 将历史 /admin* 路径归一化为管理中台 /manage 下的规范相对地址（保留并正确合并查询参数与锚点）。 */
export function resolveLegacyAdminManageHref(pathname: string, search = '', hash = ''): string {
  const segment = pathname.split('/')[2] || '';
  let mappedPath: string;
  switch (segment) {
    case '':
    case 'overview':
    case 'channels':
      mappedPath = '/ai/channels';
      break;
    case 'plaza':
      mappedPath = '/ai/models';
      break;
    case 'keys':
      mappedPath = '/ai/keys';
      break;
    case 'logs':
      mappedPath = '/ai/billing-logs';
      break;
    default:
      mappedPath = pathname;
      break;
  }
  return canonicalManageHref(`${mappedPath}${search}${hash}`);
}
