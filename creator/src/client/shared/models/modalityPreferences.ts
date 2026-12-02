import { API_PROVIDERS_STORAGE_KEY, API_REMOVED_PROVIDERS_KEY } from '@shared/domain/models/workflowModelStorage';
import { t } from '@client/shared/i18n';
import { configuredTextProtocol, resolveTextProtocol, type TextProtocol } from '@shared/domain/models/deepseek';
import { normalizeGatewayBaseUrl } from '@shared/domain/models/gatewayCreds';
import { type ModalityStorageKind, type StoredModalityModelItem } from '@shared/domain/models/modalityDefaults';
import { falRelayBase, isFalDirectBase, isFalOmniVideoModel, isFalVideoBase, isSandAIBase, SAND_AI_BASE_URL } from '@shared/domain/media/videoChannels';
import { videoModes } from '@shared/domain/media/videoCapabilities';
import { imageCapabilities, imageModelSupportsChannel } from '@shared/domain/media/imageCapabilities';
import { imageResolutionRouteBaseId } from '@shared/domain/model-registry/imageModelSpecs';
import { modelSelectionLeaf } from '@shared/domain/model-registry/modelRegistry';
import { canonicalModelId, compareModelDisplayOrder, getSelectableModel, legacyGptImageProfile } from '@shared/domain/models/modelCatalog';
import {
  CUSTOM_PICKER_CHANNEL,
  PLATFORM_PICKER_CHANNEL,
  isPlatformCloudRoute,
  stripPlatformCloudPrefix,
  toPlatformCloudRouteId,
} from '@shared/domain/models/platformRelayCatalog';
import { findPlatformCatalogItem, getPlatformCatalogItemsForModality, hasPlatformRelayCatalog, isPlatformEnterpriseMode } from '@client/shared/models/platformCatalog';
import { readStorageItem, readStoredModalityGlobalConfig, readStoredApiProviders, readEffectiveModalityModels, readStoredModalityModels, providerTextProtocol, protocolForBaseUrl } from "./modalityStorage";
import type { StoredApiProviderCredentials } from "./modalityStorage";
import { classifyMediaPickerChannel, classifyStoredProviderChannel, isOfficialOpenAIHost } from "./modalityProviderClassification";
import type { PickerChannelModality, MediaPickerChannel, ChatPickerChannel } from "./modalityProviderClassification";
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';

export { MEDIA_PICKER_CHANNELS, CHAT_PICKER_CHANNELS, PICKER_SOURCE_CHANNELS, pickerChannelsForModality, extractNormalizedHost, isOfficialOpenAIHost, isOfficialProviderHost, getProviderApiTemplate, classifyMediaPickerChannel, classifyChatPickerChannel, classifyStoredProviderChannel } from "./modalityProviderClassification";

export type { MediaPickerChannel, ChatPickerChannel, PickerChannelName, PickerChannelModality } from "./modalityProviderClassification";
export { CUSTOM_PICKER_CHANNEL };

export { MODALITY_STORAGE_KEY_PREFIX, DISMISSED_DEFAULTS_KEY_PREFIX, normalizedBaseUrl, getModalityStorageKey, getDismissedDefaultsKey, isInvalidPlaceholderModalityItem, readStoredModalityModels, readDismissedDefaultIds, dismissDefaultModelIds, noteRemovedDefaultModels, readEffectiveModalityModels, readStoredModalityGlobalConfig, readStoredApiProviders } from "./modalityStorage";

export type { StoredApiProviderCredentials, EffectiveModalityModels, StoredModalityGlobalConfig } from "./modalityStorage";

export { API_PROVIDERS_STORAGE_KEY, API_REMOVED_PROVIDERS_KEY };

export type { ModalityStorageKind, StoredModalityModelItem } from '@shared/domain/models/modalityDefaults';

export interface ModalityPickerSelection {
  /** 唯一选项。模型 ID 不重复时等于上游 modelId，重复时用条目 id。 */
  id: string;
  modelId: string;
  name: string;
  entryId: string;
  provider?: string;
  description?: string;
  badge?: string;
}

