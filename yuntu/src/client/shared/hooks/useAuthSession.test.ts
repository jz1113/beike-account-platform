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
vi.mock('@client/shared/models/platformCatalog', () => ({ setPlatformRelayCatalog: vi.fn() }));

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
