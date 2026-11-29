import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { selectedTextModel } from '@client/shared/models/modelSelection';
import { resolveModalityModelRoute, type StoredModalityModelItem } from '@client/shared/models/modalityPreferences';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import {
  getGatewayClientBaseUrl, getGatewayClientHeaders, getModelCredentials, getMultimodalClientOverrides,
  setClientGatewayApiKey, setClientGatewayBaseUrl, setRelayPreference,
  shouldPreferPlatformRelay, syncPlatformRelaySession,
} from './gatewayClient';

const memory = new Map<string, string>();
const storage = {
  getItem: (key: string) => memory.get(key) ?? null,
  setItem: (key: string, value: string) => { memory.set(key, value); },
  removeItem: (key: string) => { memory.delete(key); },
};
const compatible = { id: 'compatible', providerType: 'openai', baseUrl: 'https://compatible.example/v1', apiKey: 'fixture-compatible' };
const native = { id: 'native', providerType: 'gemini', baseUrl: 'https://native.example', apiKey: 'fixture-native' };

beforeEach(() => {
  memory.clear();
  configureBrowserRuntime({ storage });
  vi.stubGlobal('localStorage', storage);
  vi.stubGlobal('window', { localStorage: storage });
  setClientGatewayApiKey(undefined);
  setClientGatewayBaseUrl(undefined);
  syncPlatformRelaySession(false);
  memory.set('ai_base_url', 'https://global.example');
  memory.set('ai_api_key', 'fixture-global');
  memory.set('beike_api_providers_v2', JSON.stringify([compatible, native]));
});
afterEach(() => {
  setClientGatewayApiKey(undefined);
  setClientGatewayBaseUrl(undefined);
  syncPlatformRelaySession(false);
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

function saveChat(items: Array<Partial<StoredModalityModelItem> & Pick<StoredModalityModelItem, 'id' | 'modelId'>>) {
  memory.set('beike_modality_models_v1_chat', JSON.stringify(items.map((item) => ({ name: item.id, modality: 'chat', isCustom: true, ...item }))));
}

it('carries a Unicode image template through a Fetch header and preserves legacy ASCII JSON', () => {
  memory.set('custom_models', JSON.stringify([{ id: 'fixture-image', providerId: 'fixture-template' }]));
  for (const status of ['done', '完成🎨']) {
    const template = { poll: { successValues: [status] } };
    memory.set('beike_api_providers_v2', JSON.stringify([{ id: 'fixture-template', providerType: 'template', requestTemplate: template }]));
    const value = new Headers(getGatewayClientHeaders('fixture-image', 'image')).get('x-request-template');
    if (status === 'done') {
      expect(value).toBe(JSON.stringify(template));
    } else {
      expect(value).toMatch(/^base64\./);
      const bytes = Uint8Array.from(atob(value!.slice('base64.'.length)), (char) => char.charCodeAt(0));
      expect(JSON.parse(new TextDecoder().decode(bytes))).toEqual(template);
    }
  }
});

describe('configured text model gateway routes', () => {
  it.each(['chosen-entry', 'gemini-custom'])('keeps synced selection %s ahead of a legacy entry with the same upstream ID', (selection) => {
    saveChat([{ id: 'chosen-entry', modelId: 'gemini-custom', channelId: compatible.id, textProtocol: 'auto' }]);
    memory.set('custom_models', JSON.stringify([
      { id: 'gemini-custom', routeId: 'legacy-entry', customBaseUrl: 'https://legacy.example', customApiKey: 'fixture-legacy', apiTemplate: 'gemini' },
      { id: 'stale-upstream', routeId: 'chosen-entry', customBaseUrl: 'https://stale-entry.example', customApiKey: 'fixture-stale', apiTemplate: 'anthropic' },
    ]));

    expect(selectedTextModel(selection).modelId).toBe('gemini-custom');
    expect(getMultimodalClientOverrides(selection)).toMatchObject({
      customBaseUrl: compatible.baseUrl, customApiKey: compatible.apiKey, textProtocol: 'gemini',
    });
    expect(getGatewayClientHeaders(selection)).toMatchObject({
      'x-custom-base-url': compatible.baseUrl, 'x-custom-api-key': compatible.apiKey,
    });
  });

  it('keeps duplicate upstream models on their individually selected channels and protocols', () => {
    saveChat([
      { id: 'compatible-entry', modelId: 'gemini-custom', channelId: compatible.id, textProtocol: 'openai' },
      { id: 'native-entry', modelId: 'gemini-custom', channelId: native.id },
    ]);
    for (const [selection, provider, protocol] of [
      ['compatible-entry', compatible, 'openai'], ['native-entry', native, 'gemini'],
    ] as const) {
      const route = resolveModalityModelRoute('chat', selection);
      expect(selectedTextModel(selection).modelId).toBe(route.modelId);
      expect(getMultimodalClientOverrides(selection)).toMatchObject({
        customBaseUrl: provider.baseUrl, customApiKey: provider.apiKey, textProtocol: protocol,
      });
      expect(getModelCredentials(selection)).toMatchObject({ baseUrl: route.baseUrl, apiKey: route.apiKey });
    }
  });

  it.each([undefined, 'auto'] as const)('uses the native model transport when the model protocol is %s', (textProtocol) => {
    saveChat([{ id: 'entry', modelId: 'claude-custom', channelId: compatible.id, textProtocol }]);
    expect(getMultimodalClientOverrides('entry').textProtocol).toBe('anthropic');
  });

  it.each(['openai', 'gemini', 'anthropic'] as const)('retains an explicit %s model override over the channel protocol', (textProtocol) => {
    saveChat([{ id: 'entry', modelId: 'gemini-custom', channelId: compatible.id, textProtocol }]);
    expect(getMultimodalClientOverrides('entry')).toMatchObject({
      customBaseUrl: compatible.baseUrl, customApiKey: compatible.apiKey, textProtocol,
    });
  });

  it('retains model-specific base and credentials without inheriting a legacy route', () => {
    saveChat([{ id: 'own-entry', modelId: 'gpt-custom', channelId: compatible.id,
      baseUrl: 'https://model.example/v1', apiKey: 'fixture-model', textProtocol: 'openai' }]);
    memory.set('custom_models', JSON.stringify([{ id: 'gpt-custom', customBaseUrl: 'https://legacy.example', customApiKey: 'fixture-legacy' }]));
    expect(getMultimodalClientOverrides('gpt-custom')).toMatchObject({
      customBaseUrl: 'https://model.example/v1', customApiKey: 'fixture-model', textProtocol: 'openai',
    });
  });

  it('keeps a synced global-channel choice and respects explicitly cleared runtime credentials', () => {
    saveChat([{ id: 'global-entry', modelId: 'gpt-custom', channelId: '' }]);
    memory.set('custom_models', JSON.stringify([{ id: 'gpt-custom', customBaseUrl: 'https://legacy.example', customApiKey: 'fixture-legacy' }]));
    setClientGatewayBaseUrl('https://runtime.example');
    setClientGatewayApiKey('fixture-runtime');
    expect(getMultimodalClientOverrides('gpt-custom')).toMatchObject({
      customBaseUrl: 'https://runtime.example', customApiKey: 'fixture-runtime', textProtocol: 'openai',
    });
    setClientGatewayApiKey(null);
    expect(getMultimodalClientOverrides('gpt-custom').customApiKey).toBeUndefined();
    expect(getGatewayClientHeaders('gpt-custom')['x-custom-api-key']).toBeUndefined();
  });

  it('preserves a configured Responses template while restoring the upstream model ID', () => {
    saveChat([{ id: 'response-entry', modelId: 'gpt-custom', channelId: compatible.id, apiTemplate: 'responses' }]);
    memory.set('custom_models', JSON.stringify([{ id: 'gpt-custom', customBaseUrl: 'https://legacy.example', customApiKey: 'fixture-legacy', apiTemplate: 'anthropic' }]));
    expect(selectedTextModel('response-entry')).toMatchObject({ modelId: 'gpt-custom', apiTemplate: 'responses' });
    expect(getMultimodalClientOverrides('response-entry')).toMatchObject({
      customBaseUrl: compatible.baseUrl, customApiKey: compatible.apiKey, apiFormat: 'openai-responses', textProtocol: 'openai',
    });
  });

  it('supports older configured chat items that predate the modality field', () => {
    memory.set('beike_modality_models_v1_chat', JSON.stringify([{ id: 'older-entry', name: 'Older', modelId: 'gemini-custom', channelId: compatible.id }]));
    expect(getMultimodalClientOverrides('older-entry')).toMatchObject({ customBaseUrl: compatible.baseUrl, textProtocol: 'gemini' });
  });
});

describe('legacy and official text routes remain available', () => {
  it('uses a legacy route ID before another legacy row with a colliding upstream ID', () => {
    memory.set('custom_models', JSON.stringify([
      { id: 'chosen-route', routeId: 'other-route', customBaseUrl: 'https://other.example', customApiKey: 'fixture-other' },
      { id: 'claude-selected', routeId: 'chosen-route', customBaseUrl: 'https://chosen.example', customApiKey: 'fixture-chosen', textProtocol: 'anthropic' },
    ]));
    expect(selectedTextModel('chosen-route').modelId).toBe('claude-selected');
    expect(getMultimodalClientOverrides('chosen-route')).toMatchObject({
      customBaseUrl: 'https://chosen.example', customApiKey: 'fixture-chosen', textProtocol: 'anthropic',
    });
  });

  it('keeps legacy native protocol inference when there is no matching synced chat item', () => {
    saveChat([{ id: 'unrelated', modelId: 'gpt-unrelated', channelId: compatible.id }]);
    memory.set('custom_models', JSON.stringify([{ id: 'claude-legacy', providerId: compatible.id }]));
    expect(getMultimodalClientOverrides('claude-legacy')).toMatchObject({
      customBaseUrl: compatible.baseUrl, customApiKey: compatible.apiKey, textProtocol: 'anthropic',
    });
  });

  it('retains official DeepSeek routing and credentials', () => {
    memory.set('deepseek_api_key', 'fixture-deepseek');
    expect(selectedTextModel('deepseek-official:deepseek-flash').modelId).toBe('deepseek-flash');
    expect(getMultimodalClientOverrides('deepseek-official:deepseek-flash')).toMatchObject({
      customBaseUrl: 'https://api.deepseek.com', customApiKey: 'fixture-deepseek', textProtocol: 'openai',
    });
  });

  it('retains official Responses routing and saved HTTP consent', () => {
    memory.set('openai_responses_enabled', 'true');
    memory.set('openai_api_key', 'fixture-openai');
    memory.set('openai_base_url', 'http://responses.example');
    memory.set('openai_insecure_http_consent_url', 'http://responses.example');
    expect(selectedTextModel('openai-responses:gpt-custom').modelId).toBe('gpt-custom');
    expect(getMultimodalClientOverrides('openai-responses:gpt-custom')).toMatchObject({
      customBaseUrl: 'http://responses.example', customApiKey: 'fixture-openai', textProtocol: 'openai',
      apiFormat: 'openai-responses', allowInsecureHttp: true,
    });
  });

  it('defaults official OpenAI host to Responses API and allows switching back to Chat Completions', () => {
    memory.set('beike_api_providers_v2', JSON.stringify([
      { id: 'openai_official', name: 'OpenAI 官方', providerType: 'openai', baseUrl: 'https://api.openai.com', apiKey: 'sk-official' },
    ]));
    saveChat([
      { id: 'official-gpt', modelId: 'gpt-5.4', channelId: 'openai_official' },
      { id: 'official-chat-override', modelId: 'gpt-5.4', channelId: 'openai_official', apiTemplate: 'chat_completions' },
    ]);
    expect(getMultimodalClientOverrides('official-gpt')).toMatchObject({
      customBaseUrl: 'https://api.openai.com',
      customApiKey: 'sk-official',
      textProtocol: 'openai',
      apiFormat: 'openai-responses',
    });
    expect(getMultimodalClientOverrides('official-chat-override').apiFormat).toBe('chat-completions');

    memory.set('beike_api_providers_v2', JSON.stringify([
      { id: 'openai_official', name: 'OpenAI 官方', providerType: 'openai', baseUrl: 'https://api.openai.com', apiKey: 'sk-official', apiTemplate: 'chat_completions' },
    ]));
    expect(getMultimodalClientOverrides('official-gpt').apiFormat).toBe('chat-completions');

    saveChat([
      { id: 'official-model-responses', modelId: 'gpt-5.4', channelId: 'openai_official', apiTemplate: 'responses' },
    ]);
    expect(getMultimodalClientOverrides('official-model-responses').apiFormat).toBe('openai-responses');
  });
});


describe('qwen image credentials', () => {
  it('uses the saved Qianwen provider when the model has no gateway of its own', () => {
    memory.set('ai_base_url', 'https://ai.comfly.org');
    memory.set('ai_api_key', 'global-key');
    memory.set('beike_api_providers_v2', JSON.stringify([
      { id: 'qianwen_platform', providerType: 'dashscope', baseUrl: 'https://maas.qianwenaiapi.com', apiKey: 'qwen-key' },
    ]));
    expect(getModelCredentials('qwen-image-3.0-pro')).toMatchObject({
      baseUrl: 'https://maas.qianwenaiapi.com',
      apiKey: 'qwen-key',
      protocol: 'dashscope',
    });
    const headers = getGatewayClientHeaders('qwen-image-3.0-pro');
    expect(headers['x-custom-base-url']).toBe('https://maas.qianwenaiapi.com');
    expect(headers['x-custom-api-key']).toBe('qwen-key');
    expect(headers['x-custom-protocol']).toBe('dashscope');
  });

  it('keeps an explicitly bound gateway and leaves qwen-image-max on the global gateway', () => {
    memory.set('beike_api_providers_v2', JSON.stringify([
      { id: 'qianwen_platform', providerType: 'dashscope', baseUrl: 'https://maas.qianwenaiapi.com', apiKey: 'qwen-key' },
      { id: 'comfly', providerType: 'openai', baseUrl: 'https://ai.comfly.org', apiKey: 'comfly-key' },
    ]));
    memory.set('custom_models', JSON.stringify([
      { id: 'qwen-image-3.0-pro', providerId: 'comfly' },
    ]));
    expect(getModelCredentials('qwen-image-3.0-pro').baseUrl).toBe('https://ai.comfly.org');
    expect(getModelCredentials('qwen-image-max')).toEqual({});
    expect(getModelCredentials('qwen-image')).toEqual({});
    expect(getModelCredentials('qwen-image-edit')).toEqual({});
  });
});

describe('platform relay route preference', () => {
  it('allows openai and deepseek routes without local BYOK keys when unified platform relay is active', () => {
    expect(shouldPreferPlatformRelay()).toBe(false);
    expect(() => getMultimodalClientOverrides('openai-responses:gpt-6-luna')).toThrow();

    syncPlatformRelaySession(true);
    expect(shouldPreferPlatformRelay()).toBe(true);
    expect(getMultimodalClientOverrides('openai-responses:gpt-6-luna')).toEqual({
      textProtocol: 'openai',
      apiFormat: 'openai-responses',
    });
    expect(getMultimodalClientOverrides('deepseek-official:deepseek-flash')).toEqual({
      textProtocol: 'openai',
    });

    setRelayPreference('byok_first');
    expect(shouldPreferPlatformRelay()).toBe(false);
    expect(() => getMultimodalClientOverrides('openai-responses:gpt-6-luna')).toThrow();
  });

  it('strictly isolates cloud: 云图 routes (platform_only) from explicit BYOK routes (byok_only)', () => {
    memory.set('ai_base_url', 'https://byok-global.example/v1');
    memory.set('ai_api_key', 'sk-byok-global');
    memory.set('beike_api_providers_v2', JSON.stringify([
      { id: 'openai_official', name: 'OpenAI 官方', baseUrl: 'https://api.openai.com/v1', apiKey: 'sk-official', providerType: 'openai', enabled: true },
    ]));
    memory.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'official-luna', modelId: 'gpt-6-luna', modality: 'chat', channelId: 'openai_official' },
    ]));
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
      {
        modelId: 'gemini-omni-1.2-flash',
        name: 'Omni Flash',
        vendor: 'google',
        modality: 'video',
        billing: 'unit',
        unit: 'second',
        points: 2,
        priceInPoints: 0,
        priceOutPoints: 0,
        protocols: ['fal'],
      },
    ]);
    try {
      expect(getModelCredentials('cloud:gpt-6-luna')).toEqual({});
      expect(getGatewayClientHeaders('cloud:gpt-6-luna')).toEqual({ 'x-relay-mode': 'platform_only' });
      expect(getMultimodalClientOverrides('cloud:gpt-6-luna')).toEqual({ textProtocol: 'openai' });
      expect(getGatewayClientBaseUrl('cloud:gpt-6-luna')).toBeUndefined();
      expect(getGatewayClientBaseUrl('cloud:gemini-omni-1.2-flash')).toBe('https://queue.fal.run');

      expect(getGatewayClientHeaders('official-luna')).toMatchObject({
        'x-relay-mode': 'byok_only',
        'x-custom-base-url': 'https://api.openai.com/v1',
        'x-custom-api-key': 'sk-official',
      });
    } finally {
      setPlatformRelayCatalog([]);
    }
  });
});
