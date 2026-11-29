import { apiFetch } from '@client/shared/api/apiClient';
import { getModelCredentials } from '@client/shared/api/gatewayClient';
import { describeServiceError, LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { resolveModalityModelRoute } from '@client/shared/models/modalityPreferences';
import { selectedTextModel } from '@client/shared/models/modelSelection';
import { normalizeGatewayBaseUrl } from '@shared/domain/models/gatewayCreds';
import { readProviderProbeModel } from '../application/providerModelBindings';
import { catalogRequestProtocol, type ApiProvider, type ConnectionTestOutcome } from '../model/apiProviders';

async function requestChannelCatalog(body: Record<string, unknown>, signal?: AbortSignal) {
  const apiKey = typeof body.apiKey === 'string' ? body.apiKey.trim() : '';
  const baseUrl = typeof body.baseUrl === 'string' ? body.baseUrl.trim() : '';
  return apiFetch('/api/system/models/fetch', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, signal,
    body: JSON.stringify({ ...body, baseUrl, apiKey, ...catalogRequestProtocol(body.providerType || body.provider, body.catalogProtocol), isPing: true, strict: true }),
  });
}

/** Resolve the directory against the same address, credentials and protocol used for connection checks. */
export async function discoverProviderModels(provider: ApiProvider, signal: AbortSignal): Promise<unknown[]> {
  const response = await requestChannelCatalog({
    provider: provider.providerType, providerType: provider.providerType,
    baseUrl: provider.baseUrl, apiKey: provider.apiKey, catalogPath: provider.catalogPath,
  }, signal);
  const data = await response.json().catch(() => ({}));
  if (!response.ok || data.success !== true || data.isFallback || !Array.isArray(data.models)) {
    throw new LocalizedServiceError(describeServiceError({ ...data, status: response.status }, 'serviceErrors.catalogUnavailable'));
  }
  return data.models;
}

export function providerTextProbe(provider: Pick<ApiProvider, 'id' | 'baseUrl' | 'apiKey' | 'apiTemplate'>) {
  const model = readProviderProbeModel(provider.id, provider.id === 'comfly_gateway');
  if (!model) return {};
  const credentials = getModelCredentials(model.id);
  const baseUrl = model.baseUrl?.trim() || provider.baseUrl;
  const sameProviderBase = normalizeGatewayBaseUrl(baseUrl) === normalizeGatewayBaseUrl(provider.baseUrl);
  const apiKey = model.apiKey?.trim() || (sameProviderBase ? provider.apiKey : credentials.apiKey || '');
  const format = model.apiTemplate === 'responses' || model.apiTemplate === 'chat_completions' ? model.apiTemplate : provider.apiTemplate;
  const apiFormat = format === 'responses' || (!format && model.modelId.startsWith('openai-responses:')) ? 'openai-responses'
    : format === 'chat_completions' ? 'chat-completions' : undefined;
  return { baseUrl, apiKey, model: selectedTextModel(model.id).modelId, textProtocol: resolveModalityModelRoute('chat', model.id).textProtocol, apiFormat };
}

/** A configured text model is tested through inference. Other channels use the catalog check. */
export async function testModelConnection(name: string, body: Record<string, unknown>): Promise<ConnectionTestOutcome> {
  const apiKey = typeof body.apiKey === 'string' ? body.apiKey.trim() : '';
  const baseUrl = typeof body.baseUrl === 'string' ? body.baseUrl.trim() : '';
  if (!apiKey) return { ok: false, message: { key: 'serviceErrors.missingKey' } };
  let url: URL;
  try { url = new URL(baseUrl); } catch { return { ok: false, message: { key: 'serviceErrors.invalidBaseUrl' } }; }
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || /[?#]/.test(baseUrl)) {
    return { ok: false, message: { key: 'serviceErrors.baseUrlFormat' } };
  }
  const start = Date.now();
  const model = typeof body.model === 'string' ? body.model.trim() : '';
  const response = model ? await apiFetch('/api/system/config', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...body, type: 'ai', modality: 'chat', model, baseUrl, apiKey }),
  }) : await requestChannelCatalog(body);
  const data = await response.json().catch(() => ({}));
  const ok = Boolean(response.ok && data.success && !data.isFallback);
  if (data.provider === 'sandai') {
    if (ok) return { ok, message: { key: 'serviceErrors.sandPassed' } };
    if (response.status === 401) return { ok, serviceName: name, message: { key: 'serviceErrors.sandInvalidKey' } };
    if (response.status === 403) return { ok, serviceName: name, message: { key: 'serviceErrors.sandAccessDenied' } };
  }
  if (ok && data.provider === 'fal') return {
    ok, queueUnverified: true,
    message: { key: data.credentialVerified === true ? 'serviceErrors.falRelayKeyVerified' : 'serviceErrors.falPassed' },
  };
  if (ok) return { ok, message: model
    ? { key: 'serviceErrors.connectionPassed', params: { name: `${name} · ${model}` } }
    : { key: 'serviceErrors.catalogPassed', params: { name, ms: Date.now() - start } } };
  return { ok, serviceName: name, message: describeServiceError({ ...data, message: data.warning, status: response.status }, 'serviceErrors.connectionFailed') };
}

async function testServiceConnection(name: string, body: Record<string, string>): Promise<ConnectionTestOutcome> {
  if (Object.values(body).some(value => !value.trim())) return { ok: false, message: { key: 'serviceErrors.credentials', params: { name } } };
  const response = await apiFetch('/api/system/config', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
  const data = await response.json().catch(() => ({}));
  const ok = Boolean(response.ok && data.success);
  return ok ? { ok, message: { key: 'serviceErrors.connectionPassed', params: { name } } }
    : { ok, serviceName: name, message: describeServiceError({ ...data, status: response.status }, 'serviceErrors.connectionFailed') };
}

export const testWanbangConnection = (key: string, secret: string) => testServiceConnection('万邦', {
  type: 'wanbang', wanbangKey: key.trim(), wanbangSecret: secret.trim(),
});