/** 全局渠道和启用的服务商才对创作界面提供线路。 */
export function selectableModalityModels(models: StoredModalityModelItem[], providers: StoredApiProviderCredentials[], options?: { kind?: ModalityStorageKind; savedRoute?: boolean }) {
  const enabled = new Set(providers.filter(provider => provider.enabled !== false).map(provider => provider.id));
  // 首次启动时，内置的 Comfly 可能尚未写进浏览器存储。
  if (!providers.some(provider => provider.id === 'comfly_gateway')) {
    try {
      const removed = JSON.parse(readStorageItem(API_REMOVED_PROVIDERS_KEY) || '[]');
      if (Array.isArray(removed) && !removed.includes('comfly_gateway')) enabled.add('comfly_gateway');
    } catch { /* 无法确认渠道状态时不加入候选。 */ }
  }
  const selectable = models.filter(item => {
    if (!options?.savedRoute && !isModelAvailableForModality(options?.kind ?? item.modality, item.modelId)) return false;
    if (item.channelId && !enabled.has(item.channelId)) return false;
    // 历史无渠道记录仅供已保存任务使用。手动添加可明确绑定全局配置。
    if (!item.channelId && !item.useGlobalChannel && !options?.savedRoute) return false;
    if (item.modality === 'video') {
      const provider = providers.find(candidate => candidate.id === item.channelId);
      const base = item.baseUrl?.trim() || provider?.baseUrl?.trim() || readStoredModalityGlobalConfig().baseUrl;
      if (!options?.savedRoute && canonicalModelId(item.modelId).toLowerCase() === 'gemini-omni-1.1-flash') {
        return isFalVideoBase(base) || Boolean(falRelayBase(base, provider?.providerType === 'fal'));
      }
      if (item.modelId === 'magi-2') return isSandAIBase(base);
      if (isOfficialOpenAIHost(base)) return false;
    }
    if (item.modality === 'chat' && item.modelId.startsWith('fal-vision-')) {
      const provider = providers.find(candidate => candidate.id === item.channelId);
      return isFalDirectBase(item.baseUrl || provider?.baseUrl);
    }
    if (item.modality === 'image') {
      const provider = providers.find(candidate => candidate.id === item.channelId);
      const base = item.baseUrl?.trim() || provider?.baseUrl?.trim() || readStoredModalityGlobalConfig().baseUrl;
      if (!imageModelSupportsChannel(item.modelId, base, provider?.providerType || provider?.provider)) return false;
    }
    if (item.modality === 'voice' || item.isCustom) return true;
    const capability = item.modality === 'chat' ? 'multimodal' : item.modality;
    if (!getSelectableModel(item.modelId, capability)) {
      const legacyImage = options?.savedRoute && capability === 'image' && legacyGptImageProfile(item.modelId);
      if (!legacyImage) return false;
    }
    if (isFalOmniVideoModel(item.modelId) || item.modelId === 'minimax-h3-max') {
      const provider = providers.find(provider => provider.id === item.channelId);
      const base = item.baseUrl || provider?.baseUrl;
      return isFalVideoBase(base) || Boolean(falRelayBase(base, provider?.providerType === 'fal'));
    }
    return true;
  });
  // Retain the stored route for existing projects and for channels that only expose a fixed size.
  return options?.savedRoute ? selectable : selectable.filter(item => {
    if (item.modality !== 'image') return true;
    const base = imageResolutionRouteBaseId(modelSelectionLeaf(item.modelId));
    if (!base) return true;
    const canonicalBase = canonicalModelId(base).toLowerCase();
    return !selectable.some(candidate => candidate.modality === 'image'
      && candidate.channelId === item.channelId && candidate.baseUrl === item.baseUrl
      && candidate.apiKey === item.apiKey && candidate.apiTemplate === item.apiTemplate
      && canonicalModelId(candidate.modelId).toLowerCase() === canonicalBase
      && imageCapabilities(candidate.modelId).resolutions.length > 1);
  });
}

export function selectableMotionControlModels(
  models: StoredModalityModelItem[],
  routeBaseUrl: (id: string) => string | undefined,
) {
  const providers = readStoredApiProviders();
  return models.filter(item => {
    const provider = providers.find(candidate => candidate.id === item.channelId);
    if (item.channelId && (!provider || provider.enabled === false)) return false;
    return videoModes(item.modelId, routeBaseUrl(item.id)).some(mode => mode.id === 'motion_control');
  });
}

