export const UNIFIED_TABS_PREFIX = 'beike_unified_tabs_v1_';
const LEGACY_TABS_PREFIX = 'beike_chrome_tabs_';
export const CLEAR_TABS_EVENT = 'beike:workspace-tabs-clear';

export function clearWorkspaceTabsStorage(): void {
  if (typeof window === 'undefined') return;
  for (const name of ['sessionStorage', 'localStorage'] as const) {
    try {
      const store = window[name];
      const keys: string[] = [];
      for (let i = 0; i < store.length; i += 1) {
        const key = store.key(i);
        if (
          key?.startsWith(UNIFIED_TABS_PREFIX) ||
          key?.startsWith(LEGACY_TABS_PREFIX)
        ) {
          keys.push(key);
        }
      }
      for (const key of keys) {
        store.removeItem(key);
      }
    } catch {
      // 忽略隐私模式异常
    }
  }
  window.dispatchEvent(new Event(CLEAR_TABS_EVENT));
}

export function writeWorkspaceTabs(
  storageKey: string,
  tabs: readonly unknown[],
): void {
  if (!storageKey) return;
  try {
    window.sessionStorage.setItem(storageKey, JSON.stringify(tabs));
  } catch {
    /* 忽略受限存储。 */
  }
}

/**
 * 统一标签页缓存的用户 key 提取（与创作端 CreatorWorkspaceTabs.resolveTabUserKey 保持同一优先级）：
 * aigcUserId(>0) → userid → id，并剥离企业前缀 ent_ / ent_u_，保证同一账号跨端共享标签页缓存。
 */
export function resolveTabUserKey(
  user:
    | {
        aigcUserId?: number | string | null;
        userid?: number | string | null;
        id?: number | string | null;
      }
    | null
    | undefined,
): string {
  if (!user) return '';
  const aigcUserId = Number(user.aigcUserId);
  if (Number.isFinite(aigcUserId) && aigcUserId > 0) return String(aigcUserId);
  const raw = String(user.userid ?? user.id ?? '').trim();
  return raw.replace(/^ent_(?:u_)?/, '');
}
