import { selectedTextModel, selectedTextProtocol } from '@client/shared/models/modelSelection';
import type { TextProtocol } from '@shared/domain/models/deepseek';
import { DEEPSEEK_BASE_URL, isDeepSeekRoute, deepSeekModel } from '@shared/domain/models/deepseek';
import { API_PROVIDERS_STORAGE_KEY, credentialsForModalityItem, findConfiguredModalityModel, getProviderApiTemplate, isOfficialOpenAIHost, readEffectiveModalityModels, resolveModalityModelRoute, type StoredModalityModelItem } from '@client/shared/models/modalityPreferences';
import { isOpenAIModelRouteId } from '@shared/domain/models/workflowModels';
import { hasPlatformRelayCatalog, isPlatformEnterpriseMode, platformCatalogCapabilityBaseUrl } from '@client/shared/models/platformCatalog';
import { isPlatformCloudRoute, stripPlatformCloudPrefix } from '@shared/domain/models/platformRelayCatalog';
import { resolveTextProtocol } from '@shared/domain/models/deepseek';
import { isDashScopeBase, isNativeDashscopeImageModel } from '@shared/domain/media/imageCapabilities';
import { normalizeGatewayBaseUrl } from '@shared/domain/models/gatewayCreds';

// 三态缓存：undefined=未显式设置（允许初始兼容加载），null=显式清空（严格禁止回退 localStorage），string=有效密钥
let cachedApiKey: string | null | undefined = undefined;
let cachedBaseUrl: string | undefined = undefined;

export type RelayRoutePreference = 'platform_first' | 'byok_first';
const RELAY_MODE_STORAGE_KEY = 'beike_relay_mode_v1';
let sessionHasActivePlatformKey = false;

/** 由鉴权会话层同步当前是否已登录且绑定了有效的平台专属算力 Key。 */
export function syncPlatformRelaySession(hasActiveKey: boolean): void {
  sessionHasActivePlatformKey = Boolean(hasActiveKey);
}

export function getRelayPreference(): RelayRoutePreference {
  if (typeof window === 'undefined') return 'platform_first';
  try {
    return localStorage.getItem(RELAY_MODE_STORAGE_KEY) === 'byok_first' ? 'byok_first' : 'platform_first';
  } catch {
    return 'platform_first';
  }
}

export function setRelayPreference(mode: RelayRoutePreference): void {
  if (typeof window === 'undefined') return;
  try {
    localStorage.setItem(RELAY_MODE_STORAGE_KEY, mode);
  } catch {
    // 忽略本地存储写入异常
  }
}

/** 当前请求应否附带 x-relay-mode: platform_first（仅当账号已激活专属 Key 且用户未切换为 BYOK 优先）。 */
export function shouldPreferPlatformRelay(): boolean {
  return sessionHasActivePlatformKey && getRelayPreference() !== 'byok_first';
}

/** 更新客户端运行时 API Key 内存缓存，确保后续请求立即使用新凭证 */
export function setClientGatewayApiKey(key: string | undefined | null) {
  if (typeof key === 'string') {
    const trimmed = key.trim();
    cachedApiKey = trimmed ? trimmed : null; // 空字符串表示显式清空
  } else if (key === null) {
    cachedApiKey = null; // 显式清空
  } else {
    cachedApiKey = undefined;
  }
}

/** 更新客户端运行时 Base URL 内存缓存 */
export function setClientGatewayBaseUrl(url: string | undefined | null) {
  cachedBaseUrl = typeof url === 'string' && url.trim() ? url.trim() : undefined;
}

/** 客户端网关与服务接口配置（Base URL、API Key 与 万邦电商采集凭证） */
export function getGatewayClientOverrides(): {
  customBaseUrl?: string;
  customApiKey?: string;
  customWanbangKey?: string;
  customWanbangSecret?: string;
} {
  if (typeof window === 'undefined') return {};
  const url = cachedBaseUrl || localStorage.getItem('ai_base_url')?.trim();
  // 核心安全逻辑：如果用户已显式清空（cachedApiKey === null），绝对禁止回退读取 localStorage 的旧值
  let key: string | undefined;
  if (cachedApiKey === null) {
    key = undefined;
  } else if (typeof cachedApiKey === 'string' && cachedApiKey.length > 0) {
    key = cachedApiKey;
  } else {
    key = localStorage.getItem('ai_api_key')?.trim() || undefined;
  }

  const wbKey = localStorage.getItem('wanbang_api_key')?.trim();
  const wbSec = localStorage.getItem('wanbang_api_secret')?.trim();
  return {
    customBaseUrl: url || undefined,
    customApiKey: key,
    customWanbangKey: wbKey || undefined,
    customWanbangSecret: wbSec || undefined,
  };
}