/** Legacy bare IDs resolve in stored order, including disabled entries. Validate that exact entry. */
export function resolveConfiguredModalitySelection(
  kind: ModalityStorageKind,
  selection: string,
  expectedModel?: string,
  motionControlBaseUrl?: (id: string) => string | undefined,
): string | null | undefined {
  const value = selection.trim();
  if (isPlatformCloudRoute(value) || isPlatformEnterpriseMode()) {
    const platformItem = findPlatformCatalogItem(value, kind);
    if (!platformItem) {
      return isPlatformEnterpriseMode()
        ? (hasPlatformRelayCatalog() ? null : toPlatformCloudRouteId(value))
        : (hasPlatformRelayCatalog() ? null : value);
    }
    if (expectedModel && platformItem.modelId !== expectedModel) return null;
    const routeId = toPlatformCloudRouteId(platformItem.modelId);
    if (motionControlBaseUrl && !videoModes(platformItem.modelId, motionControlBaseUrl(routeId)).some(mode => mode.id === 'motion_control')) {
      return null;
    }
    return routeId;
  }
  const { configured, models } = readEffectiveModalityModels(kind);
  if (!configured) return motionControlBaseUrl ? null : undefined;
  const candidates = motionControlBaseUrl ? readStoredModalityModels(kind) : models;
  const entry = candidates.find(model => model.id === value) || (!expectedModel && candidates.find(model => model.modelId === value));
  if (!entry || (expectedModel && entry.modelId !== expectedModel)) return null;
  const available = motionControlBaseUrl
    ? selectableMotionControlModels([entry], motionControlBaseUrl)
    : selectableModalityModels([entry], readStoredApiProviders(), { savedRoute: true });
  return available.length ? entry.id : null;
}

function buildMediaChannelLabelMap(providers: readonly StoredApiProviderCredentials[]): Map<string, string> {
  const labels = new Map<string, string>();
  const used = new Set(['API']);
  for (const provider of providers) {
    const label = mediaChannelLabel(provider.name || '自定义', provider.baseUrl, provider.providerType);
    let unique = label;
    for (let suffix = 2; used.has(unique); suffix++) unique = `${label} ${suffix}`;
    used.add(unique);
    labels.set(provider.id, unique);
  }
  return labels;
}

function inheritsGlobalMediaChannel(item: StoredModalityModelItem): boolean {
  return Boolean(item.useGlobalChannel && !item.channelId && (item.modality === 'image' || item.modality === 'video'));
}

function globalMediaPickerProvider(
  kind: 'image' | 'video',
  baseUrl: string | undefined,
  providers: readonly StoredApiProviderCredentials[],
  labels: ReadonlyMap<string, string>,
): string {
  const base = normalizeGatewayBaseUrl(baseUrl);
  const channel = classifyMediaPickerChannel({ baseUrl });
  const match = base && providers.find(provider => normalizeGatewayBaseUrl(provider.baseUrl) === base
    && classifyStoredProviderChannel(provider, kind) === channel);
  return (match && labels.get(match.id)) || t('settings.modality.globalDefaultChannel');
}

