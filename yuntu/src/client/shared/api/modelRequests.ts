import { apiFetch } from '@client/shared/api/apiClient';
import { getGatewayClientHeaders, getGatewayClientOverrides, getMultimodalClientOverrides, shouldPreferPlatformRelay } from '@client/shared/api/gatewayClient';
import { getEnabledMultimodalModelsFromSettings } from '@client/shared/models/modelPreferences';
import { selectedTextModel,selectedTextProtocol } from '@client/shared/models/modelSelection';
import { hasPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { deepSeekModel,isDeepSeekRoute,parseTextProtocol } from '@shared/domain/models/deepseek';
import { isSandAIBase } from '@shared/domain/media/videoChannels';
import { normalizeGatewayBaseUrl } from '@shared/domain/models/gatewayCreds';
import { normalizeMultimodalFallbackOrder } from '@shared/domain/models/modelCatalog';
import { isPlatformCloudRoute } from '@shared/domain/models/platformRelayCatalog';
import { type WorkflowCapability } from '@shared/domain/models/workflowModels';
const modelCredentialHeaders = ['x-custom-base-url', 'x-custom-api-key', 'x-custom-protocol', 'x-request-template'];

type TextRequestOptions = { fallback?: boolean; assistantAttachments?: boolean };

export function prepareTextRequest(init: RequestInit, options: TextRequestOptions = {}): RequestInit {
  if (init.method?.toUpperCase() !== 'POST' || typeof init.body !== 'string') return init;
  let body;
  try { body = JSON.parse(init.body); } catch { return init; }
  if (!body || typeof body !== 'object' || Array.isArray(body)) return init;
  const order = options.fallback && !Array.isArray(body.fallbackOrder) ? readEffectiveFallbackOrder() : undefined;
  if (order) body.fallbackOrder = order;
  if (typeof body.model !== 'string') return order ? { ...init, body: JSON.stringify(body) } : init;
  const selected = body.model;
  const model = selectedTextModel(selected).modelId;
  if (isDeepSeekRoute(selected) && options.assistantAttachments && !deepSeekModel(selected)?.vision && Array.isArray(body.messages)
    && body.messages.some((message: { attachments?: Array<{ type?: string }> }) => message.attachments?.some(attachment => attachment.type === 'image' || attachment.type === 'video'))) {
    throw new Error('DeepSeek V4 Pro 仅支持文本，请切换到 DeepSeek Flash 处理图片或视频附件');
  }
  // A caller that already resolved credentials must also send its selected protocol; never replace explicit wire options.
  const headers = new Headers(init.headers);
  const isCloudSelection = isPlatformCloudRoute(selected);
  if (isCloudSelection) {
    headers.set('x-relay-mode', 'platform_only');
    for (const header of modelCredentialHeaders) headers.delete(header);
  } else if (!headers.has('x-relay-mode') && hasPlatformRelayCatalog()) {
    headers.set('x-relay-mode', 'byok_only');
  }
  const hasCredentials = isCloudSelection || body.customBaseUrl || body.customApiKey || headers.get('x-custom-base-url') || headers.get('x-custom-api-key');
  const credentials = hasCredentials ? {} : getMultimodalClientOverrides(selected);
  const textProtocol = selectedTextProtocol(selected, parseTextProtocol(body.textProtocol)
    || (body.apiFormat === 'openai-responses' ? 'openai' : credentials.textProtocol));
  const base = isCloudSelection ? undefined : (body.customBaseUrl || credentials.customBaseUrl);
  if (typeof base === 'string' && base.trim()) headers.set('x-custom-base-url', base);
  const primary = getGatewayClientOverrides();
  const effectiveBase = isCloudSelection ? '' : (body.customBaseUrl || headers.get('x-custom-base-url') || credentials.customBaseUrl || '');
  const effectiveKey = isCloudSelection ? '' : (body.customApiKey || headers.get('x-custom-api-key') || credentials.customApiKey || '');
  const effectiveFormat = isCloudSelection ? undefined : (body.apiFormat || credentials.apiFormat);
  const usesDedicatedChannel = isCloudSelection
    || isDeepSeekRoute(selected)
    || effectiveFormat === 'openai-responses'
    || Boolean(effectiveBase && normalizeGatewayBaseUrl(effectiveBase) !== normalizeGatewayBaseUrl(primary.customBaseUrl))
    || Boolean(effectiveKey && effectiveKey !== (primary.customApiKey || ''));
  return { ...init, headers, body: JSON.stringify({ ...credentials, ...body,
    ...(isCloudSelection ? { customBaseUrl: '', customApiKey: '' } : {}),
    model: isDeepSeekRoute(selected) ? selected : model, textProtocol,
    ...(usesDedicatedChannel ? { fallbackModels: [], fallbackOrder: [] } : {}),
  }) };
}


const FALLBACK_ORDER_KEY = 'multimodal_fallback_order_v1';


function readFallbackOrder(): string[] | undefined {
  try { return normalizeMultimodalFallbackOrder(JSON.parse(localStorage.getItem(FALLBACK_ORDER_KEY) || 'null')); }
  catch { return undefined; }
}


function resolveFallbackOrder(models: WorkflowCapability[], saved = readFallbackOrder()): string[] {
  const eligible = getEnabledMultimodalModelsFromSettings(models)
    .filter(model => (model.channel ?? 'comfly') === 'comfly' && !model.id.startsWith('openai-responses:'));
  const ids = Array.from(new Set(eligible.map(model => model.id)));
  const allowed = new Set(ids);
  return [...(saved ?? []).filter(id => allowed.has(id)), ...ids.filter(id => !saved?.includes(id))];
}


function readEffectiveFallbackOrder(): string[] | undefined {
  try {
    const models = JSON.parse(localStorage.getItem('custom_models') || 'null');
    return Array.isArray(models) ? resolveFallbackOrder(models) : undefined;
  } catch { return undefined; }
}


export function gatewayHeaders(extra?: HeadersInit): Headers {
  const headers = new Headers(extra);
  const storage = getGatewayClientHeaders();
  const isPlatformOnly = headers.get('x-relay-mode') === 'platform_only';
  if (isPlatformOnly) {
    for (const header of modelCredentialHeaders) headers.delete(header);
  }
  const selectedBase = headers.get('x-custom-base-url');
  const foreignBase = selectedBase && normalizeGatewayBaseUrl(selectedBase) !== normalizeGatewayBaseUrl(storage['x-custom-base-url']);
  const skipGlobalKey = foreignBase || (headers.get('x-relay-mode') === 'byok_only' && isSandAIBase(selectedBase || ''));
  Object.entries(storage).forEach(([k, v]) => {
    if (isPlatformOnly && modelCredentialHeaders.includes(k)) {
      return;
    }
    if (!headers.has(k) && !(skipGlobalKey && k === 'x-custom-api-key')) headers.set(k, v);
  });
  if (!headers.has('x-relay-mode') && shouldPreferPlatformRelay()) {
    headers.set('x-relay-mode', 'platform_first');
  }
  return headers;
}

export function gatewayFetch(path: string, init?: RequestInit, onDispatch?: () => void): Promise<Response> {
  init?.signal?.throwIfAborted();
  const supplied = new Headers(init?.headers);
  const headers = gatewayHeaders(supplied);
  const changed = Array.from(headers).some(([key, value]) => supplied.get(key) !== value)
    || Array.from(supplied.keys()).some(key => !headers.has(key));
  const request = changed ? { ...init, headers } : init;
  return onDispatch ? apiFetch(path, request, onDispatch) : apiFetch(path, request);
}

/** Resolve the selected model and fallback policy before handing off to HTTP transport. */
export async function modelFetch(path: string, init: RequestInit, options: TextRequestOptions & { onDispatch?: () => void } = {}): Promise<Response> {
  init.signal?.throwIfAborted();
  return gatewayFetch(path, prepareTextRequest(init, options), options.onDispatch);
}
