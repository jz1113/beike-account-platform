import { afterEach, describe, expect, it, vi } from 'vitest';
import { type AuthSessionPayload, resolveSessionUserKey } from './authClient';
import { saveCreatorSessionSnapshot } from './sessionSnapshot';

describe('创作与管理共用的首帧提示', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('两端企业编号、历史前缀和独立公众账号均归属正确的标签空间', () => {
    expect(resolveSessionUserKey({ id: 'ent_u_15' })).toBe('15');
    expect(resolveSessionUserKey({ userid: 'ent_15' })).toBe('15');
    expect(resolveSessionUserKey({ id: 'ent_u_2', aigcUserId: 15 })).toBe('15');
    expect(resolveSessionUserKey({ id: 'usr_a' })).toBe('usr_a');
    expect(resolveSessionUserKey({ aigcUserId: 0 })).toBe('');
  });

  it('切换账号覆盖旧记录，只留下当前账号标识；退出或缺失身份时移除提示', () => {
    const key = 'beike_agi_session_cache_v1';
    const stored = new Map([[key, JSON.stringify({ ts: 1, manageUser: { userid: 'ent_u_88' } })]]);
    vi.stubGlobal('window', { sessionStorage: {
      setItem: (name: string, value: string) => stored.set(name, value),
      removeItem: (name: string) => stored.delete(name),
    } });
    const user = { id: 'ent_u_7', role: 'editor' } as AuthSessionPayload['user'];
    saveCreatorSessionSnapshot({ authenticated: true, user, quota: null });
    expect(JSON.parse(stored.get(key)!)).toEqual({ ts: expect.any(Number), userKey: '7' });
    saveCreatorSessionSnapshot({ authenticated: true, user: null, quota: null });
    expect(stored.has(key)).toBe(false);
    saveCreatorSessionSnapshot({ authenticated: true, user, quota: null });
    saveCreatorSessionSnapshot({ authenticated: false, user, quota: null });
    expect(stored.has(key)).toBe(false);
    saveCreatorSessionSnapshot({ authenticated: true, user: { ...user, yuntuEnabled: false }, quota: null });
    expect(stored.has(key)).toBe(false);
    saveCreatorSessionSnapshot({ authenticated: true, user, yuntuEnabled: true, quota: null });
    expect(stored.has(key)).toBe(true);
    saveCreatorSessionSnapshot({ authenticated: true, user, yuntuDisabled: true, quota: null });
    expect(stored.has(key)).toBe(false);
  });
});
