import { DEFAULT_PROVIDERS,DEPRECATED_PROVIDER_IDS,isFixedBuiltInProvider,isUntouchedRetiredProvider,type ApiProvider,type ProviderCommitOptions } from '@client/features/settings/model/apiProviders';
import type { WorkflowModel } from "@client/features/settings/application/modelManagement";
import {
canonicalProviderId,loadSavedProviderCredentialSnapshots,notifyProviderCommit,
providerCredentialChanges,type ProviderCredentials,
} from "@client/features/settings/application/providerCredentialSync";
import { clearCredentialMemoryCache,writeLocalConfig } from '@client/shared/api/credentialClient';
import { setClientGatewayApiKey,setClientGatewayBaseUrl } from '@client/shared/api/gatewayClient';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { API_PROVIDERS_STORAGE_KEY,API_REMOVED_PROVIDERS_KEY } from '@client/shared/models/modalityPreferences';
import { reconcileStoredWorkflowDefaults,repairWorkflowModelsForSettings } from '@client/shared/models/modelPreferences';
import { DEFAULT_MODALITY_MODELS, type StoredModalityModelItem } from '@shared/domain/models/modalityDefaults';
import { getDismissedDefaultsKey, getModalityStorageKey } from '@client/shared/models/modalityStorage';
import { hasPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { upsertExplicitWorkflowModel, type WorkflowCapability } from '@shared/domain/models/workflowModels';
import { isPublicHttpGatewayIpUrl } from '@shared/domain/models/gatewayCreds';
import { isMetasoBase, isMoarkBase } from '@shared/domain/media/videoChannels';
import { SAVED_PROVIDER_CREDENTIALS_KEY, normalizeQianwenChannelLabel } from '@shared/domain/models/workflowModelStorage';
import { dashscopeRoot } from '../model/curlTemplate';
import { bindProviderModelPresets, isQianwenImagePresetChannel } from '../application/providerModelPresets';

function providerHostname(baseUrl: string | undefined): string {
  try {
    return new URL((baseUrl || '').trim()).hostname.toLowerCase();
  } catch {
    return '';
  }
}

function mergeBuiltInProvider(def: ApiProvider, item: ApiProvider): ApiProvider {
  const baseUrl = item.baseUrl?.trim() ? item.baseUrl : def.baseUrl;
  const metaso = def.id === 'mita';
  const catalogPath = item.catalogPath?.trim();
  return {
    ...def,
    ...item,
    baseUrl,
    catalogPath: catalogPath || def.catalogPath,
    iconType: item.iconType || def.iconType,
    websiteUrl: item.websiteUrl || def.websiteUrl,
    description: metaso && item.description === 'MiniMax-H3 视频生成专线' ? def.description : item.description || def.description,
    serviceId: item.serviceId || def.serviceId,
    isRemovable: def.isRemovable,
  };
}

function matchesFixedProviderSlot(item: ApiProvider, def: ApiProvider): boolean {
  if (item.id === def.id) return true;
  const host = providerHostname(item.baseUrl);
  if (def.id === 'comfly_gateway') return host === 'ai.comfly.org' && item.providerType === 'openai';
  if (def.id === 'fal_official') return item.providerType === 'fal' && (host === 'queue.fal.run' || host === 'fal.run' || /fal/i.test(item.name));
  if (def.id === 'soonstudio') return host === 'soonstudio.ai' || host.endsWith('.soonstudio.ai') || /soon\s*studio/i.test(item.name);
  if (def.id === 'openai_official') return host === 'api.openai.com' && item.providerType === 'openai';
  if (def.id === 'qianwen_platform') return item.providerType === 'dashscope' && dashscopeRoot(item.baseUrl || '') === def.baseUrl;
  if (def.id === 'moark') return item.providerType === 'openai' && isMoarkBase(item.baseUrl);
  if (def.id === 'mita') return host === 'metaso.cn' || host === 'api.metaso.cn' || /秘塔|metaso/i.test(item.name);
  return false;
}

export function loadStoredProviders(): ApiProvider[] {
  if (typeof window === 'undefined') return DEFAULT_PROVIDERS;
  try {
    const removedRaw = localStorage.getItem(API_REMOVED_PROVIDERS_KEY);
    const removedIds: string[] = removedRaw ? JSON.parse(removedRaw) : [];
    const savedRaw = localStorage.getItem(API_PROVIDERS_STORAGE_KEY);
    if (!savedRaw) {
      return DEFAULT_PROVIDERS.filter(p => !p.isRemovable || (!removedIds.includes(p.id) && !DEPRECATED_PROVIDER_IDS.has(p.id)));
    }
    const saved: ApiProvider[] = JSON.parse(savedRaw);
    if (!Array.isArray(saved)) {
      return DEFAULT_PROVIDERS.filter(p => !p.isRemovable || (!removedIds.includes(p.id) && !DEPRECATED_PROVIDER_IDS.has(p.id)));
    }

    // 合并固定接入服务商，清掉已废弃项和未配置的旧默认服务商；固定服务商始终不可移除且保留本地密钥。
    const savedById = new Map<string, ApiProvider>();
    const droppedRetired: string[] = [];
    let droppedDeprecated = false;
    for (const item of saved) {
      if (DEPRECATED_PROVIDER_IDS.has(item.id)) {
        droppedDeprecated = true;
        continue;
      }
      const fixed = isFixedBuiltInProvider(item.id);
      if (!fixed && removedIds.includes(item.id)) continue;
      if (!fixed && isUntouchedRetiredProvider(item)) {
        droppedRetired.push(item.id);
        continue;
      }
      if (item.id === 'comfly_gateway' || item.id === 'gpt_best_gateway' || item.id === 'openai_official' || item.id === 'deepseek_official') {
        item.providerType = 'openai';
      }
      if (typeof item.name === 'string') item.name = normalizeQianwenChannelLabel(item.name);
      savedById.set(item.id, item);
    }

    const ordered: ApiProvider[] = [];
    const consumedIds = new Set<string>();
    for (const def of DEFAULT_PROVIDERS) {
      const exact = savedById.get(def.id);
      if (exact) {
        ordered.push(mergeBuiltInProvider(def, exact));
        consumedIds.add(exact.id);
        continue;
      }
      const matched = Array.from(savedById.values()).find(
        item => !consumedIds.has(item.id) && !isFixedBuiltInProvider(item.id) && matchesFixedProviderSlot(item, def),
      );
      if (matched) {
        ordered.push(mergeBuiltInProvider(def, matched));
        consumedIds.add(matched.id);
        continue;
      }
      if (!def.isRemovable || (!removedIds.includes(def.id) && !DEPRECATED_PROVIDER_IDS.has(def.id))) {
        ordered.push(def);
      }
    }
    for (const item of savedById.values()) {
      if (!consumedIds.has(item.id)) {
        ordered.push(item);
      }
    }

    if (droppedDeprecated || droppedRetired.length > 0) {
      try {
        saveStoredProviders(ordered);
        for (const id of droppedRetired) recordRemovedProvider(id);
      } catch { /* Keep the readable configuration when migration cannot be persisted. */ }
    }
    return ordered;
  } catch {
    return DEFAULT_PROVIDERS;
  }
}


export function saveStoredProviders(providers: ApiProvider[]): void {
  writeLocalConfig({ [API_PROVIDERS_STORAGE_KEY]: JSON.stringify(providers) });
}


export function removeStoredProvider(providerId: string): void {
  if (isFixedBuiltInProvider(providerId)) return;
  const raw = localStorage.getItem(API_REMOVED_PROVIDERS_KEY);
  const removed: string[] = raw ? JSON.parse(raw) : [];
  const current = loadStoredProviders();
  if (current.find(provider => provider.id === providerId)?.isRemovable === false) return;
  const providers = current.filter(provider => provider.id !== providerId);
  const snapshots = loadSavedProviderCredentialSnapshots();
  const values: Record<string, string | null> = {
    [API_PROVIDERS_STORAGE_KEY]: JSON.stringify(providers),
    [API_REMOVED_PROVIDERS_KEY]: JSON.stringify([...new Set([...removed, providerId])]),
  };
  if (providerId in snapshots) {
    const nextSnapshots = { ...snapshots };
    delete nextSnapshots[providerId];
    values[SAVED_PROVIDER_CREDENTIALS_KEY] = JSON.stringify(nextSnapshots);
  }
  const rawModels = localStorage.getItem('custom_models');
  if (rawModels) {
    const parsed: unknown = JSON.parse(rawModels);
    if (!Array.isArray(parsed)) throw new Error('模型配置格式异常，请恢复后重试');
    const remaining = (parsed as WorkflowModel[]).filter(model => model?.channel !== providerId && model?.providerId !== providerId);
    const models = repairWorkflowModelsForSettings(remaining);
    values.custom_models = JSON.stringify(models);
    // Plan default repairs in memory; publish all writes together below.
    reconcileStoredWorkflowDefaults(models, {
      getItem: key => key in values ? values[key] : localStorage.getItem(key),
      setItem: (key, value) => { values[key] = value; },
      removeItem: key => { values[key] = null; },
    });
  }
  writeLocalConfig(values);
}


function recordRemovedProvider(providerId: string): void {
  const raw = localStorage.getItem(API_REMOVED_PROVIDERS_KEY);
  const removed: string[] = raw ? JSON.parse(raw) : [];
  writeLocalConfig({ [API_REMOVED_PROVIDERS_KEY]: JSON.stringify([...new Set([...removed, providerId])]) });
}


function bindSandVideoModel(values: Record<string, string | null>, provider: ApiProvider): void {
  if (!provider.enabled || !provider.apiKey) return;
  const seed = DEFAULT_MODALITY_MODELS.video.find(item => item.channelId === 'sandai');
  if (!seed) return;
  const dismissed = JSON.parse(localStorage.getItem(getDismissedDefaultsKey('video')) || '[]') as string[];
  if (dismissed.includes(seed.id)) return;
  const storageKey = getModalityStorageKey('video');
  const raw = values[storageKey] ?? localStorage.getItem(storageKey);
  if (raw === null && !hasPlatformRelayCatalog()) {
    // Creating the first synced list would hide the account's legacy pool.
    const legacy = JSON.parse(values.custom_models ?? localStorage.getItem('custom_models') ?? '[]') as WorkflowCapability[];
    if (legacy.some(model => model.isVideo && model.enabled !== false)) {
      if (!legacy.some(model => model.id === seed.modelId)) {
        values.custom_models = JSON.stringify(upsertExplicitWorkflowModel(legacy, {
          id: seed.modelId, name: seed.name, capability: 'video', providerId: provider.id,
        }));
      }
      return;
    }
  }
  const models: StoredModalityModelItem[] = raw ? JSON.parse(raw) : [];
  if (!models.some(model => model.modelId.toLowerCase() === seed.modelId && model.channelId === provider.id)) {
    values[storageKey] = JSON.stringify([...models, { ...seed, channelId: provider.id }]);
  }
}

/** Commit the provider, inherited snapshots and legacy runtime keys as one local group. */
export function commitProviderConfig(draft: ApiProvider, previous: ProviderCredentials, options: ProviderCommitOptions = {}): { provider: ApiProvider; updated: number } {
  const provider = { ...draft, baseUrl: draft.baseUrl.trim(), apiKey: draft.apiKey.trim() };
  if (provider.baseUrl) {
    let url: URL;
    try { url = new URL(provider.baseUrl); } catch { throw new LocalizedServiceError({ key: 'serviceErrors.invalidBaseUrl' }); }
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) {
      throw new LocalizedServiceError({ key: 'serviceErrors.baseUrlFormat' });
    }
  }
  const stored = loadStoredProviders();
  if (!stored.some(item => item.id === provider.id)) throw new LocalizedServiceError({ key: 'serviceErrors.providerRemoved' });
  const { values, updated } = providerCredentialChanges(provider.id, previous, provider);
  values[API_PROVIDERS_STORAGE_KEY] = JSON.stringify(stored.map(item => item.id === provider.id ? provider : item));
  values[SAVED_PROVIDER_CREDENTIALS_KEY] = JSON.stringify({ ...loadSavedProviderCredentialSnapshots(),
    [provider.id]: { baseUrl: provider.baseUrl, apiKey: provider.apiKey } });
  const id = canonicalProviderId(provider.id);
  if (provider.providerType === 'openai' && isMoarkBase(provider.baseUrl)) bindProviderModelPresets(values, provider, stored, 'moark');
  if (isMetasoBase(provider.baseUrl) && ['custom', 'openai'].includes(provider.providerType)) {
    bindProviderModelPresets(values, provider, stored, 'metaso');
  }
  if (isQianwenImagePresetChannel(provider)) bindProviderModelPresets(values, provider, stored, 'qianwen');
  if (id === 'sandai') bindSandVideoModel(values, provider);
  if (id === 'comfly_gateway') {
    if (!provider.baseUrl) throw new LocalizedServiceError({ key: 'serviceErrors.invalidBaseUrl' });
    values.ai_base_url = provider.baseUrl;
    values.ai_api_key = provider.apiKey || null;
  } else if (id === 'openai_official') {
    values.openai_base_url = provider.baseUrl || 'https://api.openai.com';
    values.openai_api_key = provider.apiKey || null;
    const defaultFromTemplate = provider.apiTemplate ? provider.apiTemplate !== 'chat_completions' : true;
    const enabled = options.openAI?.enabled ?? (provider.apiTemplate ? defaultFromTemplate : localStorage.getItem('openai_responses_enabled') !== 'false');
    const allowHTTP = options.openAI?.allowInsecureHttp ?? localStorage.getItem('openai_insecure_http_consent_url') === provider.baseUrl;
    if (enabled && !provider.apiKey) throw new LocalizedServiceError({ key: 'serviceErrors.openAiKey' });
    if (/^http:\/\//i.test(provider.baseUrl)) {
      if (!allowHTTP) throw new LocalizedServiceError({ key: 'serviceErrors.insecureConsent' });
      if (!isPublicHttpGatewayIpUrl(provider.baseUrl)) throw new LocalizedServiceError({ key: 'serviceErrors.publicIpv4' });
    }
    values.openai_responses_enabled = String(enabled);
    values.openai_channel_split_v1 = 'true';
    values.openai_insecure_http_consent_url = allowHTTP && /^http:\/\//i.test(provider.baseUrl) ? provider.baseUrl.replace(/\/+$/, '') : null;
  } else if (id === 'deepseek_official') values.deepseek_api_key = provider.apiKey || null;
  writeLocalConfig(values);
  // Publish only after every persistent write succeeds. No await between persistence and publication.
  clearCredentialMemoryCache();
  if (id === 'comfly_gateway') {
    setClientGatewayBaseUrl(provider.baseUrl);
    setClientGatewayApiKey(provider.apiKey);
  }
  notifyProviderCommit(provider.id);
  return { provider, updated };
}
