import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { isAppView, normalizeAppView } from '@client/store/appView';
import type { ChatSession, GenerationTask } from '@client/store/appStoreTypes';
import { canonicalManageHref } from '@shared/domain/shell/manageNavigation';
import {
  buildRouteUrl,
  buildViewSearchParams,
  isAuthPathname,
  isLegacyManagePathname,
  isWorkspacePathname,
  parseAssetLibraryTab,
  parseViewFromLocation,
  parseViewFromSearchParams,
  readRouteSearch,
  resolveLegacyAdminManageHref,
  syncViewToHistory,
} from './routes';
import { SidebarHistory } from './SidebarHistory';

const state = vi.hoisted(() => ({ sessions: [] as ChatSession[], currentSessionId: 'chat' }));
vi.mock('@client/store', () => ({ useAppStore: (select: (value: typeof state) => unknown) => select(state) }));
vi.mock('@client/shared/api/apiClient', () => ({ proxyMediaUrl: (url: string) => url }));
const render = () => renderToStaticMarkup(createElement(SidebarHistory, {
  currentView: 'generate', onOpenSession: vi.fn(), onCreateConversation: vi.fn(),
}));
const agent = { id: 'agent-task-current', mediaType: 'agent', prompt: 'hello', status: 'SUCCESS', createdAt: 3 } as GenerationTask;

describe('retired studio views', () => {
  it.each(['ppt_generator', 'avatar', 'digital_human', 'workshop', 'buyer_show', 'headline_poster', 'keyword_review', 'video_sales', 'daihuo'])('returns %s links and saved views to home', (view) => {
    expect(normalizeAppView(view)).toBe('home');
    expect(parseViewFromSearchParams(`?view=${view}`)).toBe('home');
    expect(isAppView(view)).toBe(false);
  });
});

describe('path-based workspace routing', () => {
  it.each([
    ['/home', '', 'home'],
    ['/skill', '', 'skills'],
    ['/skills', '', 'skills'],
    ['/canvas', '', 'canvas'],
    ['/canvas', '?project=proj-1', 'canvas'],
    ['/generate', '', 'generate'],
    ['/library', '', 'asset_library'],
    ['/assets', '', 'asset_library'],
    ['/history', '', 'assets'],
    ['/history', '?tab=canvas', 'assets'],
    ['/settings', '', 'settings'],
    ['/', '?view=skills', 'skills'],
  ] as const)('resolves %s%s to %s', (pathname, search, expected) => {
    expect(parseViewFromLocation(pathname, search)).toBe(expected);
  });

  it('builds clean path URLs without query clutter', () => {
    expect(buildRouteUrl('home')).toBe('/home');
    expect(buildRouteUrl('home', { mode: 'canvas' })).toBe('/canvas');
    expect(buildRouteUrl('canvas', { project: 'proj-9' })).toBe('/canvas?project=proj-9');
    expect(buildRouteUrl('skills')).toBe('/skill');
    expect(buildRouteUrl('asset_library')).toBe('/library');
    expect(buildRouteUrl('assets')).toBe('/history');
    expect(buildRouteUrl('assets', { tab: 'canvas' })).toBe('/history?tab=canvas');
    expect(buildRouteUrl('generate')).toBe('/generate');
  });

  it('distinguishes portal root and auth pages from workspace paths', () => {
    expect(isWorkspacePathname('/')).toBe(false);
    expect(isWorkspacePathname('/portal')).toBe(false);
    expect(isWorkspacePathname('/login')).toBe(false);
    expect(isWorkspacePathname('/register')).toBe(false);
    expect(isWorkspacePathname('/reset-password')).toBe(false);
    expect(isWorkspacePathname('/home')).toBe(true);
    expect(isWorkspacePathname('/skill')).toBe(true);
    expect(isWorkspacePathname('/canvas')).toBe(true);
    expect(isAuthPathname('/login')).toBe(true);
    expect(isAuthPathname('/register')).toBe(false);
    expect(isAuthPathname('/reset-password')).toBe(false);
    expect(isAuthPathname('/')).toBe(false);
  });

  it.each(['/', '/portal', '/home', '/canvas', '/unknown'])('does not trigger login for %s', (pathname) => {
    expect(isAuthPathname(pathname)).toBe(false);
  });

  it.each([
    ['/quark', '', '/manage/quark/accounts'],
    ['/quark/accounts', '', '/manage/quark/accounts'],
    ['/quark/review', '?page=2', '/manage/quark/review?page=2'],
    ['/ai', '', '/manage/ai/channels'],
    ['/ai/channels', '?view=gpu-logs', '/manage/ai/channels?view=billing'],
    ['/ai/models', '', '/manage/ai/channels?view=models'],
    ['/ai/projects', '', '/manage/ai/projects'],
    ['/ai/relay-channels', '', '/manage/ai/channels'],
    ['/ai/billing-logs', '', '/manage/ai/channels?view=billing'],
    ['/ai/keys', '', '/manage/ai/channels?view=keys'],
  ] as const)('intercepts legacy manage path %s%s and canonicalizes to %s', (pathname, search, expected) => {
    expect(isLegacyManagePathname(pathname)).toBe(true);
    expect('/manage' + canonicalManageHref(pathname + search)).toBe(expected);
  });

  it.each([
    ['/admin/plaza', '', '', '/manage/ai/channels?view=models'],
    ['/admin/plaza', '?q=wan&page=2', '#top', '/manage/ai/channels?view=models&q=wan&page=2#top'],
    ['/admin/plaza', '?sub=pricing&vendor=qwen', '', '/manage/ai/channels?view=pricing&vendor=qwen'],
    ['/admin/keys', '?page=3', '', '/manage/ai/channels?view=keys&page=3'],
    ['/admin/logs', '?range=7d', '#list', '/manage/ai/channels?view=billing&range=7d#list'],
    ['/admin/overview', '?tab=models', '', '/manage/ai/channels?view=models'],
  ] as const)('merges query and hash safely for legacy admin path %s%s%s -> %s', (pathname, search, hash, expected) => {
    const resolved = '/manage' + resolveLegacyAdminManageHref(pathname, search, hash);
    expect(resolved).toBe(expected);
    expect(resolved.split('?').length).toBeLessThanOrEqual(2);
  });

  it.each([
    '/',
    '/home',
    '/canvas',
    '/skill',
    '/skills',
    '/library',
    '/assets',
    '/history',
    '/settings',
    '/generate',
    '/portal',
    '/login',
    '/terms',
    '/privacy',
    '/unknown',
  ])('does not treat creator or public path %s as a legacy manage path', (pathname) => {
    expect(isLegacyManagePathname(pathname)).toBe(false);
  });
});

