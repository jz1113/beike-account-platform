import { writeLocalConfig } from '@client/shared/api/credentialClient';
import { isMetasoBase, METASO_BASE_URL, METASO_CATALOG_PATH } from '@shared/domain/media/videoChannels';
import { API_PROVIDERS_STORAGE_KEY, SAVED_PROVIDER_CREDENTIALS_KEY } from '@shared/domain/models/workflowModelStorage';
import { getModalityStorageKey, readStorageItem } from './modalityStorage';

function readJSON(key: string): unknown {
  try { return JSON.parse(readStorageItem(key) ?? 'null'); }
  catch { return null; }
}

function isOldMetasoBase(value: unknown): boolean {
  return typeof value === 'string' && /^https:\/\/api\.metaso\.cn\/?$/i.test(value.trim());
}

function objectRow(value: unknown): value is Record<string, unknown> {
  return Boolean(value && typeof value === 'object' && !Array.isArray(value));
}

/** Persist the same address that settings, model pickers and generation use. */
export function migrateLegacyMetasoProvider(): void {
  const providers = readJSON(API_PROVIDERS_STORAGE_KEY);
  if (!Array.isArray(providers)) return;
  const ids = new Set<string>();
  const changes: Record<string, string> = {};
  const next = providers.map(row => {
    if (!objectRow(row) || typeof row.id !== 'string') return row;
    const legacyBase = isOldMetasoBase(row.baseUrl);
    if (!legacyBase && (typeof row.baseUrl !== 'string' || !isMetasoBase(row.baseUrl))) return row;
    ids.add(row.id);
    const legacyCatalog = typeof row.catalogPath === 'string' && /^\/?v1\/models\/?$/.test(row.catalogPath.trim());
    return legacyBase || legacyCatalog ? {
      ...row,
      ...(legacyBase ? { baseUrl: METASO_BASE_URL } : {}),
      ...(legacyCatalog ? { catalogPath: METASO_CATALOG_PATH } : {}),
    } : row;
  });
  if (!ids.size) return;
  if (next.some((row, index) => row !== providers[index])) changes[API_PROVIDERS_STORAGE_KEY] = JSON.stringify(next);

  const snapshots = readJSON(SAVED_PROVIDER_CREDENTIALS_KEY);
  if (objectRow(snapshots)) {
    const updated = Object.entries(snapshots).map(([id, row]) => [
      id, ids.has(id) && objectRow(row) && isOldMetasoBase(row.baseUrl) ? { ...row, baseUrl: METASO_BASE_URL } : row,
    ] as const);
    if (updated.some(([id, row]) => row !== snapshots[id])) {
      changes[SAVED_PROVIDER_CREDENTIALS_KEY] = JSON.stringify(Object.fromEntries(updated));
    }
  }
  for (const key of ['custom_models', ...['chat', 'image', 'video', 'voice'].map(getModalityStorageKey)]) {
    const rows = readJSON(key);
    if (!Array.isArray(rows)) continue;
    const legacy = key === 'custom_models';
    const field = legacy ? 'customBaseUrl' : 'baseUrl';
    const updated = rows.map(row => {
      if (!objectRow(row) || !isOldMetasoBase(row[field])) return row;
      const id = legacy ? row.providerId || row.channel : row.channelId;
      return typeof id === 'string' && ids.has(id) ? { ...row, [field]: METASO_BASE_URL } : row;
    });
    if (updated.some((row, index) => row !== rows[index])) changes[key] = JSON.stringify(updated);
  }
  if (!Object.keys(changes).length) return;
  try { writeLocalConfig(changes); }
  catch { console.warn('秘塔渠道地址迁移未保存，下次加载时会重试'); }
}
