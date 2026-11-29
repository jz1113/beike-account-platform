import { MODALITY_STORAGE_KEY_PREFIX, noteRemovedDefaultModels, readEffectiveModalityModels, readStoredModalityModels, type StoredModalityModelItem } from '@client/shared/models/modalityPreferences';
import { readWorkflowModelsFromStorage, repairWorkflowModelsForSettings, setStoredMultimodalModelId } from '@client/shared/models/modelPreferences';
import { repairWorkflowModelId, upsertExplicitWorkflowModel, type ExplicitWorkflowCapability } from '@shared/domain/models/workflowModels';
import {
  inferVendorFromModelId, normalizeModelVendor,
  type ModalityKind, type ModalityModelItem, type ModalityGlobalConfig, type ModalityVendorOption,
} from '../model/modalityMeta';
import { persistCustomModels } from './modelManagement';

export type {
  ModalityKind,
  ModalityModelItem,
  ModalityGlobalConfig,
  ModalityVendorOption,
};

const MODEL_STORAGE_KEYS: Partial<Record<ModalityKind, string>> = {
  image: 'ai_image_gen_model',
  video: 'ai_video_gen_model',
  voice: 'ai_voice_gen_model',
};

const WORKFLOW_CAPABILITY: Partial<Record<ModalityKind, ExplicitWorkflowCapability>> = {
  chat: 'multimodal',
  image: 'image',
  video: 'video',
};

export function storedDefaultModelId(modelId: string): string {
  const trimmed = modelId.trim();
  return trimmed ? repairWorkflowModelId(trimmed) : '';
}

export function writeModalityDefaultKey(kind: ModalityKind, modelId: string): string {
  const storedId = storedDefaultModelId(modelId);
  if (!storedId || typeof localStorage === 'undefined') return '';
  if (kind === 'chat') setStoredMultimodalModelId(storedId);
  const storageKey = MODEL_STORAGE_KEYS[kind];
  if (storageKey) localStorage.setItem(storageKey, storedId);
  return storedId;
}

export function registerWorkflowDefault(kind: ModalityKind, model: Pick<ModalityModelItem, 'modelId' | 'name' | 'channelId'>) {
  const capability = WORKFLOW_CAPABILITY[kind];
  const storedId = storedDefaultModelId(model.modelId);
  if (!capability || !storedId || typeof localStorage === 'undefined') return;
  if (localStorage.getItem('custom_models') === null) return;
  const current = readWorkflowModelsFromStorage();
  const next = upsertExplicitWorkflowModel(current, {
    id: storedId,
    name: model.name,
    capability,
    providerId: model.channelId,
  });
  if (JSON.stringify(next) === JSON.stringify(current)) return;
  persistCustomModels(repairWorkflowModelsForSettings(next));
}

export function notifyWorkflowModels(kind: ModalityKind) {
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new Event('models_updated'));
    window.dispatchEvent(new CustomEvent('modality_models_updated', { detail: { kind } }));
  }
}

export function withLinkedCustomName(current: ModalityModelItem, updates: Partial<ModalityModelItem>): Partial<ModalityModelItem> {
  if (updates.modelId === undefined || updates.modelId === current.modelId) return updates;
  if (!current.isCustom || current.namePinned || updates.name !== undefined) return updates;
  const autoNames = new Set([current.modelId, `${current.modelId} (自定义)`]);
  if (!autoNames.has(current.name.trim())) return updates;
  const nextId = updates.modelId.trim();
  if (!nextId) return updates;
  return { ...updates, name: `${nextId} (自定义)` };
}

export function modalityHasWorkflowPool(kind: ModalityKind): boolean {
  return Boolean(WORKFLOW_CAPABILITY[kind]);
}

const STORAGE_KEY_PREFIX = MODALITY_STORAGE_KEY_PREFIX;
const GLOBAL_CONFIG_KEY = 'beike_modality_global_config_v1';
const GLOBAL_CONFIG_MANUAL_OVERRIDE_KEY = 'beike_modality_global_config_manual_override_v1';

export const DEFAULT_BASE_URL_RECOMMENDATIONS = [
  'https://ai.comfly.org',
  'https://ai.comfly.chat',
  'https://shop.comfly.chat',
  'https://api.siliconflow.cn/v1',
  'https://api.openai.com/v1',
  'https://api.deepseek.com/v1',
  'https://dashscope.aliyuncs.com/compatible-mode/v1',
];