/** 已配置模态的前台选项。存储键和平台目录均不存在时返回 null，调用方保留 custom_models。 */
export function modalityPickerSelections(kind: ModalityStorageKind): ModalityPickerSelection[] | null {
  const enterprise = isPlatformEnterpriseMode();
  const read = readEffectiveModalityModels(kind);
  const platformItems = getPlatformCatalogItemsForModality(kind);
  if (!enterprise && !read.configured && platformItems.length === 0) return null;
  const cloudSelections: ModalityPickerSelection[] = platformItems
    .filter(item => isModelAvailableForModality(kind, item.modelId))
    .map((item) => ({
      id: toPlatformCloudRouteId(item.modelId),
      modelId: item.modelId,
      entryId: toPlatformCloudRouteId(item.modelId),
      name: item.name || item.modelId,
      provider: PLATFORM_PICKER_CHANNEL,
      ...(item.description ? { description: item.description } : {}),
      ...(item.badge ? { badge: item.badge } : {}),
    }))
    .sort((a, b) => (kind !== 'voice' ? compareModelDisplayOrder(a.modelId, b.modelId) : 0));
  if (enterprise || !read.configured) return cloudSelections;
  const providers = readStoredApiProviders();
  const media = kind === 'image' || kind === 'video';
  const mediaChannelLabels = media ? buildMediaChannelLabelMap(providers) : new Map<string, string>();
  const counts = new Map<string, number>();
  for (const item of read.models) {
    const modelId = item.modelId.trim();
    counts.set(modelId, (counts.get(modelId) || 0) + 1);
  }
  // 保留全部条目参与上面的 ID 计数，停用其中一条线路不会改变另一条的选择 ID。
  const selectable = selectableModalityModels(read.models, providers, { kind });
  if (kind !== 'voice') selectable.sort((a, b) => compareModelDisplayOrder(a.modelId, b.modelId));
  const byokSelections = selectable.map((item) => {
    const modelId = item.modelId.trim();
    const duplicated = (counts.get(modelId) || 0) > 1;
    const configuredProvider = item.channelId ? providers.find(provider => provider.id === item.channelId) : undefined;
    const fallbackChannelName = !configuredProvider && item.channelId === 'comfly_gateway' ? 'Comfly 网关' : '';
    const channel = configuredProvider?.name || fallbackChannelName;
    let provider = channel;
    if (media) {
      provider = inheritsGlobalMediaChannel(item)
        ? globalMediaPickerProvider(kind, credentialsForModalityItem(item).baseUrl, providers, mediaChannelLabels)
        : (item.baseUrl && item.baseUrl !== configuredProvider?.baseUrl
          ? mediaChannelLabel(mediaChannelLabels.get(item.channelId || '') || fallbackChannelName || '自定义', item.baseUrl, configuredProvider?.providerType)
          : mediaChannelLabels.get(item.channelId || '') || fallbackChannelName || 'API');
    }
    const storedName = item.name?.trim() || modelId;
    const name = duplicated && channel && !storedName.includes(`· ${channel}`)
      ? `${storedName} · ${channel}`
      : storedName;
    return {
      id: duplicated ? item.id : modelId,
      modelId,
      entryId: item.id,
      name,
      ...(provider ? { provider } : {}),
    };
  });
  return [...cloudSelections, ...byokSelections];
}

export function mediaChannelLabel(name: string, base?: string, protocol?: string) {
  const falLabel = isFalDirectBase(base) ? 'Fal 直连'
    : falRelayBase(base, protocol === 'fal') ? 'Comfly · Fal' : '';
  const trimmed = name.trim();
  if (!falLabel) return trimmed || 'API';
  const lower = trimmed.toLowerCase();
  if (!trimmed || lower === 'fal' || lower === 'fal 直连' || lower === 'comfly · fal' || trimmed.startsWith(`${falLabel} · `)) {
    return falLabel;
  }
  return `${falLabel} · ${trimmed}`;
}

/** 把前台选中的条目 id 或 modelId 还原成上游模型 ID。未同步时原样返回。 */
export function upstreamModalityModelId(kind: ModalityStorageKind, selection: string): string {
  const trimmed = selection.trim();
  if (!trimmed) return '';
  if (isPlatformCloudRoute(trimmed)) {
    return findPlatformCatalogItem(trimmed, kind)?.modelId || stripPlatformCloudPrefix(trimmed);
  }
  const read = readEffectiveModalityModels(kind);
  if (!read.configured) return trimmed;
  const matched = read.models.find((item) => item.id === trimmed) || read.models.find((item) => item.modelId === trimmed);
  return matched?.modelId || trimmed;
}

const MODALITY_LOOKUP_KINDS: ModalityStorageKind[] = ['chat', 'image', 'video', 'voice'];

