import { t,type SupportedLocale,type TranslationKey,type Translator } from '@client/shared/i18n';
import { type ServiceMessage } from '@client/shared/i18n/serviceError';
import { API_PROVIDERS_STORAGE_KEY,API_REMOVED_PROVIDERS_KEY,QIANWEN_CREATION_NAME,RETIRED_MINIMAX_PROVIDER_ID } from '@shared/domain/models/workflowModelStorage';
import { METASO_BASE_URL, METASO_CATALOG_PATH, MOARK_BASE_URL, SAND_AI_BASE_URL } from '@shared/domain/media/videoChannels';
import type { ImageRequestTemplate } from '@shared/contracts/generate';

export { API_PROVIDERS_STORAGE_KEY,API_REMOVED_PROVIDERS_KEY };

export type ApiProviderProtocol = 'gemini' | 'openai' | 'anthropic' | 'custom' | 'dashscope' | 'fal' | 'sandai' | 'template';

export interface ApiProvider {
  id: string;
  name: string;
  providerType: ApiProviderProtocol;
  /** OpenAI 兼容渠道默认文本接口形态：official api.openai.com 默认 responses，可切回 chat_completions。 */
  apiTemplate?: 'responses' | 'chat_completions';
  baseUrl: string;
  apiKey: string;
  enabled: boolean;
  catalogPath?: string;
  isRemovable: boolean;
  isCustom?: boolean;
  isPromoted?: boolean;
  promoBadge?: string;
  websiteUrl?: string;
  serviceId?: string;
  description?: string;
  iconType?: string;
  /** 本地自定义上传头像（Data URL）。 */
  avatarUrl?: string;
  /** 选中的内置预设图标标识。 */
  builtinAvatar?: string;
  requestTemplate?: ImageRequestTemplate;
}

export const PROTOCOL_OPTIONS: { id: ApiProviderProtocol; label: string; labelKey: TranslationKey; formatKey: TranslationKey; defaultCatalog: string }[] = [
  {
    id: 'openai',
    labelKey: 'serviceSettings.openAiProtocol',
    formatKey: 'serviceSettings.openAiFormat',
    label: 'OpenAI 兼容协议 (支持 Comfly、OneAPI、硅基流动等所有平台)',
    defaultCatalog: '/v1/models',
  },
  {
    id: 'gemini',
    labelKey: 'serviceSettings.geminiProtocol',
    formatKey: 'serviceSettings.geminiFormat',
    label: 'Gemini 原生文本协议',
    defaultCatalog: '/v1beta/models',
  },
  {
    id: 'anthropic',
    labelKey: 'serviceSettings.anthropicProtocol',
    formatKey: 'serviceSettings.anthropicFormat',
    label: 'Claude / Anthropic 原生文本协议',
    defaultCatalog: '/v1/models',
  },
  {
    id: 'custom',
    labelKey: 'serviceSettings.customProtocol',
    formatKey: 'serviceSettings.customFormat',
    label: '自定义 HTTP 网关',
    defaultCatalog: '/v1/models',
  },
  {
    id: 'dashscope',
    labelKey: 'serviceSettings.dashscopeProtocol',
    formatKey: 'serviceSettings.dashscopeFormat',
    label: '千问 / DashScope 原生',
    defaultCatalog: '/compatible-mode/v1/models',
  },
  {
    id: 'fal',
    labelKey: 'serviceSettings.falProtocol',
    formatKey: 'serviceSettings.falFormat',
    label: 'fal 队列协议',
    defaultCatalog: '/v1/models',
  },
  {
    id: 'sandai',
    labelKey: 'serviceSettings.sandProtocol',
    formatKey: 'serviceSettings.sandFormat',
    label: 'Sand AI 视频生成协议',
    defaultCatalog: '',
  },
  {
    id: 'template',
    labelKey: 'serviceSettings.templateProtocol',
    formatKey: 'serviceSettings.templateFormat',
    label: '自定义请求模板',
    defaultCatalog: '/v1/models',
  },
];

