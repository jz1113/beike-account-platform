import { type AuthSessionPayload, resolveSessionUserKey } from './authClient';

/** 首帧壳层只需账号标识来判断该账号是否有标签，无需缓存权限、配额或资料。 */
export function saveCreatorSessionSnapshot(payload: AuthSessionPayload): void {
  if (typeof window === 'undefined') return;
  const key = 'beike_agi_session_cache_v1';
  try {
    const canUseCreator =
      payload.authenticated &&
      !payload.yuntuDisabled &&
      payload.user?.yuntuEnabled !== false;
    const userKey = canUseCreator ? resolveSessionUserKey(payload.user) : '';
    if (userKey) {
      window.sessionStorage.setItem(key, JSON.stringify({ ts: Date.now(), userKey }));
    } else {
      window.sessionStorage.removeItem(key);
    }
  } catch {
    // 存储受限时仍使用本页已确认的服务端会话。
  }
}
