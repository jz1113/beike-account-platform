import { gatewayHeaders, prepareTextRequest } from '@client/shared/api/modelRequests';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { afterEach,beforeEach,describe,expect,it,vi } from 'vitest';
import { getMultimodalClientOverrides,setClientGatewayApiKey,setClientGatewayBaseUrl } from '../gatewayClient';

const data = new Map<string, string>();
const storage = { getItem: (key: string) => data.get(key) ?? null, setItem: (key: string, value: string) => { data.set(key, value); }, removeItem: (key: string) => { data.delete(key); } };
beforeEach(() => {
  data.clear(); configureBrowserRuntime({ storage });
  vi.stubGlobal('window', { localStorage: storage }); vi.stubGlobal('localStorage', storage);
  setClientGatewayApiKey(undefined); setClientGatewayBaseUrl(undefined);
  data.set('ai_base_url', 'https://default.test'); data.set('ai_api_key', 'global');
});
afterEach(() => { configureBrowserRuntime({ storage: null }); vi.unstubAllGlobals(); });
const routed = (body: Record<string, unknown>, fallback = false) => JSON.parse(prepareTextRequest({ method: 'POST', body: JSON.stringify(body) }, { fallback }).body as string);

describe('text model request routing', () => {
  it.each(['gemini-4-argon', 'claude-5.5-haiku'])('retains an OpenAI channel URL and key while selecting %s native protocol', (model) => {
    data.set('custom_models', JSON.stringify([{ id: model, providerId: 'relay' }]));
    data.set('beike_api_providers_v2', JSON.stringify([{ id: 'relay', providerType: 'openai', baseUrl: 'https://relay.test/v1', apiKey: 'relay-key' }]));
    expect(getMultimodalClientOverrides(model)).toMatchObject({ customBaseUrl: 'https://relay.test/v1', customApiKey: 'relay-key', textProtocol: model.startsWith('gemini') ? 'gemini' : 'anthropic' });
  });
  it('does not clear Responses or insecure HTTP consent', () => {
    const result = routed({ model: 'gpt-6-sol', customBaseUrl: 'http://local.test', customApiKey: 'chosen-key', apiFormat: 'openai-responses', allowInsecureHttp: true });
    expect(result).toMatchObject({ apiFormat: 'openai-responses', allowInsecureHttp: true, customBaseUrl: 'http://local.test', customApiKey: 'chosen-key', textProtocol: 'openai' });
    data.set('custom_models', JSON.stringify([{ id: 'gpt-6-sol', apiTemplate: 'responses', customBaseUrl: 'https://relay.test', customApiKey: 'key' }]));
    expect(getMultimodalClientOverrides('gpt-6-sol')).toMatchObject({ apiFormat: 'openai-responses', textProtocol: 'openai' });
  });
  it('keeps explicitly supplied channel headers instead of injecting another channel into the body', () => {
    const result = prepareTextRequest({ method: 'POST',
      headers: { 'x-custom-base-url': 'https://chosen.test', 'x-custom-api-key': 'chosen' },
      body: JSON.stringify({ model: 'gemini-4-argon' }),
    });
    expect(JSON.parse(result!.body as string)).toMatchObject({ textProtocol: 'gemini' });
    expect(JSON.parse(result!.body as string)).not.toHaveProperty('customApiKey');
  });
  it('keeps the default Agent route when only the server has its credentials', () => {
    data.delete('ai_base_url');
    data.delete('ai_api_key');
    data.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'relay', modelId: 'gemini-custom', name: 'Relay', baseUrl: 'https://relay.test', apiKey: 'relay-key' },
      { id: 'global', modelId: 'gemini-custom', name: 'Default' },
    ]));
    const request = routed({ model: 'global' });
    expect(request.model).toBe('gemini-custom');
    expect(request.customBaseUrl).toBeUndefined();
    expect(request.customApiKey).toBeUndefined();
    expect(request.textProtocol).toBe('gemini');
    expect(routed({ model: 'relay' })).toMatchObject({
      model: 'gemini-custom', customBaseUrl: 'https://relay.test', customApiKey: 'relay-key',
    });
  });
  it('uses duplicate selection credentials before restoring the upstream ID', () => {
    data.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'a', modelId: 'gemini-4-argon', name: 'GPT', modality: 'chat', baseUrl: 'https://a.test', apiKey: 'a' },
      { id: 'b', modelId: 'gemini-4-argon', name: 'GPT', modality: 'chat', baseUrl: 'https://b.test', apiKey: 'b', textProtocol: 'openai' },
    ]));
    expect(routed({ model: 'b', prompt: 'hello' })).toMatchObject({ model: 'gemini-4-argon', customBaseUrl: 'https://b.test', customApiKey: 'b', textProtocol: 'openai' });
  });
  it('opts into saved fallback order explicitly', () => {
    data.set('custom_models', JSON.stringify([{ id: 'gpt-6.2-sol' }, { id: 'gemini-4-neon' }]));
    const body = { model: 'gpt-6.2-sol' };
    expect(routed(body)).not.toHaveProperty('fallbackOrder');
    expect(routed(body, true).fallbackOrder).toContain('gpt-6.2-sol');
  });
  it('preserves fallbackOrder on the primary gateway while clearing it for foreign channels', () => {
    expect(routed({
      model: 'gpt-6-luna',
      fallbackOrder: ['gpt-6-luna', 'gemini-3.8-flash'],
    })).toMatchObject({
      customBaseUrl: 'https://default.test',
      customApiKey: 'global',
      fallbackOrder: ['gpt-6-luna', 'gemini-3.8-flash'],
    });
    expect(routed({
      model: 'gpt-6-luna',
      customBaseUrl: 'https://foreign-relay.test',
      customApiKey: 'foreign-key',
      fallbackOrder: ['gpt-6-luna', 'gemini-3.8-flash'],
    }).fallbackOrder).toEqual([]);
  });
  it('strips cloud: prefix and omits global BYOK headers on platform_only requests', () => {
    setPlatformRelayCatalog([
      {
        modelId: 'gpt-6-luna',
        name: 'GPT-6 Luna',
        vendor: 'openai',
        modality: 'multimodal',
        billing: 'token',
        unit: 'million_tokens',
        points: 0,
        priceInPoints: 15,
        priceOutPoints: 60,
        protocols: ['openai'],
      },
    ]);
    try {
      const prepared = prepareTextRequest({
        method: 'POST',
        body: JSON.stringify({ model: 'cloud:gpt-6-luna', fallbackOrder: ['gpt-6-luna'] }),
      })!;
      const body = JSON.parse(prepared.body as string);
      expect(body).toMatchObject({
        model: 'gpt-6-luna',
        customBaseUrl: '',
        customApiKey: '',
        fallbackOrder: [],
      });
      const headers = gatewayHeaders(prepared.headers);
      expect(headers.get('x-relay-mode')).toBe('platform_only');
      expect(headers.get('x-custom-base-url')).toBeNull();
      expect(headers.get('x-custom-api-key')).toBeNull();

      const byokPrepared = prepareTextRequest({
        method: 'POST',
        body: JSON.stringify({ model: 'gpt-6-luna' }),
      })!;
      const byokHeaders = gatewayHeaders(byokPrepared.headers);
      expect(byokHeaders.get('x-relay-mode')).toBe('byok_only');
      expect(byokHeaders.get('x-custom-api-key')).toBe('global');
    } finally {
      setPlatformRelayCatalog([]);
    }
  });
});
