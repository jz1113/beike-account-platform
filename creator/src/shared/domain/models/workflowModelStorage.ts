import { parseTextProtocol, type TextProtocol } from './deepseek';

export type WorkflowCapability = {
  textProtocol?: TextProtocol;
  apiTemplate?: string;
  customBaseUrl?: string;
  customApiKey?: string;
  id: string;
  /** Upstream model ID stays bare; routeId distinguishes equal IDs on separate gateways. */
  routeId?: string;
  enabled?: boolean;
  channel?: 'comfly' | 'openai' | 'deepseek' | (string & {});
  /** 服务商配置中的 ApiProvider.id，用于按渠道取地址和 Key。 */
  providerId?: string;
  name?: string;
  shortName?: string;
  provider?: string;
  badge?: string;
  desc?: string;
  description?: string;
  isMultimodal?: boolean;
  isImage?: boolean;
  isVideo?: boolean;
  isVision?: boolean;
  isAudio?: boolean;
  isAssistant?: boolean;
  isDistill?: boolean;
  isThinking?: boolean;
  isCustom?: boolean;
};

const stringFields = ['customBaseUrl', 'customApiKey', 'apiTemplate', 'routeId', 'name', 'shortName', 'provider', 'providerId', 'badge', 'desc', 'description'] as const;
const booleanFields = ['enabled', 'isMultimodal', 'isImage', 'isVideo', 'isVision', 'isAudio', 'isAssistant', 'isDistill', 'isThinking', 'isCustom'] as const;

/** Storage is untrusted input; reject malformed rows before any capability or route lookup. */
export function parseWorkflowModelList(value: unknown): WorkflowCapability[] {
  if (!Array.isArray(value)) return [];
  const models: WorkflowCapability[] = [];
  for (const row of value) {
    if (!row || typeof row !== 'object' || Array.isArray(row)) continue;
    const item = row as Record<string, unknown>;
    if (typeof item.id !== 'string' || !item.id.trim()) continue;
    if (item.id.trim() === 'openai/gpt-image-2' || item.channel === 'lianchi' || item.name === '联池image2'
      || item.providerId === RETIRED_MINIMAX_PROVIDER_ID || item.channel === RETIRED_MINIMAX_PROVIDER_ID) continue;
    if (stringFields.some(key => item[key] !== undefined && typeof item[key] !== 'string')) continue;
    if (booleanFields.some(key => item[key] !== undefined && typeof item[key] !== 'boolean')) continue;
    if (item.channel !== undefined && (typeof item.channel !== 'string' || !item.channel.trim())) continue;
    if (item.textProtocol !== undefined && !parseTextProtocol(item.textProtocol)) continue;
    const model: WorkflowCapability = { id: item.id.trim(), ...(parseTextProtocol(item.textProtocol) ? { textProtocol: parseTextProtocol(item.textProtocol) } : {}) };
    for (const key of stringFields) if (typeof item[key] === 'string') model[key] = item[key] as string;
    for (const key of booleanFields) if (typeof item[key] === 'boolean') model[key] = item[key] as boolean;
    if (item.channel) model.channel = item.channel as WorkflowCapability['channel'];
    models.push(model);
  }
  return models;
}

export function isValidWorkflowModelList(value: unknown): value is WorkflowCapability[] {
  return Array.isArray(value) && parseWorkflowModelList(value).length === value.length;
}

export const API_PROVIDERS_STORAGE_KEY = 'beike_api_providers_v2';
export const API_REMOVED_PROVIDERS_KEY = 'beike_api_removed_providers_v2';
export const SAVED_PROVIDER_CREDENTIALS_KEY = 'beike_api_provider_saved_credentials_v1';
export const RETIRED_MINIMAX_PROVIDER_ID = 'minimax_official';
export const QIANWEN_CREATION_NAME = '千问创作';

/** 兼容已保存的服务商名称和自动附在模型名后的渠道后缀。 */
export function normalizeQianwenChannelLabel(name: string): string {
  return name.replace(/(^| · )\s*千问\s*AI\s*平台\s*$/i, `$1${QIANWEN_CREATION_NAME}`);
}
