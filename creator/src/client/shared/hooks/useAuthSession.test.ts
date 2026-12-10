import { afterEach, expect, it, vi } from 'vitest';
import { fetchAuthMe, type AuthSessionPayload } from '@client/shared/api/authClient';
import { getSignedInWorkspace, subscribeSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { refreshAuthSession, setAuthSessionState, signOutAuthSession } from './useAuthSession';

vi.mock('@client/shared/api/authClient', async original => ({
  ...await original<typeof import('@client/shared/api/authClient')>(),
  fetchAuthMe: vi.fn(),
  fetchRelayCatalog: vi.fn().mockResolvedValue({ items: [] }),
  logoutUser: vi.fn().mockResolvedValue(undefined),
}));
vi.mock('@client/shared/api/gatewayClient', () => ({ syncPlatformRelaySession: vi.fn() }));
vi.mock('@client/shared/models/platformCatalog', () => ({
  setPlatformRelayCatalog: vi.fn(),
  setPlatformEnterpriseMode: vi.fn(() => false),
}));

const loggedOut = { authenticated: false, user: null, quota: null };
const session = (id: string): AuthSessionPayload => ({
  authenticated: true, user: { workspaceId: id } as AuthSessionPayload['user'], quota: null,
});
afterEach(() => setAuthSessionState(loggedOut));

it('an old account refresh cannot restore its workspace after logout and signing in elsewhere', async () => {
  setAuthSessionState(session('first'));
  const changed = vi.fn();
  const stop = subscribeSignedInWorkspace(changed);
  try {
    let finish!: (result: AuthSessionPayload) => void;
    vi.mocked(fetchAuthMe).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    const pending = refreshAuthSession();
    await signOutAuthSession();
    expect(getSignedInWorkspace()).toBeUndefined();
    setAuthSessionState(session('second'));
    finish(session('first'));
    expect((await pending).user?.workspaceId).toBe('second');
    expect(getSignedInWorkspace()).toBe('second');
    expect(changed.mock.calls).toEqual([['first'], [undefined]]);
  } finally {
    stop();
  }
});

it('冷启动使用当前 Cookie 查询账号，历史快照不能恢复上次的工作区或权限', async () => {
  const stale = {
    ts: Date.now(),
    manageUser: { userid: '99', role: 'admin' },
    yuntuPayload: { authenticated: true, user: { id: 'ent_u_99', role: 'admin', workspaceId: 'old' } },
  };
  vi.stubGlobal('window', {
    location: { href: 'http://localhost/home', search: '' },
    sessionStorage: { getItem: () => JSON.stringify(stale), setItem: vi.fn(), removeItem: vi.fn() },
  });
  try {
    vi.resetModules();
    const { fetchAuthMe: fetchCurrent } = await import('@client/shared/api/authClient');
    vi.mocked(fetchCurrent).mockResolvedValueOnce(session('current'));
    const { refreshAuthSession: firstRefresh } = await import('./useAuthSession');
    const resolved = await firstRefresh(false);
    expect(fetchCurrent).toHaveBeenCalled();
    expect(resolved.user?.workspaceId).toBe('current');
    expect(resolved.user?.role).toBeUndefined();
  } finally {
    vi.unstubAllGlobals();
  }
});

it('does not reuse a stale pre-login inFlightFetch after setAuthSessionState updates the session', async () => {
  let resolveColdStart!: (result: AuthSessionPayload) => void;
  let resolvePostLogin!: (result: AuthSessionPayload) => void;
  vi.mocked(fetchAuthMe)
    .mockImplementationOnce(() => new Promise(resolve => { resolveColdStart = resolve; }))
    .mockImplementationOnce(() => new Promise(resolve => { resolvePostLogin = resolve; }));

  const coldStart = refreshAuthSession(true);
  setAuthSessionState(session('logged-in-user'));

  const postLogin = refreshAuthSession(true);
  expect(postLogin).not.toBe(coldStart);

  resolveColdStart(loggedOut);
  await coldStart;
  expect(getSignedInWorkspace()).toBe('logged-in-user');

  resolvePostLogin(session('refreshed-user'));
  const latest = await postLogin;
  expect(latest.user?.workspaceId).toBe('refreshed-user');
  expect(getSignedInWorkspace()).toBe('refreshed-user');
});
