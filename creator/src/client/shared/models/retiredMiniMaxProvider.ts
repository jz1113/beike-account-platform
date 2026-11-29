import { writeLocalConfig } from '@client/shared/api/credentialClient';
import { API_PROVIDERS_STORAGE_KEY, RETIRED_MINIMAX_PROVIDER_ID, SAVED_PROVIDER_CREDENTIALS_KEY } from '@shared/domain/models/workflowModelStorage';
import { getModalityStorageKey } from './modalityStorage';

function readSavedJSON(key: string): unknown {
  try {
    return JSON.parse(localStorage.getItem(key) ?? 'null');
  } catch {
    return null;
  }
}

/** Remove the former built-in slot and only the settings that reference its ID. */
export function removeRetiredMiniMaxProvider(): void {
  const changes: Record<string, string | null> = {};
  function removeRows(key: string, matches: (row: Record<string, unknown>) => boolean) {
    const rows = readSavedJSON(key);
    if (!Array.isArray(rows)) return;
    const remaining = rows.filter(row => !row || typeof row !== 'object' || !matches(row));
    if (remaining.length !== rows.length) changes[key] = JSON.stringify(remaining);
  }

  removeRows(API_PROVIDERS_STORAGE_KEY, row => row.id === RETIRED_MINIMAX_PROVIDER_ID);
  removeRows('custom_models', row => row.providerId === RETIRED_MINIMAX_PROVIDER_ID || row.channel === RETIRED_MINIMAX_PROVIDER_ID);
  for (const kind of ['chat', 'image', 'video', 'voice']) {
    removeRows(getModalityStorageKey(kind), row => row.channelId === RETIRED_MINIMAX_PROVIDER_ID);
  }
  const snapshots = readSavedJSON(SAVED_PROVIDER_CREDENTIALS_KEY);
  if (snapshots && typeof snapshots === 'object' && Object.hasOwn(snapshots, RETIRED_MINIMAX_PROVIDER_ID)) {
    const retained = { ...snapshots } as Record<string, unknown>;
    delete retained[RETIRED_MINIMAX_PROVIDER_ID];
    changes[SAVED_PROVIDER_CREDENTIALS_KEY] = JSON.stringify(retained);
  }
  if (!Object.keys(changes).length) return;
  try {
    writeLocalConfig(changes);
  } catch {
    console.warn('移除旧版 MiniMax 渠道设置失败，下次加载时会重试');
  }
}
