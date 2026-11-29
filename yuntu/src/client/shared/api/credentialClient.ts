/** Save one related group, restoring its previous values if any write fails. */
export function writeLocalConfig(values: Readonly<Record<string, string | null>>): void {
  const previous = new Map<string, string | null>();
  const written: string[] = [];
  try {
    for (const key of Object.keys(values)) previous.set(key, localStorage.getItem(key));
    for (const [key, value] of Object.entries(values)) {
      written.push(key);
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    }
  } catch {
    let restored = true;
    for (const key of written.reverse()) {
      try {
        const value = previous.get(key);
        if (value === null || value === undefined) localStorage.removeItem(key);
        else localStorage.setItem(key, value);
      } catch { restored = false; }
    }
    throw new Error(restored
      ? '本地配置保存失败，请检查存储权限或可用空间后重试'
      : '本地配置保存失败，部分更改未能还原，请恢复存储权限后重新保存');
  }
}

export type CredentialKey =
  | 'ai_api_key'
  | 'deepseek_api_key'
  | 'openai_api_key'
  | 'image_api_key'
  | 'wanbang_api_key'
  | 'wanbang_api_secret'
  | 'storage_secret_access_key'
  | 'gateway_system_token';

const LEGACY_LOCAL_KEYS: Record<CredentialKey, string> = {
  ai_api_key: 'ai_api_key',
  deepseek_api_key: 'deepseek_api_key',
  openai_api_key: 'openai_api_key',
  image_api_key: 'image_api_key',
  wanbang_api_key: 'wanbang_api_key',
  wanbang_api_secret: 'wanbang_api_secret',
  storage_secret_access_key: 'storage_secret_access_key',
  gateway_system_token: 'gateway_system_token',
};

const credentialMemoryCache = new Map<CredentialKey, string>();

/** 供测试或特殊场景重置内存缓存 */
export function clearCredentialMemoryCache(): void {
  credentialMemoryCache.clear();
}

function readLocal(key: CredentialKey): string {
  try {
    return localStorage.getItem(LEGACY_LOCAL_KEYS[key]) || '';
  } catch {
    throw new Error('本地凭据读取失败，请检查存储权限后重试');
  }
}

export async function credentialSetBatch(
  entries: ReadonlyArray<readonly [CredentialKey, string]>,
  metadata: Readonly<Record<string, string | null>> = {},
): Promise<void> {
  const normalized = entries.map(([key, value]) => [key, value.trim()] as const);
  const values: Record<string, string | null> = { ...metadata };
  for (const [key, value] of normalized) values[LEGACY_LOCAL_KEYS[key]] = value || null;
  try { writeLocalConfig(values); }
  catch (error) {
    for (const [key] of normalized) credentialMemoryCache.delete(key);
    throw error;
  }
  for (const [key, value] of normalized) credentialMemoryCache.set(key, value);
}

export async function credentialGet(key: CredentialKey, refresh = false): Promise<string> {
  if (!refresh && credentialMemoryCache.has(key)) {
    return credentialMemoryCache.get(key) || '';
  }

  // The browser store is synchronous; failed reads must not leave a permanent request cache.
  const finalVal = readLocal(key);
  credentialMemoryCache.set(key, finalVal);
  return finalVal;
}