export function findConfiguredModalityModel(value: string): StoredModalityModelItem | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  const configured = MODALITY_LOOKUP_KINDS
    .map((kind) => readEffectiveModalityModels(kind))
    .filter((read) => read.configured);
  for (const read of configured) {
    const exact = read.models.find((item) => item.id === trimmed);
    if (exact) return exact;
  }
  for (const read of configured) {
    const byModel = read.models.find((item) => item.modelId === trimmed);
    if (byModel) return byModel;
  }
  return null;
}

export interface ModalityModelRoute {
  modelId: string;
  textProtocol?: TextProtocol;
  baseUrl: string;
  apiKey: string;
}

export interface ResolveModalityModelRouteOptions {
  /** Ignore model/channel-specific credentials and use the global default channel. */
  channel?: 'selected' | 'default';
}

interface LegacyWorkflowModelRoute {
  id: string;
  routeId?: string;
  customBaseUrl?: string;
  customApiKey?: string;
  providerId?: string;
  channel?: string;
  textProtocol?: unknown;
  apiTemplate?: string;
}

function findLegacyWorkflowModel(value: string): LegacyWorkflowModelRoute | null {
  if (!value) return null;
  try {
    const raw = readStorageItem('custom_models');
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return null;
    const found = parsed.find((item): item is LegacyWorkflowModelRoute => (
      Boolean(item && typeof item === 'object' && typeof item.id === 'string'
        && (item.id === value || item.routeId === value))
    ));
    return found || null;
  } catch {
    return null;
  }
}

function providerCredentials(channelId: string | undefined): { baseUrl: string; apiKey: string; providerType?: string; enabled?: boolean } | null {
  if (!channelId) return null;
  const provider = readStoredApiProviders().find((item) => item.id === channelId);
  if (!provider) return null;
  return {
    baseUrl: provider.baseUrl?.trim() || '',
    apiKey: provider.apiKey?.trim() || '',
    providerType: provider.providerType || provider.provider,
    enabled: provider.enabled,
  };
}

export function credentialsForModalityItem(item: StoredModalityModelItem): { baseUrl?: string; apiKey?: string } {
  const ownUrl = item.baseUrl?.trim();
  const ownKey = item.apiKey?.trim();
  if (inheritsGlobalMediaChannel(item)) {
    const global = readStoredModalityGlobalConfig();
    const useGlobalKey = !ownUrl || normalizeGatewayBaseUrl(ownUrl) === normalizeGatewayBaseUrl(global.baseUrl);
    return { baseUrl: ownUrl || global.baseUrl.trim(), apiKey: ownKey || (useGlobalKey ? global.apiKey.trim() : undefined) };
  }
  const channel = providerCredentials(item.channelId);
  if (item.modality === 'video' && channel?.providerType === 'fal') {
    const relay = falRelayBase(ownUrl || channel.baseUrl, true);
    if (relay) return { baseUrl: relay, apiKey: ownKey || (relay === falRelayBase(channel.baseUrl, true) ? channel.apiKey : undefined) };
  }
  if (ownUrl || ownKey) return { baseUrl: ownUrl || undefined, apiKey: ownKey || undefined };
  if (!channel?.baseUrl && !channel?.apiKey) return {};
  return { baseUrl: channel?.baseUrl || undefined, apiKey: channel?.apiKey || undefined };
}

/**
 * 模型专属地址和 Key 优先，其次是来源渠道，最后回退到全局配置。
 * value 可以是条目 id 或 modelId。传入 channel=default 时保留模型 ID，
 * 但强制使用全局默认渠道的地址、Key 和协议。
 */
