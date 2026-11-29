import { resolveTabUserKey } from './workspaceTabStorage';

export const UNIFIED_SESSION_CACHE_KEY = 'beike_agi_session_cache_v1';

/** 仅发布本次服务端已确认的账号，避免给创作端续期上一账号的旧会话。 */
export function saveManageUserSnapshot(user: API.CurrentUser): void {
  try {
    window.sessionStorage.setItem(
      UNIFIED_SESSION_CACHE_KEY,
      JSON.stringify({ ts: Date.now(), userKey: resolveTabUserKey(user) }),
    );
  } catch {
    /* 浏览器存储不可用时仍可使用服务端会话。 */
  }
}

export function clearUnifiedSessionSnapshot(): void {
  try {
    window.sessionStorage.removeItem(UNIFIED_SESSION_CACHE_KEY);
  } catch {
    /* 忽略受限存储。 */
  }
}