export const DEFAULT_PROVIDERS: ApiProvider[] = [
  {
    id: 'comfly_gateway',
    name: 'Comfly 网关',
    providerType: 'openai',
    baseUrl: 'https://ai.comfly.org',
    apiKey: '',
    enabled: true,
    catalogPath: '/v1/models',
    isRemovable: false,
    websiteUrl: 'https://ai.comfly.org',
    serviceId: 'comfly_gateway',
    iconType: 'comfly',
    description: '企业级大模型聚合网关',
  },
  {
    id: 'fal_official',
    name: 'Fal',
    providerType: 'fal',
    baseUrl: 'https://queue.fal.run',
    apiKey: '',
    enabled: true,
    catalogPath: '/v1/models',
    isRemovable: false,
    websiteUrl: 'https://fal.ai',
    serviceId: 'fal_official',
    iconType: 'fal',
    description: 'fal 队列协议',
  },
  {
    id: 'soonstudio',
    name: 'SoonStudio',
    providerType: 'openai',
    baseUrl: 'https://api.soonstudio.ai',
    apiKey: '',
    enabled: true,
    catalogPath: '/v1/model-catalog',
    isRemovable: false,
    websiteUrl: 'https://soonstudio.ai',
    serviceId: 'soonstudio',
    iconType: 'soonstudio',
    description: '多模态模型 API 平台',
  },
  {
    id: 'openai_official',
    name: 'OpenAI',
    providerType: 'openai',
    baseUrl: 'https://api.openai.com',
    apiKey: '',
    enabled: true,
    catalogPath: '/v1/models',
    isRemovable: false,
    websiteUrl: 'https://platform.openai.com',
    serviceId: 'openai_official',
    iconType: 'openai',
    description: 'OpenAI 兼容协议',
  },
  {
    id: 'qianwen_platform',
    name: QIANWEN_CREATION_NAME,
    providerType: 'dashscope',
    baseUrl: 'https://maas.qianwenaiapi.com',
    apiKey: '',
    enabled: true,
    catalogPath: '/compatible-mode/v1/models',
    isRemovable: false,
    websiteUrl: 'https://platform.qianwenai.com',
    serviceId: 'qianwen_platform',
    iconType: 'qwen',
    description: '千问原生生图与 OpenAI 兼容对话',
  },
  {
    id: 'moark',
    name: '模力方舟',
    providerType: 'openai',
    baseUrl: MOARK_BASE_URL,
    apiKey: '',
    enabled: true,
    catalogPath: '/v1/models',
    isRemovable: false,
    websiteUrl: 'https://moark.com/serverless-api',
    iconType: 'moark',
    description: 'Gitee AI 对话、生图与视频',
  },
  {
    id: 'mita',
    name: '秘塔海螺 H3',
    providerType: 'custom',
    baseUrl: METASO_BASE_URL,
    apiKey: '',
    enabled: true,
    catalogPath: METASO_CATALOG_PATH,
    isRemovable: false,
    websiteUrl: 'https://metaso.cn',
    serviceId: 'mita',
    iconType: 'mita',
    description: 'MiniMax-H3 视频、文生图与参考图编辑',
  },
  {
    id: 'sandai',
    name: 'Sand AI',
    providerType: 'sandai',
    baseUrl: SAND_AI_BASE_URL,
    apiKey: '',
    enabled: true,
    isRemovable: false,
    websiteUrl: 'https://platform.sand.ai',
    description: 'MAGI-2 · 1080p',
  },
];

export function isFixedBuiltInProvider(id: string): boolean {
  return DEFAULT_PROVIDERS.some(item => !item.isRemovable && item.id === id);
}

export function apiProviderDisplayName(provider: ApiProvider, translate: Translator): string {
  return provider.id === 'comfly_gateway' && provider.name === DEFAULT_PROVIDERS[0].name
    ? translate('settings.manualModel.comfly')
    : provider.name;
}

export const DEPRECATED_PROVIDER_IDS = new Set(['google', 'lianchi_images', RETIRED_MINIMAX_PROVIDER_ID]);

/** 不再默认展示。密钥为空且地址仍是原默认值时，从已存列表清掉。 */
const RETIRED_BUILTIN_BASE_URLS: Record<string, string> = {
  gpt_best_gateway: 'https://api.gpt-best.com',
  deepseek_official: 'https://api.deepseek.com',
};

