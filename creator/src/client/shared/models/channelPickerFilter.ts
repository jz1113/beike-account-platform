import { useEffect, useMemo, useRef, useState } from 'react';
import { getModelCredentials } from '@client/shared/api/gatewayClient';
import {
  classifyStoredProviderChannel,
  mediaChannelLabel,
  pickerChannelsForModality,
  readStoredApiProviders,
  type PickerChannelModality,
} from '@client/shared/models/modalityPreferences';
import {
  CUSTOM_PICKER_CHANNEL,
  PLATFORM_PICKER_CHANNEL,
  isPlatformCloudRoute,
  isPlatformPickerProvider,
} from '@shared/domain/models/platformRelayCatalog';
import { isPlatformEnterpriseMode } from './platformCatalog';

export interface ChannelFilterableModel {
  id: string;
  provider?: string;
  upstreamId?: string;
  modelId?: string;
}

export const DEFAULT_MODEL_CHANNEL = '默认';
export const ALL_PROVIDERS_CHIP = '全部';

export function pickerFixedChannels(): readonly string[] {
  return pickerChannelsForModality();
}

/** 渠道列表：指定模态时按统一二元来源顺序返回非空分段，未传模态时保留历史去重顺序。 */
export function listModelChannels<T extends ChannelFilterableModel>(
  models: readonly T[],
  modalityKind?: PickerChannelModality,
): string[] {
  if (modalityKind === 'image' || modalityKind === 'video' || modalityKind === 'audio' || modalityKind === 'chat') {
    const present = new Set(models.map((model) => pickerChannelForModel(model)));
    return pickerFixedChannels().filter((name) => present.has(name));
  }
  const channels: string[] = [];
  for (const model of models) {
    const channel = model.provider?.trim() || DEFAULT_MODEL_CHANNEL;
    if (!channels.includes(channel)) channels.push(channel);
  }
  return channels;
}

export function pickerChannelForModel(
  model: ChannelFilterableModel,
): string {
  if (isPlatformEnterpriseMode() || isPlatformCloudRoute(model.id) || isPlatformPickerProvider(model.provider)) {
    return PLATFORM_PICKER_CHANNEL;
  }
  return CUSTOM_PICKER_CHANNEL;
}

function normalizedModelProvider(rawProvider: string | undefined, storedLabels: ReadonlySet<string>): string {
  const trimmed = (rawProvider || '').trim();
  if (!trimmed || isPlatformPickerProvider(trimmed)) return '';
  if (trimmed === 'API' && !storedLabels.has('API')) return '';
  return trimmed;
}

export interface ChannelPickerSummary<T extends ChannelFilterableModel> {
  /** 固定展示的一级来源页签（平台算力 / 自配） */
  fixedChannels: readonly string[];
  /** 当前有模型的一级来源列表 */
  nonEmptyChannels: string[];
  /** 每个一级来源下的模型列表 */
  modelsByChannel: Map<string, T[]>;
  /** 自配来源下当存在 >= 2 个服务商时的二级筛选胶囊（首项为「全部」） */
  providersByChannel: Map<string, string[]>;
  /** 每个一级来源是否已有可用配置 */
  configuredChannels: Set<string>;
}

const BUILTIN_SLOT_IDS = new Set([
  'comfly_gateway',
  'fal_official',
  'soonstudio',
  'openai_official',
  'qianwen_platform',
  'moark',
  'mita',
  'sandai',
]);

function storedProviderLabels(modalityKind: PickerChannelModality): Set<string> {
  const labels = new Set<string>();
  const isMedia = modalityKind === 'image' || modalityKind === 'video';
  for (const provider of readStoredApiProviders()) {
    if (!classifyStoredProviderChannel(provider, modalityKind)) continue;
    if (BUILTIN_SLOT_IDS.has(provider.id) && provider.apiKey === '') continue;
    const rawName = provider.name?.trim() || '';
    const label = isMedia
      ? mediaChannelLabel(rawName, provider.baseUrl, provider.providerType || provider.provider)
      : rawName;
    if (label) labels.add(label);
  }
  return labels;
}

