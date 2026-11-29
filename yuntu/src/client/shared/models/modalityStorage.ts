import { API_PROVIDERS_STORAGE_KEY, RETIRED_MINIMAX_PROVIDER_ID, normalizeQianwenChannelLabel } from '@shared/domain/models/workflowModelStorage';
import { parseTextProtocol, type TextProtocol } from '@shared/domain/models/deepseek';
import { browserStorage } from '@client/shared/config/runtime';
import { DEFAULT_MODALITY_MODELS, type ModalityStorageKind, type StoredModalityModelItem } from '@shared/domain/models/modalityDefaults';
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';

export const MODALITY_STORAGE_KEY_PREFIX = 'beike_modality_models_v1_';
export const DISMISSED_DEFAULTS_KEY_PREFIX = 'beike_modality_dismissed_defaults_v1_';

export function providerTextProtocol(providerType: string | undefined): TextProtocol | undefined {
  switch (providerType?.trim().toLowerCase()) {
    case 'openai':
    case 'custom':
    case 'dashscope':
    case 'template':
      return 'openai';
    case 'gemini':
      return 'gemini';
    case 'anthropic':
      return 'anthropic';
    default:
      return undefined;
  }
}

export function normalizedBaseUrl(value: string | undefined): string {
  return (value || '').trim().replace(/\/+$/, '').toLowerCase();
}

export function protocolForBaseUrl(baseUrl: string | undefined, providers: readonly { baseUrl?: string; providerType?: string; provider?: string }[]): TextProtocol | undefined {
  const normalized = normalizedBaseUrl(baseUrl);
  if (!normalized) return undefined;
  const provider = providers.find((item) => normalizedBaseUrl(item.baseUrl) === normalized);
  const configured = providerTextProtocol(provider?.providerType || provider?.provider);
  if (configured) return configured;
  try {
    const parsed = new URL(normalized);
    const host = parsed.hostname.toLowerCase();
    const path = parsed.pathname.toLowerCase();
    if (host === 'api.anthropic.com' || path.endsWith('/messages')) return 'anthropic';
    if (host === 'generativelanguage.googleapis.com' || host.endsWith('.googleapis.com') || path.includes('/generatecontent')) return 'gemini';
    if (host === 'api.openai.com'
      || host === 'api.deepseek.com'
      || host === 'api.siliconflow.cn'
      || host === 'ai.comfly.org'
      || host === 'ai.comfly.chat'
      || host === 'shop.comfly.chat'
      || host === 'dashscope.aliyuncs.com'
      || host.endsWith('.qianwenaiapi.com')
      || path.includes('/chat/completions')
      || path.includes('/compatible-mode/')) return 'openai';
  } catch {
    // Keep model-id inference for malformed or non-URL values.
  }
  return undefined;
}

export interface StoredApiProviderCredentials {
  id: string;
  name?: string;
  baseUrl?: string;
  apiKey?: string;
  /** Provider transport used when a configured model has no model-level override. */
  providerType?: string;
  /** 服务商级 OpenAI 文本接口形态覆盖（'responses' | 'chat_completions'）。 */
  apiTemplate?: string;
  /** Legacy provider field retained for settings saved before providerType was introduced. */
  provider?: string;
  enabled?: boolean;
}

export function getModalityStorageKey(kind: string): string {
  return `${MODALITY_STORAGE_KEY_PREFIX}${kind}`;
}

export function getDismissedDefaultsKey(kind: string): string {
  return `${DISMISSED_DEFAULTS_KEY_PREFIX}${kind}`;
}

const LEGACY_INVALID_PLACEHOLDERS = new Set([
  'chat_bytedance',
  'chat_xiaomi',
  'img_meta',
  'img_bytedance',
  '3d_tripo',
]);

export function isInvalidPlaceholderModalityItem(item: StoredModalityModelItem): boolean {
  if (item.isCustom) return false;
  return LEGACY_INVALID_PLACEHOLDERS.has(item.id);
}

export function readStorageItem(key: string): string | null {
  try {
    return browserStorage()?.getItem(key) ?? null;
  } catch {
    return null;
  }
}

function writeStorageItem(key: string, value: string): void {
  try {
    browserStorage()?.setItem(key, value);
  } catch {
    // 忽略存储异常
  }
}

function isStoredModalityModel(item: unknown): item is StoredModalityModelItem {
  if (!item || typeof item !== 'object') return false;
  const row = item as StoredModalityModelItem;
  if (typeof row.modelId === 'string' && isRetiredModel(row.modelId)) return false;
  if (row.modelId === 'openai/gpt-image-2' || row.channelId === 'lianchi_images'
    || row.channelId === RETIRED_MINIMAX_PROVIDER_ID || row.name === '联池image2') return false;
  return Boolean(row.id && row.modelId && !isInvalidPlaceholderModalityItem(row)
    && (row.textProtocol === undefined || parseTextProtocol(row.textProtocol)));
}