function normalizeProviderBaseUrl(value: string | undefined): string {
  return (value || '').trim().replace(/\/+$/, '');
}

/** 两个账户或两套协议可以共享域名，只有请求配置一致时才复用。 */
export function sameProviderRoute(a: ApiProvider, b: Omit<ApiProvider, 'id' | 'isRemovable'>) {
  const root = (url: string) => a.providerType === 'openai' ? normalizeProviderBaseUrl(url).replace(/\/v1$/i, '') : normalizeProviderBaseUrl(url);
  return a.providerType === b.providerType && root(a.baseUrl) === root(b.baseUrl)
    && (a.apiKey || '').trim() === (b.apiKey || '').trim() && a.catalogPath === b.catalogPath
    && (a.apiTemplate || '') === (b.apiTemplate || '')
    && JSON.stringify(a.requestTemplate) === JSON.stringify(b.requestTemplate);
}

export function isUntouchedRetiredProvider(item: ApiProvider): boolean {
  const defaultBase = RETIRED_BUILTIN_BASE_URLS[item.id];
  if (!defaultBase) return false;
  return !(item.apiKey || '').trim()
    && normalizeProviderBaseUrl(item.baseUrl) === normalizeProviderBaseUrl(defaultBase);
}

export type CatalogProtocol = 'openai' | 'gemini' | 'anthropic';

/** Catalog transport is channel configuration, independent of a selected model's text protocol. */
export function catalogRequestProtocol(providerType: unknown = 'openai', catalogProtocol?: unknown) {
  const type = typeof providerType === 'string' && providerType ? providerType : 'openai';
  const protocol = catalogProtocol === 'openai' || catalogProtocol === 'gemini' || catalogProtocol === 'anthropic'
    ? catalogProtocol : type === 'gemini' || type === 'anthropic' ? type : 'openai';
  return { providerType: type, catalogProtocol: protocol as CatalogProtocol };
}

export interface ConnectionTestOutcome {
  ok: boolean;
  message: string | ServiceMessage;
  serviceName?: string;
  queueUnverified?: boolean;
}
export interface ConnectionTestRecord extends ConnectionTestOutcome { checkedAt: number }
export function connectionTestMessage(result: ConnectionTestOutcome, translate: Translator = t) {
  const { message, serviceName } = result;
  const reason = typeof message === 'string' ? message : translate(message.key, message.params);
  return serviceName && !result.ok ? translate('serviceErrors.connectionResult', { name: serviceName, reason }) : reason;
}

export interface ServiceStatus {
  state: 'unconfigured' | 'disabled' | 'untested' | 'testing' | 'passed' | 'failed';
  detail: string;
}
export const SERVICE_STATUS_COLORS: Record<ServiceStatus['state'], string> = {
  unconfigured: 'text-slate-400', disabled: 'text-slate-500 dark:text-slate-400', untested: 'text-amber-700',
  testing: 'text-indigo-600', passed: 'text-emerald-700', failed: 'text-rose-600',
};
export function resolveServiceStatus(
  configured: boolean, enabled: boolean, testing: boolean, result: ConnectionTestRecord | undefined,
  translate: Translator, locale: SupportedLocale,
): ServiceStatus {
  if (!configured) return { state: 'unconfigured', detail: translate('settings.status.enterCredentials') };
  if (!enabled) return { state: 'disabled', detail: translate('settings.status.disabledHint') };
  if (testing) return { state: 'testing', detail: translate('settings.status.testingHint') };
  if (!result) return { state: 'untested', detail: translate('settings.status.untestedHint') };
  return { state: result.ok ? 'passed' : 'failed',
    detail: `${new Date(result.checkedAt).toLocaleString(locale)} · ${connectionTestMessage(result, translate)}` };
}
export function sameConnectionInputs(a: readonly unknown[], b: readonly unknown[]): boolean {
  return a.length === b.length && a.every((value, index) => value === b[index]);
}

export interface ProviderCommitOptions {
  openAI?: { enabled: boolean; allowInsecureHttp: boolean };
}
