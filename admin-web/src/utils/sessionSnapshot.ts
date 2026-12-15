import { resolveTabUserKey } from './workspaceTabStorage';

export const UNIFIED_SESSION_CACHE_KEY = 'beike_agi_session_cache_v1';

/** 仅发布本次服务端已确认且允许进入创作空间的账号，避免给未开制作项目或上一账号预绘创作骨架。 */
export function saveManageUserSnapshot(user: API.CurrentUser): void {
  try {
    if ((user as API.CurrentUser & { yuntuEnabled?: boolean })?.yuntuEnabled === false) {
      window.sessionStorage.removeItem(UNIFIED_SESSION_CACHE_KEY);
      return;
    }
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