export interface ModelCredentials {
  baseUrl?: string;
  apiKey?: string;
  protocol?: string;
  channelId?: string;
  apiTemplate?: string;
  requestTemplate?: unknown;
}

function readStoredProvider(providerId: string): ModelCredentials | null {
  if (typeof window === 'undefined' || !providerId) return null;
  try {
    const rawProviders = localStorage.getItem(API_PROVIDERS_STORAGE_KEY);
    if (!rawProviders) return null;
    const providers = JSON.parse(rawProviders);
    if (!Array.isArray(providers)) return null;
    const provider = providers.find((item: { id?: string }) => item?.id === providerId) as {
      id?: string;
      baseUrl?: string;
      apiKey?: string;
      providerType?: string;
      apiTemplate?: string;
      requestTemplate?: unknown;
    } | undefined;
    if (!provider) return null;
    return {
      baseUrl: provider.baseUrl || undefined,
      apiKey: provider.apiKey || undefined,
      protocol: provider.providerType || undefined,
      channelId: provider.id || undefined,
      apiTemplate: provider.apiTemplate || undefined,
      requestTemplate: provider.requestTemplate,
    };
  } catch {
    return null;
  }
}

/** Match the same configured entry as selectedTextModel before consulting legacy routes. */
function configuredChatModel(selection: string): StoredModalityModelItem | null {
  const chat = readEffectiveModalityModels('chat');
  if (!chat.configured) return null;
  const selected = findConfiguredModalityModel(selection);
  return selected && chat.models.some((item) => item.id === selected.id && item.modelId === selected.modelId) ? selected : null;
}

function configuredModalityCredentials(item: StoredModalityModelItem): ModelCredentials {
  const creds = credentialsForModalityItem(item);
  const provider = readStoredProvider(item.channelId || '');
  return {
    baseUrl: creds.baseUrl || provider?.baseUrl,
    apiKey: creds.apiKey || (sameGatewayOrInherited(creds.baseUrl, provider?.baseUrl) ? provider?.apiKey : undefined),
    protocol: provider?.protocol,
    channelId: item.channelId || provider?.channelId,
    apiTemplate: item.apiTemplate || provider?.apiTemplate,
    requestTemplate: provider?.requestTemplate,
  };
}

function sameGatewayOrInherited(selected?: string, fallback?: string): boolean {
  return !selected?.trim() || normalizeGatewayBaseUrl(selected) === normalizeGatewayBaseUrl(fallback);
}

function isCloudRouteSelection(modelId?: string): boolean {
  return Boolean(modelId) && (isPlatformCloudRoute(modelId) || isPlatformEnterpriseMode());
}

/** 根据模型 ID 获取其绑定的专属服务商凭证 */
export function getModelCredentials(modelId?: string): ModelCredentials {
  if (!modelId || isCloudRouteSelection(modelId)) return {};
  const modality = findConfiguredModalityModel(modelId);
  // A synced selection (including the global channel) is authoritative.
  if ((modality?.modelId || modelId) === 'magi-2') {
    const route = resolveModalityModelRoute('video', modelId);
    return { baseUrl: route.baseUrl, apiKey: route.apiKey, channelId: modality?.channelId || 'sandai', protocol: 'sandai' };
  }
  if (modality) return configuredModalityCredentials(modality);
  if (typeof window === 'undefined') return {};
  try {
    const rawModels = localStorage.getItem('custom_models');
    if (rawModels) {
      const models = JSON.parse(rawModels);
      if (Array.isArray(models)) {
        const target = models.find((m: { routeId?: string }) => m.routeId === modelId)
          || models.find((m: { id?: string }) => m.id === modelId);
        if (target) {
          const provider = readStoredProvider(target.providerId || target.channel || '');
          if (target.customBaseUrl || target.customApiKey || provider) {
            return {
              baseUrl: target.customBaseUrl || provider?.baseUrl,
              apiKey: target.customApiKey || (sameGatewayOrInherited(target.customBaseUrl, provider?.baseUrl) ? provider?.apiKey : undefined),
              protocol: provider?.protocol,
              channelId: target.providerId || target.channel || provider?.channelId,
              apiTemplate: target.apiTemplate || provider?.apiTemplate,
              requestTemplate: provider?.requestTemplate,
            };
          }
        }
      }
    }
  } catch {
    // 忽略存储读取异常
  }
  return dashscopeCredentialsForUnboundModel(modelId) || {};
}

function dashscopeCredentialsForUnboundModel(modelId?: string): ModelCredentials | null {
  if (!isNativeDashscopeImageModel(modelId)) return null;
  return readSavedDashscopeProvider();
}