export function loadStoredModalityGlobalConfig(): ModalityGlobalConfig {
  const defaultBaseUrl = typeof window !== 'undefined' ? (localStorage.getItem('ai_custom_base_url') || 'https://ai.comfly.org') : 'https://ai.comfly.org';
  const defaultApiKey = typeof window !== 'undefined' ? (localStorage.getItem('ai_custom_api_key') || '') : '';

  const fallback: ModalityGlobalConfig = {
    baseUrl: defaultBaseUrl,
    apiKey: defaultApiKey,
    baseUrlHistory: Array.from(new Set([defaultBaseUrl, ...DEFAULT_BASE_URL_RECOMMENDATIONS])).filter(Boolean),
    apiKeyHistory: defaultApiKey ? [defaultApiKey] : [],
  };

  if (typeof window === 'undefined') return fallback;
  try {
    const raw = localStorage.getItem(GLOBAL_CONFIG_KEY);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw) as Partial<ModalityGlobalConfig> & { presets?: Array<{ baseUrl: string; apiKey: string }> };

    // 兼容历史 presets 迁移到 baseUrlHistory 与 apiKeyHistory
    const historyUrls = new Set<string>(parsed.baseUrlHistory || []);
    const historyKeys = new Set<string>(parsed.apiKeyHistory || []);
    if (parsed.presets && Array.isArray(parsed.presets)) {
      for (const p of parsed.presets) {
        if (p.baseUrl) historyUrls.add(p.baseUrl);
        if (p.apiKey) historyKeys.add(p.apiKey);
      }
    }
    for (const rec of DEFAULT_BASE_URL_RECOMMENDATIONS) {
      historyUrls.add(rec);
    }
    const currentBaseUrl = parsed.baseUrl || fallback.baseUrl;
    if (currentBaseUrl) historyUrls.add(currentBaseUrl);
    const currentApiKey = typeof parsed.apiKey === 'string' ? parsed.apiKey : fallback.apiKey;
    if (currentApiKey) historyKeys.add(currentApiKey);

    return {
      baseUrl: currentBaseUrl,
      apiKey: currentApiKey,
      baseUrlHistory: Array.from(historyUrls).filter(Boolean),
      apiKeyHistory: Array.from(historyKeys).filter(Boolean),
    };
  } catch {
    return fallback;
  }
}

export function saveStoredModalityGlobalConfig(config: ModalityGlobalConfig): void {
  if (typeof window === 'undefined') return;
  try {
    localStorage.setItem(GLOBAL_CONFIG_KEY, JSON.stringify(config));
    if (config.baseUrl) localStorage.setItem('ai_custom_base_url', config.baseUrl);
    else localStorage.removeItem('ai_custom_base_url');
    if (config.apiKey) localStorage.setItem('ai_custom_api_key', config.apiKey);
    else localStorage.removeItem('ai_custom_api_key');
  } catch {
    // 忽略存储异常
  }
}

/**
 * Global credentials predate provider propagation and have no source metadata.
 * Keep a small side marker so a user-edited global value can be distinguished
 * from that legacy inherited value during the one-time provider migration.
 */
export function markModalityGlobalConfigManualOverride(): void {
  if (typeof window === 'undefined') return;
  try { localStorage.setItem(GLOBAL_CONFIG_MANUAL_OVERRIDE_KEY, 'true'); } catch { /* Ignore storage failures. */ }
}

export function hasModalityGlobalConfigManualOverride(): boolean {
  if (typeof window === 'undefined') return false;
  try { return localStorage.getItem(GLOBAL_CONFIG_MANUAL_OVERRIDE_KEY) === 'true'; } catch { return false; }
}

function toSettingsModel(kind: ModalityKind, item: StoredModalityModelItem): ModalityModelItem {
  return normalizeModelVendor(kind, {
    ...item,
    name: item.name || item.modelId,
    modality: kind,
    vendor: item.vendor || 'custom',
  });
}

export function loadStoredModalityModels(kind: ModalityKind): ModalityModelItem[] {
  const read = readEffectiveModalityModels(kind);
  if (read.persist && typeof window !== 'undefined') {
    try {
      localStorage.setItem(`${STORAGE_KEY_PREFIX}${kind}`, JSON.stringify(read.persist.map((item) => toSettingsModel(kind, item))));
    } catch {
      // 忽略存储异常
    }
  }
  return read.models.map((item) => toSettingsModel(kind, item));
}

export function appendConfiguredModalityModel(
  previous: ModalityModelItem[],
  kind: ModalityKind,
  entry: { modelId: string; name: string; channelId: string; channelName: string },
): ModalityModelItem[] {
  const { channelId, channelName } = entry;
  const modelId = entry.modelId.trim();
  if (!modelId || previous.some(item => (item.channelId || '') === channelId && item.modelId === modelId)) return previous;

  const baseName = entry.name.trim() || modelId;
  const sharesId = previous.some(item => item.modelId === modelId);
  const name = sharesId && channelId && !baseName.endsWith(`· ${channelName}`)
    ? `${baseName} · ${channelName}`
    : baseName;
  const id = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  return [{
    id: `${kind}_manual_${id}`,
    name,
    modality: kind,
    vendor: inferVendorFromModelId(modelId, kind) || 'other',
    modelId,
    ...(channelId ? { channelId } : { useGlobalChannel: true }),
    ...(entry.name.trim() ? { namePinned: true } : {}),
    isCustom: true,
    isInfrequent: false,
  }, ...previous];
}

export function saveStoredModalityModels(kind: ModalityKind, models: ModalityModelItem[]): void {
  if (typeof window === 'undefined') return;
  try {
    noteRemovedDefaultModels(kind, readStoredModalityModels(kind), models);
    localStorage.setItem(`${STORAGE_KEY_PREFIX}${kind}`, JSON.stringify(models));
  } catch {
    // 忽略存储异常
  }
}
