import { falRelayBase, isFalDirectBase, isSandAIBase } from '@shared/domain/media/videoChannels';
import {
  CUSTOM_PICKER_CHANNEL,
  PLATFORM_PICKER_CHANNEL,
  type CustomPickerChannel,
  type PlatformPickerChannel,
} from '@shared/domain/models/platformRelayCatalog';
import { readStoredApiProviders } from "./modalityStorage";
import type { StoredApiProviderCredentials } from "./modalityStorage";

export const MEDIA_PICKER_CHANNELS = ['API', 'Fal', '官渠'] as const;
export type MediaPickerChannel = (typeof MEDIA_PICKER_CHANNELS)[number];

export const CHAT_PICKER_CHANNELS = ['API', 'Fal', '官渠'] as const;
export type ChatPickerChannel = (typeof CHAT_PICKER_CHANNELS)[number];

export const PICKER_SOURCE_CHANNELS = [PLATFORM_PICKER_CHANNEL, CUSTOM_PICKER_CHANNEL] as const;

export type PickerChannelName = PlatformPickerChannel | CustomPickerChannel;

export type PickerChannelModality = 'chat' | 'image' | 'video' | 'audio';

export function pickerChannelsForModality(): readonly PickerChannelName[] {
  return PICKER_SOURCE_CHANNELS;
}

export function extractNormalizedHost(urlOrHost?: string): string {
  const raw = (urlOrHost || '').trim();
  if (!raw) return '';
  try {
    return new URL(/^https?:\/\//i.test(raw) ? raw : `https://${raw}`).hostname.toLowerCase();
  } catch {
    return raw.toLowerCase().replace(/^https?:\/\//, '').split(/[/?#:]/)[0] || '';
  }
}

export function isOfficialOpenAIHost(urlOrHost?: string): boolean {
  return extractNormalizedHost(urlOrHost).replace(/\.$/, '') === 'api.openai.com';
}

const OFFICIAL_EXACT_HOSTS = new Set([
  'api.openai.com',
  'api.anthropic.com',
  'generativelanguage.googleapis.com',
  'api.x.ai',
  'api.deepseek.com',
  'api.moonshot.cn',
  'api.moonshot.ai',
  'open.bigmodel.cn',
  'api.xiaomimimo.com',
  'api.vidu.cn',
  'api.vidu.com',
  'api.minimax.cn',
  'api.minimax.io',
  'api.minimaxi.com',
  'dashscope.aliyuncs.com',
  'dashscope-intl.aliyuncs.com',
  'maas.qianwenaiapi.com',
  'api.elevenlabs.io',
]);

export function isOfficialProviderHost(urlOrHost?: string): boolean {
  const host = extractNormalizedHost(urlOrHost);
  if (!host) return false;
  if (OFFICIAL_EXACT_HOSTS.has(host) || isSandAIBase(`https://${host}`)) return true;
  return host.endsWith('.googleapis.com') || host.endsWith('.volces.com') || host.endsWith('.klingai.com');
}

function isOfficialChannelId(channelId?: string): boolean {
  const id = (channelId || '').trim().toLowerCase();
  return id === 'openai_official' || id === 'deepseek_official' || id === 'official';
}

/** 读取服务商配置上的显式 apiTemplate（'responses' | 'chat_completions'）。 */
export function getProviderApiTemplate(channelId?: string, baseUrl?: string): 'responses' | 'chat_completions' | undefined {
  const providers = readStoredApiProviders();
  if (!providers.length) return undefined;
  const targetChannel = (channelId || '').trim();
  const targetHost = extractNormalizedHost(baseUrl);
  const byId = targetChannel ? providers.find((p) => p.id === targetChannel) : undefined;
  const matched = byId || (targetHost ? providers.find((p) => extractNormalizedHost(p.baseUrl) === targetHost) : undefined);
  const tpl = matched?.apiTemplate?.trim();
  if (tpl === 'responses' || tpl === 'chat_completions') return tpl;
  return undefined;
}

const OFFICIAL_PROVIDER_NAME_RE = /^(openai|anthropic|google|gemini|deepseek|xai|zhipu|moonshot|qwen|aliyun|kling|volc|doubao|minimax|vidu|suno|elevenlabs|bytedance|seedance|wan)\s*(?:官方|official)$/i;

function isOfficialProviderName(name?: string, modelId?: string): boolean {
  const trimmed = (name || '').trim();
  if (!trimmed) return false;
  if (modelId && /fal/i.test(modelId)) return false;
  return OFFICIAL_PROVIDER_NAME_RE.test(trimmed);
}

/** 生图/生视频/音频渠道分组：Fal 直连或中转归入 Fal，官方直连域名归入 官渠，其余聚合中转与三方网关统一归入 API。 */
export function classifyMediaPickerChannel(input: {
  baseUrl?: string;
  defaultBaseUrl?: string;
  protocol?: string;
  channelId?: string;
  modelId?: string;
  providerName?: string;
}): MediaPickerChannel {
  const effectiveBase = (input.baseUrl || input.defaultBaseUrl || '').trim();
  if (
    isFalDirectBase(effectiveBase)
    || falRelayBase(effectiveBase, input.protocol === 'fal')
    || (input.protocol === 'fal' && !isOfficialProviderHost(effectiveBase))
  ) {
    return 'Fal';
  }
  if (
    isOfficialProviderHost(effectiveBase)
    || isOfficialChannelId(input.channelId)
    || isOfficialProviderName(input.providerName, input.modelId)
  ) {
    return '官渠';
  }
  return 'API';
}

/** 对话与文本模型渠道分组：官方直连与官方渠道归入 官渠，Comfly、OpenRouter 与各类三方网关统一归入 API。 */
export function classifyChatPickerChannel(input: {
  baseUrl?: string;
  defaultBaseUrl?: string;
  channelId?: string;
  provider?: string;
}): ChatPickerChannel {
  const resolvedBase = (input.baseUrl || '').trim();
  const effectiveBase = resolvedBase || (input.defaultBaseUrl || '').trim();
  const channelId = (input.channelId || '').trim();
  const provider = (input.provider || '').trim();
  if (isFalDirectBase(effectiveBase)) return 'Fal';
  if (isOfficialProviderHost(effectiveBase)) return '官渠';
  if (!resolvedBase && (isOfficialChannelId(channelId) || isOfficialProviderName(provider))) {
    return '官渠';
  }
  return 'API';
}

/** 判定已启用服务商在指定模态选择器下归属的一级渠道，不适用时返回 null。 */
export function classifyStoredProviderChannel(
  provider: StoredApiProviderCredentials,
  modalityKind: PickerChannelModality,
): MediaPickerChannel | ChatPickerChannel | null {
  if (provider.enabled === false) return null;
  const baseUrl = (provider.baseUrl || '').trim();
  if (!baseUrl) return null;
  const protocol = (provider.providerType || provider.provider || '').trim().toLowerCase();
  if (modalityKind !== 'video' && (protocol === 'sandai' || isSandAIBase(baseUrl))) return null;
  if (modalityKind === 'video' && isOfficialOpenAIHost(baseUrl)) return null;
  if (modalityKind === 'chat') {
    if (falRelayBase(baseUrl, protocol === 'fal') && !isFalDirectBase(baseUrl)) return null;
    return classifyChatPickerChannel({
      baseUrl,
      channelId: provider.id,
      provider: provider.name,
    });
  }
  return classifyMediaPickerChannel({
    baseUrl,
    protocol,
    channelId: provider.id,
    providerName: provider.name,
  });
}