export function readStoredModalityModels(kind: ModalityStorageKind): StoredModalityModelItem[] {
  return readEffectiveModalityModels(kind).models;
}

export interface EffectiveModalityModels {
  /** 存储键已存在。缺失时前台继续使用 custom_models。 */
  configured: boolean;
  /** 设置页和已同步前台应展示的列表。不再自动注入无渠道归属的内置默认模型。 */
  models: StoredModalityModelItem[];
  /** 洗掉占位项后需要写回的列表。null 表示不必改存储。 */
  persist: StoredModalityModelItem[] | null;
}

function defaultModalityModels(kind: ModalityStorageKind): StoredModalityModelItem[] {
  return (DEFAULT_MODALITY_MODELS[kind] || []).filter((item) => !isInvalidPlaceholderModalityItem(item));
}

function defaultModelIdSet(kind: ModalityStorageKind): Set<string> {
  return new Set(defaultModalityModels(kind).map((item) => item.id));
}

/** 用户主动解除过的官方种子。非空列表补默认项时跳过这些 id。 */
export function readDismissedDefaultIds(kind: ModalityStorageKind): string[] {
  try {
    const raw = readStorageItem(getDismissedDefaultsKey(kind));
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const allowed = defaultModelIdSet(kind);
    return parsed.filter((id): id is string => typeof id === 'string' && allowed.has(id));
  } catch {
    return [];
  }
}

export function dismissDefaultModelIds(kind: ModalityStorageKind, ids: readonly string[]): void {
  const allowed = defaultModelIdSet(kind);
  const next = new Set(readDismissedDefaultIds(kind));
  let changed = false;
  for (const id of ids) {
    if (!allowed.has(id) || next.has(id)) continue;
    next.add(id);
    changed = true;
  }
  if (!changed) return;
  writeStorageItem(getDismissedDefaultsKey(kind), JSON.stringify([...next]));
}

/** 对比保存前后的原始列表，把消失的官方种子记为已解除。自定义模型不记。 */
export function noteRemovedDefaultModels(
  kind: ModalityStorageKind,
  previous: readonly { id: string }[],
  next: readonly { id: string }[],
): void {
  const nextIds = new Set(next.map((item) => item.id));
  dismissDefaultModelIds(kind, previous.map((item) => item.id).filter((id) => !nextIds.has(id)));
}

/** 键不存在表示尚未配置模型。仅读取已保存的模型记录。 */
export function readEffectiveModalityModels(kind: ModalityStorageKind): EffectiveModalityModels {
  const raw = readStorageItem(getModalityStorageKey(kind));
  if (raw === null) return { configured: false, models: [], persist: null };
  try {
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return { configured: true, models: [], persist: null };
    const cleaned = parsed.filter(isStoredModalityModel).map(row => {
      if (!row.channelId || typeof row.name !== 'string') return row;
      const name = normalizeQianwenChannelLabel(row.name);
      return name === row.name ? row : { ...row, name };
    });
    const dropped = parsed.length - cleaned.length;
    return {
      configured: true,
      models: cleaned,
      persist: dropped > 0 ? cleaned : null,
    };
  } catch {
    return { configured: true, models: [], persist: null };
  }
}

export interface StoredModalityGlobalConfig {
  baseUrl: string;
  apiKey: string;
}

export function readStoredModalityGlobalConfig(): StoredModalityGlobalConfig {
  let baseUrl = 'https://ai.comfly.org';
  let apiKey = '';
  try {
    const storage = browserStorage();
    const raw = storage ? storage.getItem('beike_modality_global_config_v1') : null;
    if (raw) {
      const parsed = JSON.parse(raw);
      if (parsed.baseUrl) baseUrl = parsed.baseUrl;
      if (parsed.apiKey) apiKey = parsed.apiKey;
    } else if (storage) {
      baseUrl = storage.getItem('ai_custom_base_url') || baseUrl;
      apiKey = storage.getItem('ai_custom_api_key') || apiKey;
    }
  } catch {
    // ignore
  }
  return { baseUrl, apiKey };
}

export function readStoredApiProviders(): StoredApiProviderCredentials[] {
  try {
    const raw = readStorageItem(API_PROVIDERS_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is StoredApiProviderCredentials => (
      Boolean(item && typeof item === 'object' && typeof item.id === 'string' && item.id.trim() && item.id !== RETIRED_MINIMAX_PROVIDER_ID)
    )).map(item => typeof item.name === 'string' ? { ...item, name: normalizeQianwenChannelLabel(item.name) } : item);
  } catch {
    return [];
  }
}