/** 计算弹窗共用的「平台算力 / 自配」二元索引；自配存在多个服务商时自动附加二级筛选胶囊。 */
export function buildChannelPickerSummary<T extends ChannelFilterableModel>(
  models: readonly T[],
  modalityKind: PickerChannelModality,
): ChannelPickerSummary<T> {
  const fixedChannels = pickerFixedChannels();
  const modelsByChannel = new Map<string, T[]>(fixedChannels.map((ch) => [ch, []]));
  const storedLabels = storedProviderLabels(modalityKind);
  const configuredChannels = new Set<string>();

  if (storedLabels.size > 0) {
    configuredChannels.add(CUSTOM_PICKER_CHANNEL);
  }

  for (const model of models) {
    const channel = pickerChannelForModel(model);
    const bucket = modelsByChannel.get(channel);
    if (bucket) bucket.push(model);
    else modelsByChannel.set(channel, [model]);
  }

  const platformModels = modelsByChannel.get(PLATFORM_PICKER_CHANNEL) || [];
  if (platformModels.length > 0) {
    configuredChannels.add(PLATFORM_PICKER_CHANNEL);
  }

  const customModels = modelsByChannel.get(CUSTOM_PICKER_CHANNEL) || [];
  const orderedProviders: string[] = [...storedLabels];
  const seenProviders = new Set(orderedProviders);
  for (const model of customModels) {
    const name = normalizedModelProvider(model.provider, storedLabels);
    if (!name) {
      const route = getModelCredentials(model.id);
      if (route.channelId && storedLabels.size > 0) continue;
      continue;
    }
    if (!seenProviders.has(name)) {
      seenProviders.add(name);
      orderedProviders.push(name);
    }
  }

  const providersByChannel = new Map<string, string[]>();
  providersByChannel.set(PLATFORM_PICKER_CHANNEL, []);
  providersByChannel.set(
    CUSTOM_PICKER_CHANNEL,
    orderedProviders.length >= 2 ? [ALL_PROVIDERS_CHIP, ...orderedProviders] : [],
  );

  const nonEmptyChannels = fixedChannels.filter((ch) => (modelsByChannel.get(ch)?.length || 0) > 0);
  return { fixedChannels, nonEmptyChannels, modelsByChannel, providersByChannel, configuredChannels };
}

/** 为指定一级来源解析默认选中的二级筛选胶囊（优先「全部」）。 */
export function resolveDefaultProviderForChannel<T extends ChannelFilterableModel>(
  summary: ChannelPickerSummary<T>,
  channel: string,
): string {
  const providers = summary.providersByChannel.get(channel) || [];
  if (providers.length === 0) return '';
  return providers[0];
}

/** 按当前一级来源与二级服务商筛选可见模型。 */
export function filterModelsByChannelAndProvider<T extends ChannelFilterableModel>(
  summary: ChannelPickerSummary<T>,
  activeChannel: string,
  activeProvider: string,
  modalityKind: PickerChannelModality,
): T[] {
  const channelModels = summary.modelsByChannel.get(activeChannel) || [];
  const providersForChannel = summary.providersByChannel.get(activeChannel) || [];
  if (providersForChannel.length === 0 || !activeProvider || activeProvider === ALL_PROVIDERS_CHIP) {
    return channelModels;
  }
  const resolvedProvider = providersForChannel.includes(activeProvider) ? activeProvider : ALL_PROVIDERS_CHIP;
  if (resolvedProvider === ALL_PROVIDERS_CHIP) return channelModels;
  const storedLabels = storedProviderLabels(modalityKind);
  return channelModels.filter(
    (model) => normalizedModelProvider(model.provider, storedLabels) === resolvedProvider,
  );
}