function readSavedDashscopeProvider(): ModelCredentials | null {
  if (typeof window === 'undefined') return null;
  try {
    const rawProviders = localStorage.getItem(API_PROVIDERS_STORAGE_KEY);
    if (!rawProviders) return null;
    const providers = JSON.parse(rawProviders);
    if (!Array.isArray(providers)) return null;
    const matches = providers.filter((item: { providerType?: string; baseUrl?: string }) => {
      const protocol = String(item?.providerType || '').toLowerCase();
      return protocol === 'dashscope' || protocol === 'qwen' || protocol === 'qianwen' || isDashScopeBase(item?.baseUrl);
    });
    const chosen = matches.find((item: { apiKey?: string; baseUrl?: string }) => item?.apiKey && item?.baseUrl) || matches.find((item: { baseUrl?: string }) => item?.baseUrl);
    if (!chosen?.baseUrl) return null;
    return {
      baseUrl: chosen.baseUrl,
      apiKey: chosen.apiKey || undefined,
      protocol: 'dashscope',
      requestTemplate: chosen.requestTemplate,
    };
  } catch {
    return null;
  }
}

/** Visual requests follow the selected model route, never the vendor name or bare model ID. */
function resolveOpenAIApiFormat(options: {
  modelId: string;
  textProtocol?: TextProtocol;
  baseUrl?: string;
  channelId?: string;
  modelTemplate?: string;
  providerTemplate?: string;
}): 'openai-responses' | 'chat-completions' | undefined {
  const { modelId, textProtocol, baseUrl, channelId, modelTemplate, providerTemplate } = options;
  if (textProtocol && textProtocol !== 'openai') return undefined;
  const resolved = [modelTemplate, providerTemplate, getProviderApiTemplate(channelId, baseUrl)]
    .find(template => template === 'responses' || template === 'chat_completions');
  if (resolved === 'chat_completions') return 'chat-completions';
  if (resolved === 'responses') return 'openai-responses';
  if (isOpenAIModelRouteId(modelId)) {
    return typeof localStorage !== 'undefined' && localStorage.getItem('openai_responses_enabled') === 'false'
      ? 'chat-completions'
      : 'openai-responses';
  }
  if (baseUrl && /\/chat\/completions\/?$/i.test(baseUrl)) return 'chat-completions';
  return isOfficialOpenAIHost(baseUrl) ? 'openai-responses' : undefined;
}