export function resolveModalityModelRoute(
  kind: ModalityStorageKind,
  value?: string,
  options?: ResolveModalityModelRouteOptions,
): ModalityModelRoute {
  const trimmed = value?.trim() || '';
  if (isPlatformCloudRoute(trimmed)) {
    const cleanId = findPlatformCatalogItem(trimmed, kind)?.modelId || stripPlatformCloudPrefix(trimmed);
    return {
      modelId: cleanId,
      ...(kind === 'chat' ? { textProtocol: resolveTextProtocol(cleanId) } : {}),
      baseUrl: '',
      apiKey: '',
    };
  }
  const read = readEffectiveModalityModels(kind);
  const models = read.configured ? read.models : readStoredModalityModels(kind);
  const globalConfig = readStoredModalityGlobalConfig();
  const useDefaultChannel = options?.channel === 'default';
  const defaultModels = trimmed ? models : selectableModalityModels(models, readStoredApiProviders(), { kind });
  const matched = trimmed
    ? models.find((item) => item.id === trimmed) || models.find((item) => item.modelId === trimmed)
    : defaultModels.find((item) => item.isDefault) || defaultModels[0];
  const legacy = kind === 'chat' && !matched?.useGlobalChannel ? findLegacyWorkflowModel(trimmed) : null;
  const legacyChannelId = legacy?.providerId || (legacy?.channel && readStoredApiProviders().some((item) => item.id === legacy.channel) ? legacy.channel : undefined);
  const channel = providerCredentials(matched?.channelId || legacyChannelId);
  if (kind === 'video' && (matched?.modelId || trimmed) === 'magi-2') {
    const sand = channel || providerCredentials('sandai');
    const base = matched?.baseUrl?.trim() || sand?.baseUrl || SAND_AI_BASE_URL;
    const comparableBase = (url?: string) => url?.replace(/\/+$/, '').toLowerCase();
    const channelKey = comparableBase(base) === comparableBase(sand?.baseUrl) ? sand?.apiKey : '';
    const apiKey = sand?.enabled !== false && isSandAIBase(base) ? matched?.apiKey?.trim() || channelKey || '' : '';
    return { modelId: 'magi-2', baseUrl: base, apiKey };
  }
  const configuredModelProtocol = matched ? configuredTextProtocol(matched) : legacy ? configuredTextProtocol(legacy) : undefined;
  // `auto` is a preference reset, not a transport override. Treat it as
  // unset here so a configured channel or its base URL can still determine
  // the actual wire protocol.
  const modelProtocol = configuredModelProtocol === 'auto' ? undefined : configuredModelProtocol;
  const configuredBaseUrl = useDefaultChannel
    ? globalConfig.baseUrl
    : matched?.baseUrl?.trim() || legacy?.customBaseUrl?.trim() || channel?.baseUrl || globalConfig.baseUrl;
  const routeBaseUrl = kind === 'video' && !useDefaultChannel && channel?.providerType === 'fal'
    ? falRelayBase(configuredBaseUrl, true) || configuredBaseUrl : configuredBaseUrl;
  const modelId = matched?.modelId || legacy?.id || trimmed;
  const nativeModelProtocol = resolveTextProtocol(modelId);
  const channelProtocol = providerTextProtocol(channel?.providerType);
  const baseProtocol = protocolForBaseUrl(routeBaseUrl, readStoredApiProviders());
  const protocolPreference = modelProtocol || (nativeModelProtocol !== 'openai' ? nativeModelProtocol
    : useDefaultChannel ? baseProtocol : channelProtocol || baseProtocol);
  return {
    modelId,
    ...(kind === 'chat' ? { textProtocol: resolveTextProtocol(modelId, protocolPreference) } : {}),
    baseUrl: routeBaseUrl,
    apiKey: useDefaultChannel
      ? globalConfig.apiKey
      : matched?.apiKey?.trim() || legacy?.customApiKey?.trim() || channel?.apiKey || globalConfig.apiKey,
  };
}

/** 计算已存储服务商列表在对应模态选择器下的二级展示名与一级渠道归属。 */
export function listPickerProvidersForModality(
  modalityKind: PickerChannelModality,
  providers: readonly StoredApiProviderCredentials[] = readStoredApiProviders(),
): Array<{ id: string; label: string; channel: MediaPickerChannel | ChatPickerChannel }> {
  const isMedia = modalityKind === 'image' || modalityKind === 'video';
  const mediaLabels = isMedia ? buildMediaChannelLabelMap(providers) : null;
  const result: Array<{ id: string; label: string; channel: MediaPickerChannel | ChatPickerChannel }> = [];
  for (const provider of providers) {
    const channel = classifyStoredProviderChannel(provider, modalityKind);
    if (!channel) continue;
    const label = (mediaLabels?.get(provider.id) || provider.name || '').trim();
    if (!label) continue;
    result.push({ id: provider.id, label, channel });
  }
  return result;
}