describe('history and library navigation', () => {
  it.each(['assets', 'asset_library'] as const)('round trips the %s view independently', (view) => {
    expect(parseViewFromSearchParams(buildViewSearchParams(view))).toBe(view);
    expect(isAppView(view)).toBe(true);
  });
});

describe('asset library tab links', () => {
  it('restores the canvas tab from a shareable asset page URL', () => {
    const search = buildViewSearchParams('assets', { tab: 'canvas' });
    expect(parseViewFromSearchParams(search)).toBe('assets');
    expect(parseAssetLibraryTab(search)).toBe('canvas');
  });
  it('redirects the earlier library canvas link to the asset workspace', () => {
    expect(parseViewFromSearchParams('?view=asset_library&tab=canvas')).toBe('assets');
  });
  it.each(['', '?view=asset_library', '?view=asset_library&tab=unknown'])('keeps legacy and unknown links in the media library: %s', search => {
    expect(parseAssetLibraryTab(search)).toBe('media');
  });
});

it('upgrades legacy links to clean paths and avoids duplicate history entries', () => {
  const location = { pathname: '/', search: '?view=skills', hash: '' };
  const applyUrl = (url: string) => {
    const parsed = new URL(url, 'https://example.test');
    location.pathname = parsed.pathname;
    location.search = parsed.search;
    location.hash = parsed.hash;
  };
  const history = {
    state: null as { beikeRoute: string } | null,
    replaceState: vi.fn((nextState: { beikeRoute: string }, _title: string, url: string) => {
      history.state = nextState;
      applyUrl(url);
    }),
    pushState: vi.fn((nextState: { beikeRoute: string }, _title: string, url: string) => {
      history.state = nextState;
      applyUrl(url);
    }),
  };
  vi.stubGlobal('window', { location, history });
  try {
    expect(readRouteSearch(location, { beikeRoute: 'view=canvas' })).toBe('?view=skills');
    syncViewToHistory('skills', {}, true);
    expect(history.replaceState).toHaveBeenCalledWith({ beikeRoute: 'view=skills' }, '', '/skill');
    syncViewToHistory('assets', { tab: 'canvas' });
    syncViewToHistory('assets', { tab: 'canvas' });
    expect(history.pushState).toHaveBeenCalledExactlyOnceWith({ beikeRoute: 'view=assets&tab=canvas' }, '', '/history?tab=canvas');
    const restored = readRouteSearch(location, history.state);
    expect(parseViewFromLocation(location.pathname, restored)).toBe('assets');
    expect(parseAssetLibraryTab(restored)).toBe('canvas');
  } finally {
    vi.unstubAllGlobals();
  }
});

describe('sidebar conversation history', () => {
  it('lists Agent and media conversations while excluding canvas projects and empty drafts', () => {
    state.sessions = [
      { id: 'canvas-session:project-a', canvasProjectId: 'project-a', title: '画布专属对话', createdAt: 4, tasks: [agent] },
      { id: 'chat', title: '当前 Agent 对话', createdAt: 3, tasks: [agent] },
      { id: 'image', title: '普通生成记录', createdAt: 2, tasks: [{ ...agent, id: 'image-task', mediaType: 'image' }] },
      { id: 'empty', title: '空白草稿', createdAt: 1, tasks: [] },
    ];
    const html = render();
    expect(html).toContain('创作对话');
    expect(html).toContain('当前 Agent 对话');
    expect(html).not.toContain('>Agent<');
    expect(html).not.toContain('画布专属对话');
    expect(html).toContain('普通生成记录');
    expect(html).not.toContain('空白草稿');
    expect(html).not.toContain('尚无创作对话');
  });

  it('shows the empty state when existing records contain no Agent conversation', () => {
    state.sessions = [{ id: 'empty', title: '空白草稿', createdAt: 1, tasks: [] }];
    expect(render()).toContain('尚无创作对话');
  });
});