export function getMultimodalClientOverrides(modelId: string): {
  textProtocol?: TextProtocol;
  customBaseUrl?: string;
  customApiKey?: string;
  apiFormat?: 'openai-responses' | 'chat-completions';
  allowInsecureHttp?: boolean;
} {
  if (isCloudRouteSelection(modelId)) {
    return { textProtocol: resolveTextProtocol(stripPlatformCloudPrefix(modelId)) };
  }
  // 1. 优先检查模型是否配置了专属服务商凭证
  const modelCreds = getModelCredentials(modelId);
  const chat = configuredChatModel(modelId);
  const textProtocol = chat ? resolveModalityModelRoute('chat', chat.id).textProtocol : selectedTextProtocol(modelId);
  const template = selectedTextModel(modelId).apiTemplate;
  if (modelCreds.baseUrl || modelCreds.apiKey) {
    const apiFormat = resolveOpenAIApiFormat({
      modelId,
      textProtocol,
      baseUrl: modelCreds.baseUrl,
      channelId: chat?.channelId || modelCreds.channelId,
      modelTemplate: template,
      providerTemplate: modelCreds.apiTemplate,
    });
    const consentUrl = typeof localStorage !== 'undefined' ? localStorage.getItem('openai_insecure_http_consent_url')?.trim() || '' : '';
    const allowInsecureHttp = Boolean(modelCreds.baseUrl && /^http:\/\//i.test(modelCreds.baseUrl) && modelCreds.baseUrl.replace(/\/+$/, '') === consentUrl);
    return {
      textProtocol,
      ...(apiFormat ? { apiFormat } : {}),
      ...(allowInsecureHttp ? { allowInsecureHttp: true } : {}),
      customBaseUrl: modelCreds.baseUrl,
      customApiKey: modelCreds.apiKey,
    };
  }

  // 2. DeepSeek 原生路由
  if (isDeepSeekRoute(modelId)) {
    if (!deepSeekModel(modelId)) throw new Error('此 DeepSeek 官方模型尚未适配');
    const key = typeof localStorage !== 'undefined' ? localStorage.getItem('deepseek_api_key')?.trim() : '';
    if (!key) {
      if (shouldPreferPlatformRelay()) {
        return { textProtocol };
      }
      throw new Error('请先在渠道管理中保存 DeepSeek 官方 API Key');
    }
    const apiFormat = resolveOpenAIApiFormat({ modelId, textProtocol, baseUrl: DEEPSEEK_BASE_URL, modelTemplate: template });
    return { textProtocol, customBaseUrl: DEEPSEEK_BASE_URL, customApiKey: key, ...(apiFormat ? { apiFormat } : {}) };
  }

  const primary = getGatewayClientOverrides();
  if (!isOpenAIModelRouteId(modelId)) {
    const apiFormat = resolveOpenAIApiFormat({
      modelId,
      textProtocol,
      baseUrl: primary.customBaseUrl,
      channelId: chat?.channelId,
      modelTemplate: template,
    });
    return { ...primary, textProtocol, ...(apiFormat ? { apiFormat } : {}) };
  }
  const key = typeof localStorage !== 'undefined' ? localStorage.getItem('openai_api_key')?.trim() : '';
  const baseUrl = (typeof localStorage !== 'undefined' ? localStorage.getItem('openai_base_url')?.trim() : '') || 'https://api.openai.com';
  const consentUrl = (typeof localStorage !== 'undefined' ? localStorage.getItem('openai_insecure_http_consent_url')?.trim() : '') || '';
  const allowInsecureHttp = /^http:\/\//i.test(baseUrl) && baseUrl.replace(/\/+$/, '') === consentUrl;
  const apiFormat = resolveOpenAIApiFormat({
    modelId,
    textProtocol: 'openai',
    baseUrl,
    channelId: 'openai_official',
    modelTemplate: template,
  });
  if (!key) {
    if (shouldPreferPlatformRelay()) {
      return { textProtocol: 'openai', ...(apiFormat ? { apiFormat } : {}) };
    }
    throw new Error('请先配置 OpenAI 渠道 API Key');
  }
  return {
    customBaseUrl: baseUrl,
    customApiKey: key,
    ...(apiFormat ? { apiFormat } : {}),
    textProtocol: 'openai',
    ...(allowInsecureHttp ? { allowInsecureHttp: true } : {}),
  };
}

/** Read the selected route address without exposing credentials to capability consumers. */
export function getGatewayClientBaseUrl(modelId?: string): string | undefined {
  if (isCloudRouteSelection(modelId)) return platformCatalogCapabilityBaseUrl(modelId || '');
  return getModelCredentials(modelId).baseUrl || getGatewayClientOverrides().customBaseUrl;
}

export function getGatewayClientHeaders(modelId?: string, modality?: 'image'): Record<string, string> {
  const { customBaseUrl, customApiKey, customWanbangKey, customWanbangSecret } = getGatewayClientOverrides();
  if (isCloudRouteSelection(modelId)) {
    const headers: Record<string, string> = { 'x-relay-mode': 'platform_only' };
    if (customWanbangKey) headers['x-wanbang-key'] = customWanbangKey;
    if (customWanbangSecret) headers['x-wanbang-secret'] = customWanbangSecret;
    return headers;
  }
  const modelCreds = getModelCredentials(modelId);
  const effectiveBaseUrl = modelCreds.baseUrl || customBaseUrl;
  const mayUseGlobalKey = modelCreds.protocol !== 'sandai' && sameGatewayOrInherited(modelCreds.baseUrl, customBaseUrl);
  const effectiveApiKey = modelCreds.apiKey || (mayUseGlobalKey ? customApiKey : undefined);

  const headers: Record<string, string> = {};
  const selectedImageRoute = modality === 'image' && (modelCreds.channelId || modelCreds.baseUrl);
  if (modelId && (selectedImageRoute || modelCreds.protocol === 'sandai' || hasPlatformRelayCatalog())) {
    headers['x-relay-mode'] = 'byok_only';
  }
  if (effectiveBaseUrl) headers['x-custom-base-url'] = effectiveBaseUrl;
  if (effectiveApiKey) headers['x-custom-api-key'] = effectiveApiKey;
  if (modelCreds.protocol === 'dashscope' || modelCreds.protocol === 'template'
    || (modality === 'image' && (modelCreds.protocol === 'gemini' || modelCreds.protocol === 'fal'))) {
    headers['x-custom-protocol'] = modelCreds.protocol;
  }
  if (modelCreds.protocol === 'template' && modelCreds.requestTemplate) {
    try {
      const json = JSON.stringify(modelCreds.requestTemplate);
      const bytes = new TextEncoder().encode(json);
      if (bytes.length <= 32768) {
        headers['x-request-template'] = bytes.every((byte) => byte >= 32 && byte <= 126) ? json : `base64.${btoa(String.fromCharCode(...bytes))}`;
      }
    } catch {
      // 模板无法序列化时不附带，提交体会另行校验。
    }
  }
  if (customWanbangKey) headers['x-wanbang-key'] = customWanbangKey;
  if (customWanbangSecret) headers['x-wanbang-secret'] = customWanbangSecret;
  return headers;
}
