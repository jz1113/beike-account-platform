import { writeLocalConfig } from '@client/shared/api/credentialClient';
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';
import { getModalityStorageKey, readStorageItem } from './modalityStorage';

/** Purge retired bindings and preferences before the workspace loads its models. */
export function removeRetiredModelBindings(): void {
  const changes: Record<string, string | null> = {};
  const retiredRoutes = new Set<string>();

  for (const [key, modelField] of [
    [getModalityStorageKey('chat'), 'modelId'], [getModalityStorageKey('image'), 'modelId'],
    [getModalityStorageKey('video'), 'modelId'], ['custom_models', 'id'],
  ] as const) {
    try {
      const rows: unknown = JSON.parse(readStorageItem(key) ?? 'null');
      if (!Array.isArray(rows)) continue;
      const remaining = rows.filter((row: unknown) => {
        if (!row || typeof row !== 'object') return true;
        const record = row as Record<string, unknown>;
        const model = record[modelField];
        if (typeof model !== 'string' || !isRetiredModel(model)) return true;
        for (const route of [record.id, record.routeId]) {
          if (typeof route === 'string') retiredRoutes.add(route);
        }
        return false;
      });
      if (remaining.length !== rows.length) changes[key] = JSON.stringify(remaining);
    } catch {
      // Preserve malformed legacy data for the existing recovery flow.
    }
  }

  for (const key of ['ai_multimodal_model', 'ai_vision_model', 'ai_assistant_model', 'beike_assistant_selected_model', 'ai_image_gen_model', 'ai_video_gen_model']) {
    const value = readStorageItem(key);
    if (value && (retiredRoutes.has(value) || isRetiredModel(value))) changes[key] = null;
  }
  if (!Object.keys(changes).length) return;
  try {
    writeLocalConfig(changes);
  } catch {
    console.warn('移除已下线模型的绑定失败，下次加载时会重试');
  }
}