/** 自配空状态「去配置自配接口」应跳转的设置分区：已有启用自配服务商时进对应模态页，否则进 API 接口页。 */
export function resolveConnectSettingsSection<T extends ChannelFilterableModel>(
  summary: ChannelPickerSummary<T>,
  activeChannel: string,
  modalityKind: PickerChannelModality,
): 'api' | 'chat' | 'image' | 'video' | 'voice' {
  if (activeChannel === PLATFORM_PICKER_CHANNEL || !summary.configuredChannels.has(CUSTOM_PICKER_CHANNEL)) {
    return 'api';
  }
  return modalityKind === 'audio' ? 'voice' : modalityKind;
}

export interface UseChannelProviderStateOptions<T extends ChannelFilterableModel> {
  models: readonly T[];
  modalityKind: PickerChannelModality;
  selectedModelId?: string;
  isOpen: boolean;
  defaultChannel?: string;
  lazyWhenClosed?: boolean;
}

/** 统一管理弹窗的两级渠道状态：自动定位已选模型渠道、切换一级页签重置二级服务商、并计算「去接入」目标分区。 */
export function useChannelProviderState<T extends ChannelFilterableModel>({
  models,
  modalityKind,
  selectedModelId,
  isOpen,
  defaultChannel,
  lazyWhenClosed = false,
}: UseChannelProviderStateOptions<T>) {
  const summary = useMemo(
    () => (
      lazyWhenClosed && !isOpen
        ? buildChannelPickerSummary<T>([], modalityKind)
        : buildChannelPickerSummary(models, modalityKind)
    ),
    [lazyWhenClosed, isOpen, models, modalityKind],
  );
  const fixedChannels = summary.fixedChannels;
  const selectedChannel = fixedChannels.find((name) =>
    Boolean(selectedModelId) && summary.modelsByChannel.get(name)?.some((model) => model.id === selectedModelId),
  ) || summary.nonEmptyChannels[0]
    || (defaultChannel && fixedChannels.includes(defaultChannel) ? defaultChannel : fixedChannels[0]);

  const [channel, setChannel] = useState(selectedChannel);
  const [selectedProvider, setSelectedProvider] = useState<string>('');
  const wasOpen = useRef(false);

  useEffect(() => {
    if (!isOpen) {
      wasOpen.current = false;
      setSelectedProvider('');
      return;
    }
    const opening = !wasOpen.current;
    wasOpen.current = true;
    const targetChannel = selectedChannel || fixedChannels[0];
    setChannel((current) => {
      if (!opening && current && fixedChannels.includes(current)) return current;
      return targetChannel;
    });
    if (opening) {
      setSelectedProvider(resolveDefaultProviderForChannel(summary, targetChannel));
    }
  }, [isOpen, selectedChannel, fixedChannels, summary, selectedModelId, modalityKind]);

  const activeChannel = channel && fixedChannels.includes(channel) ? channel : selectedChannel;
  const providersForChannel = useMemo(
    () => summary.providersByChannel.get(activeChannel) || [],
    [summary, activeChannel],
  );
  const activeProvider = useMemo(() => {
    if (providersForChannel.length === 0) return '';
    if (selectedProvider && providersForChannel.includes(selectedProvider)) {
      return selectedProvider;
    }
    return resolveDefaultProviderForChannel(summary, activeChannel);
  }, [providersForChannel, selectedProvider, summary, activeChannel]);
  const filteredModels = useMemo(
    () => filterModelsByChannelAndProvider(summary, activeChannel, activeProvider, modalityKind),
    [summary, activeChannel, activeProvider, modalityKind],
  );
  const connectTargetSection = useMemo(
    () => resolveConnectSettingsSection(summary, activeChannel, modalityKind),
    [summary, activeChannel, modalityKind],
  );

  const selectChannel = (nextChannel: string) => {
    setChannel(nextChannel);
    setSelectedProvider(resolveDefaultProviderForChannel(summary, nextChannel));
  };

  return {
    summary,
    fixedChannels,
    activeChannel,
    providersForChannel,
    activeProvider,
    filteredModels,
    connectTargetSection,
    selectChannel,
    selectProvider: setSelectedProvider,
  };
}
