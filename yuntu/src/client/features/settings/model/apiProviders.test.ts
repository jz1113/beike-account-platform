import { commitProviderConfig,loadStoredProviders } from '@client/features/settings/api/providerPreferences';
import { API_PROVIDERS_STORAGE_KEY,API_REMOVED_PROVIDERS_KEY,catalogRequestProtocol,DEFAULT_PROVIDERS,sameProviderRoute,type ApiProvider } from '@client/features/settings/model/apiProviders';
import { clearCredentialMemoryCache,credentialGet } from '@client/shared/api/credentialClient';
import { getGatewayClientOverrides,setClientGatewayApiKey,setClientGatewayBaseUrl } from '@client/shared/api/gatewayClient';
import { afterEach,beforeEach,describe,expect,it,vi } from 'vitest';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { gatewayHeaders } from '@client/shared/api/modelRequests';
import { getGatewayClientHeaders } from '@client/shared/api/gatewayClient';
import { modalityPickerSelections } from '@client/shared/models/modalityPreferences';
import { backfillQianwenImagePresets } from '../application/providerModelPresets';
import { discoverProviderModels, testModelConnection } from '../api/providerConnection';
import { parseCurl,qwenAsyncPreset,qwenSyncPreset } from './curlTemplate';

const fetch = vi.hoisted(() => vi.fn());
vi.mock('@client/shared/api/apiClient', () => ({ apiFetch: fetch }));

const store = new Map<string, string>();
const storage = {
  getItem: (key: string) => store.get(key) ?? null,
  setItem: (key: string, value: string) => { store.set(key, String(value)); },
  removeItem: (key: string) => { store.delete(key); },
};

function provider(partial: Pick<ApiProvider, 'id' | 'name' | 'baseUrl'> & Partial<ApiProvider>): ApiProvider {
  return {
    providerType: 'openai',
    apiKey: '',
    enabled: true,
    isRemovable: true,
    ...partial,
  };
}

describe('loadStoredProviders', () => {
  beforeEach(() => {
    store.clear();
    vi.stubGlobal('localStorage', storage);
    vi.stubGlobal('window', { localStorage: storage });
  });

  it('ships fixed built-in providers with empty keys when nothing is stored', () => {
    expect(DEFAULT_PROVIDERS.map(item => item.id)).toEqual([
      'comfly_gateway',
      'fal_official',
      'soonstudio',
      'openai_official',
      'qianwen_platform',
      'moark',
      'mita',
      'sandai',
    ]);
    for (const item of DEFAULT_PROVIDERS) {
      expect(item.isRemovable).toBe(false);
      expect(item.apiKey).toBe('');
    }
    expect(loadStoredProviders().map(item => item.id)).toEqual([
      'comfly_gateway',
      'fal_official',
      'soonstudio',
      'openai_official',
      'qianwen_platform',
      'moark',
      'mita',
      'sandai',
    ]);
  });

  it('drops untouched retired providers and restores fixed providers even if previously tombstoned', () => {
    store.set(API_REMOVED_PROVIDERS_KEY, JSON.stringify(['openai_official', 'qianwen_platform', 'mita', 'sandai']));
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      provider({ id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org' }),
      provider({ id: 'deepseek_official', name: 'DeepSeek', baseUrl: 'https://api.deepseek.com', apiKey: '   ' }),
      provider({ id: 'qianwen_platform', name: '千问 AI 平台', baseUrl: 'https://maas.qianwenaiapi.com', providerType: 'dashscope' }),
      provider({ id: 'gpt_best_gateway', name: 'gpt-best 网关', baseUrl: 'https://api.gpt-best.com' }),
    ]));

    expect(loadStoredProviders().map(item => item.id)).toEqual([
      'comfly_gateway',
      'fal_official',
      'soonstudio',
      'openai_official',
      'qianwen_platform',
      'moark',
      'mita',
      'sandai',
    ]);
    expect(JSON.parse(store.get(API_REMOVED_PROVIDERS_KEY) || '[]')).toEqual(
      expect.arrayContaining(['deepseek_official', 'qianwen_platform', 'gpt_best_gateway']),
    );
    expect(JSON.parse(store.get(API_PROVIDERS_STORAGE_KEY) || '[]').map((item: ApiProvider) => item.id)).toEqual([
      'comfly_gateway',
      'fal_official',
      'soonstudio',
      'openai_official',
      'qianwen_platform',
      'moark',
      'mita',
      'sandai',
    ]);
  });

  it('renames the saved Qwen channel while keeping its route, key and enabled status', () => {
    const saved = provider({
      id: 'qianwen_platform', name: '千问 AI 平台', providerType: 'dashscope',
      baseUrl: 'https://dashscope.aliyuncs.com', apiKey: 'test-qwen', enabled: false,
    });
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([saved]));
    store.set(API_REMOVED_PROVIDERS_KEY, JSON.stringify(['qianwen_platform']));

    const qwen = loadStoredProviders().find(item => item.id === saved.id);
    expect(qwen).toMatchObject({ ...saved, name: '千问创作', isRemovable: false, catalogPath: '/compatible-mode/v1/models' });
  });

  it('reuses a manually added DashScope route for the original Qwen endpoint', () => {
    const saved = provider({
      id: 'provider_qwen', name: '千问创作', providerType: 'dashscope',
      baseUrl: 'https://maas.qianwenaiapi.com/compatible-mode/v1', apiKey: 'test-qwen',
    });
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([saved]));

    const loaded = loadStoredProviders();
    expect(loaded.some(item => item.id === 'qianwen_platform')).toBe(false);
    expect(loaded.find(item => item.id === saved.id)).toMatchObject({ ...saved, isRemovable: false });
  });

  it('keeps a retired built-in provider that has a key or a changed address alongside fixed defaults', () => {
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      provider({ id: 'openai_official', name: 'OpenAI', baseUrl: 'https://api.openai.com', apiKey: 'sk-live' }),
      provider({ id: 'deepseek_official', name: 'DeepSeek', baseUrl: 'https://proxy.example/deepseek' }),
    ]));

    const loaded = loadStoredProviders();
    expect(loaded.map(item => item.id)).toEqual([
      'comfly_gateway',
      'fal_official',
      'soonstudio',
      'openai_official',
      'qianwen_platform',
      'moark',
      'mita',
      'sandai',
      'deepseek_official',
    ]);
    expect(loaded.find(item => item.id === 'openai_official')).toMatchObject({ apiKey: 'sk-live', providerType: 'openai', isRemovable: false });
    expect(store.has(API_REMOVED_PROVIDERS_KEY)).toBe(false);
  });

  it('adopts existing manual Fal / SoonStudio / OpenAI entries without duplicating fixed slots', () => {
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      provider({ id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://ai.comfly.org', apiKey: 'sk-c' }),
      provider({ id: 'provider_1', name: 'Fal', providerType: 'fal', baseUrl: 'https://queue.fal.run', apiKey: 'fal-k', isCustom: true }),
      provider({ id: 'provider_2', name: 'Soon studio', providerType: 'openai', baseUrl: 'https://api.soonstudio.ai', apiKey: 'soon-k', isCustom: true }),
      provider({ id: 'provider_3', name: 'Openai', providerType: 'openai', baseUrl: 'https://api.openai.com', apiKey: 'oa-k', isCustom: true }),
    ]));

    const loaded = loadStoredProviders();
    expect(loaded.map(item => item.id)).toEqual(['comfly_gateway', 'provider_1', 'provider_2', 'provider_3', 'qianwen_platform', 'moark', 'mita', 'sandai']);
    expect(loaded.slice(0, 4).every(item => item.isRemovable === false)).toBe(true);
    expect(loaded.find(item => item.id === 'provider_1')?.apiKey).toBe('fal-k');
    expect(loaded.find(item => item.id === 'provider_2')?.apiKey).toBe('soon-k');
    expect(loaded.find(item => item.id === 'provider_3')?.apiKey).toBe('oa-k');
    expect(loaded.find(item => item.id === 'mita')?.apiKey).toBe('');
  });

  it('reuses the same OpenAI route without merging separate accounts or protocols', () => {
    const first = provider({id:'one',name:'渠道一',baseUrl:'https://example.test/v1',apiKey:'test-one'});
    const other = {...first, baseUrl:'https://example.test/'};
    expect(sameProviderRoute(first,other)).toBe(true);
    expect(sameProviderRoute(first,{...other,apiKey:'test-two'})).toBe(false);
    expect(sameProviderRoute(first,{...other,providerType:'anthropic'})).toBe(false);
  });

  it('keeps providers the user added', () => {
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      provider({ id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org' }),
      provider({ id: 'provider_custom', name: '自建中转', baseUrl: 'https://relay.example', apiKey: 'sk-custom', isCustom: true }),
    ]));

    expect(loadStoredProviders().map(item => item.id)).toEqual([
      'comfly_gateway',
      'fal_official',
      'soonstudio',
      'openai_official',
      'qianwen_platform',
      'moark',
      'mita',
      'sandai',
      'provider_custom',
    ]);
  });
});

describe('explicit model catalog transport', () => {
  beforeEach(() => {
    fetch.mockReset();
    fetch.mockResolvedValue({ ok: true, json: async () => ({ success: true }) });
  });
  it('keeps native protocol intent on relay URLs and uses OpenAI for default/compatible catalogs', () => {
    expect(catalogRequestProtocol('gemini')).toEqual({ catalogProtocol: 'gemini', providerType: 'gemini' });
    expect(catalogRequestProtocol('anthropic')).toEqual({ catalogProtocol: 'anthropic', providerType: 'anthropic' });
    expect(catalogRequestProtocol()).toEqual({ catalogProtocol: 'openai', providerType: 'openai' });
    expect(catalogRequestProtocol('dashscope')).toEqual({ catalogProtocol: 'openai', providerType: 'dashscope' });
    expect(catalogRequestProtocol('custom', 'gemini')).toEqual({ catalogProtocol: 'gemini', providerType: 'custom' });
  });
  it.each(['gemini', 'anthropic', 'openai'])('sends %s directory probes with explicit catalog metadata', async providerType => {
    await testModelConnection('Relay', { providerType, baseUrl: 'https://relay.example/v1', apiKey: 'test-key' });
    expect(fetch).toHaveBeenCalledExactlyOnceWith('/api/system/models/fetch', expect.objectContaining({ method: 'POST' }));
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({ providerType, catalogProtocol: providerType, baseUrl: 'https://relay.example/v1', apiKey: 'test-key', isPing: true, strict: true });
  });
  it('preserves an explicit native catalog protocol on a custom relay', async () => {
    await testModelConnection('Custom relay', { providerType: 'custom', catalogProtocol: 'gemini', baseUrl: 'https://relay.example', apiKey: 'test-key' });
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({ providerType: 'custom', catalogProtocol: 'gemini', isPing: true, strict: true });
  });
  it('supports legacy provider fields without converting catalog checks to billable text generation', async () => {
    await testModelConnection('Claude relay', { provider: 'anthropic', baseUrl: 'https://relay.example', apiKey: 'test-key' });
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({ provider: 'anthropic', providerType: 'anthropic', catalogProtocol: 'anthropic' });
    expect(fetch.mock.calls[0][0]).toBe('/api/system/models/fetch');
  });
  it('does not expose a fallback catalog for import', async () => {
    fetch.mockResolvedValue({ ok: true, json: async () => ({ success: true, isFallback: true, models: [{ id: 'fallback' }] }) });
    const soon = DEFAULT_PROVIDERS.find(item => item.id === 'soonstudio')!;
    await expect(discoverProviderModels({ ...soon, apiKey: 'fixture' }, new AbortController().signal))
      .rejects.toMatchObject({ localized: { key: 'serviceErrors.catalogUnavailable' } });
  });
  it('rejects a blank probe address and sends only the selected channel pair', async () => {
    setClientGatewayBaseUrl('https://global.example');
    setClientGatewayApiKey('global-fixture');
    try {
      await expect(testModelConnection('Moark', { provider: 'openai', baseUrl: ' ', apiKey: 'fixture-moark' }))
        .resolves.toMatchObject({ ok: false });
      expect(fetch).not.toHaveBeenCalled();
      await testModelConnection('Moark', { provider: 'openai', baseUrl: 'https://api.moark.com', apiKey: 'fixture-moark' });
      const { body, headers } = fetch.mock.calls[0][1];
      expect(JSON.parse(body)).toMatchObject({ baseUrl: 'https://api.moark.com', apiKey: 'fixture-moark' });
      expect(new Headers(headers).has('x-custom-api-key')).toBe(false);
      expect(new Headers(headers).has('x-custom-base-url')).toBe(false);
    } finally {
      setClientGatewayBaseUrl(undefined);
      setClientGatewayApiKey(undefined);
    }
  });
});

describe('commitProviderConfig', () => {
  let failKey = '';
  const commitStorage = {
    getItem: (key: string) => store.get(key) ?? null,
    setItem: (key: string, value: string) => {
      if (key === failKey) { failKey = ''; throw new Error('quota'); }
      store.set(key, value);
    },
    removeItem: (key: string) => { store.delete(key); },
  };
  const original: ApiProvider = { id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://old.example', apiKey: 'old-key', providerType: 'openai', enabled: true, isRemovable: true };
  const changed = { ...original, baseUrl: 'https://new.example', apiKey: 'new-key' };
  beforeEach(() => {
    store.clear(); failKey = ''; clearCredentialMemoryCache();
    vi.stubGlobal('localStorage', commitStorage);
    vi.stubGlobal('window', { localStorage: commitStorage, dispatchEvent: vi.fn() });
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([original]));
    store.set('ai_base_url', original.baseUrl); store.set('ai_api_key', original.apiKey);
    store.set('beike_modality_global_config_v1', JSON.stringify({ baseUrl: original.baseUrl, apiKey: original.apiKey, baseUrlHistory: [], apiKeyHistory: [] }));
    store.set('custom_models', JSON.stringify([{ id: 'custom', providerId: original.id, customBaseUrl: original.baseUrl, customApiKey: original.apiKey }]));
    store.set('beike_modality_models_v1_image', JSON.stringify([
      { id: 'inherited', channelId: original.id, modelId: 'gpt-image-2', baseUrl: original.baseUrl, apiKey: original.apiKey },
      { id: 'owned', channelId: original.id, modelId: 'owned', baseUrl: 'https://owned.example', apiKey: 'own-key' },
    ]));
    setClientGatewayBaseUrl(original.baseUrl); setClientGatewayApiKey(original.apiKey);
  });
  afterEach(() => { setClientGatewayBaseUrl(undefined); setClientGatewayApiKey(undefined); clearCredentialMemoryCache(); vi.unstubAllGlobals(); });

  it('upgrades Qianwen image routes once and preserves manual labels and intentional deletions', () => {
    configureBrowserRuntime({ storage: commitStorage });
    try {
      const qwen = { ...DEFAULT_PROVIDERS.find(item => item.id === 'qianwen_platform')!, apiKey: 'fixture-qwen' };
      store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([original, qwen]));
      const key = 'beike_modality_models_v1_image';
      const saved = { id: 'manual', modelId: 'qwen-image-3.0-pro', name: 'My default', modality: 'image', channelId: qwen.id, isDefault: true, isCustom: true };
      const existing = JSON.parse(store.get(key)!);
      store.set(key, JSON.stringify([...existing, saved]));

      backfillQianwenImagePresets();
      const routes = JSON.parse(store.get(key)!);
      expect(routes.slice(0, existing.length + 1)).toEqual([...existing, saved]);
      const options = modalityPickerSelections('image')!.filter(item => item.provider === qwen.name);
      expect(options.map(item => item.modelId).sort()).toEqual([
        'qwen-image-3.0', 'qwen-image-3.0-pro',
      ]);
      for (const item of options) {
        expect(getGatewayClientHeaders(item.entryId, 'image')).toMatchObject({
          'x-custom-base-url': qwen.baseUrl, 'x-custom-api-key': qwen.apiKey, 'x-custom-protocol': 'dashscope',
        });
      }

      const afterRemoval = routes.filter((item: { modelId: string }) => item.modelId !== 'qwen-image-3.0');
      store.set(key, JSON.stringify(afterRemoval));
      backfillQianwenImagePresets();
      commitProviderConfig({ ...qwen, apiKey: 'fixture-rotated' }, qwen);
      expect(JSON.parse(store.get(key)!)).toEqual(afterRemoval);
    } finally {
      configureBrowserRuntime({ storage: null });
    }
  });

  it('binds all seven Moark models with exact upstream IDs and preserves existing routes', () => {
    configureBrowserRuntime({ storage: commitStorage });
    try {
      const previous = loadStoredProviders().find(item => item.id === 'moark')!;
      const saved = { ...previous, apiKey: 'fixture-moark-key' };
      const presets = {
        chat: ['DeepSeek-V4.1-Flash-1017', 'kimi-k3.1-pro', 'qwen3.8-max', 'GLM-5.3'],
        image: ['minimax-h3-image'],
        video: ['MiniMax-H3', 'wan3.0-video'],
      } as const;
      store.set('custom_models', JSON.stringify([{ id: 'glm-5.3', channel: 'comfly', isMultimodal: true }]));
      commitProviderConfig(saved, previous);
      commitProviderConfig(saved, saved);
      for (const kind of ['chat', 'image', 'video'] as const) {
        const choices = modalityPickerSelections(kind)!;
        const moark = choices.filter(item => item.provider === '模力方舟');
        expect(moark.map(item => item.modelId).sort()).toEqual([...presets[kind]].sort());
        for (const item of moark) {
          const headers = getGatewayClientHeaders(item.entryId, kind === 'image' ? 'image' : undefined);
          expect(headers['x-custom-api-key']).toBe(saved.apiKey);
          expect(headers['x-custom-base-url']).toBe(previous.baseUrl);
        }
      }
      expect(modalityPickerSelections('chat')?.some(item => item.modelId === 'glm-5.3' && item.provider !== '模力方舟')).toBe(true);
      expect(modalityPickerSelections('image')?.some(item => item.modelId === 'gpt-image-2')).toBe(true);
    } finally {
      configureBrowserRuntime({ storage: null });
    }
  });

  it('binds Sand video on first save, keeps existing routes, and isolates a cleared key', () => {
    configureBrowserRuntime({ storage: commitStorage });
    try {
      const builtin = loadStoredProviders().find(p => p.id === 'sandai')!;
      const saved = { ...builtin, apiKey: 'sand-test' };
      const existing = { id: 'existing-video', modelId: 'sora-2', modality: 'video', channelId: original.id, isCustom: true };
      store.set('beike_modality_models_v1_video', JSON.stringify([existing]));
      commitProviderConfig(saved, builtin);
      commitProviderConfig(saved, saved);
      const choices = modalityPickerSelections('video')!;
      expect(choices.map(c => c.modelId).sort()).toEqual(['magi-2', 'sora-2']);
      const route = choices.find(c => c.modelId === 'magi-2')!;
      setPlatformRelayCatalog([{ modelId: 'magi-2', name: 'MAGI-2', vendor: 'sandai', modality: 'video',
        billing: 'unit', unit: 'second', points: 2, priceInPoints: 0, priceOutPoints: 0, protocols: ['sandai'] }]);
      const both = modalityPickerSelections('video')!.filter(option => option.modelId === 'magi-2');
      expect(both.map(option => option.entryId)).toEqual(['cloud:magi-2', route.entryId]);
      const cloud = gatewayHeaders(getGatewayClientHeaders(both[0].entryId));
      expect(cloud.get('x-relay-mode')).toBe('platform_only');
      expect(cloud.get('x-custom-base-url')).toBeNull();
      expect(cloud.get('x-custom-api-key')).toBeNull();
      const byok = gatewayHeaders(getGatewayClientHeaders(route.entryId));
      expect(byok.get('x-relay-mode')).toBe('byok_only');
      expect(byok.get('x-custom-api-key')).toBe('sand-test');
      commitProviderConfig(builtin, saved);
      const cleared = gatewayHeaders(getGatewayClientHeaders(route.entryId));
      expect(cleared.get('x-custom-api-key')).toBeNull();
      expect(cleared.get('x-custom-base-url')).toBe(builtin.baseUrl);
      expect(cleared.get('x-relay-mode')).toBe('byok_only');
    } finally {
      setPlatformRelayCatalog([]);
      configureBrowserRuntime({ storage: null });
    }
  });

  it('preserves a pre-sync video pool when adding Sand to a legacy account', () => {
    const builtin = loadStoredProviders().find(p => p.id === 'sandai')!;
    const legacy = { id: 'sora-2', isVideo: true, enabled: true, channel: 'comfly' };
    store.set('custom_models', JSON.stringify([legacy]));
    commitProviderConfig({ ...builtin, apiKey: 'sand-test' }, builtin);
    expect(store.has('beike_modality_models_v1_video')).toBe(false);
    expect(JSON.parse(store.get('custom_models')!)).toEqual(expect.arrayContaining([legacy,
      expect.objectContaining({ id: 'magi-2', isVideo: true, providerId: 'sandai' }),
    ]));
  });

  it.each(['beike_modality_global_config_v1', 'ai_custom_base_url', 'ai_custom_api_key', 'custom_models',
    'beike_modality_models_v1_image', API_PROVIDERS_STORAGE_KEY, 'beike_api_provider_saved_credentials_v1', 'ai_base_url', 'ai_api_key',
  ])('S04 rolls back every affected group when %s fails', async key => {
    const before = [...store.entries()].sort();
    expect(await credentialGet('ai_api_key')).toBe('old-key');
    failKey = key;
    expect(() => commitProviderConfig(changed, original)).toThrow('本地配置保存失败');
    expect([...store.entries()].sort()).toEqual(before);
    expect(getGatewayClientOverrides()).toMatchObject({ customBaseUrl: original.baseUrl, customApiKey: original.apiKey });
    expect(await credentialGet('ai_api_key')).toBe(original.apiKey);
    expect(window.dispatchEvent).not.toHaveBeenCalled();
  });

  it('S03/S08 commits inherited credentials together, preserves model overrides, then publishes', async () => {
    await credentialGet('ai_api_key'); // old cached value must be invalidated on commit
    expect(commitProviderConfig(changed, original).updated).toBe(3);
    const models = JSON.parse(store.get('beike_modality_models_v1_image')!);
    expect(models[0]).not.toHaveProperty('apiKey');
    expect(models[0]).not.toHaveProperty('baseUrl');
    expect(models[1]).toMatchObject({ baseUrl: 'https://owned.example', apiKey: 'own-key' });
    expect(getGatewayClientOverrides()).toMatchObject({ customBaseUrl: changed.baseUrl, customApiKey: changed.apiKey });
    expect(await credentialGet('ai_api_key')).toBe(changed.apiKey);
    expect(window.dispatchEvent).toHaveBeenCalledTimes(2);
  });

  it('does not publish or overwrite a configuration removed in another window', () => {
    const removableCustom: ApiProvider = {
      id: 'provider_removed_in_other_tab',
      name: 'Removed Relay',
      baseUrl: 'https://old.example',
      apiKey: 'old-key',
      providerType: 'openai',
      enabled: true,
      isRemovable: true,
      isCustom: true,
    };
    store.set(API_PROVIDERS_STORAGE_KEY, '[]');
    store.set(API_REMOVED_PROVIDERS_KEY, JSON.stringify([removableCustom.id]));
    expect(() => commitProviderConfig({ ...removableCustom, apiKey: 'new-key' }, removableCustom)).toThrow('已移除');
    expect(window.dispatchEvent).not.toHaveBeenCalled();
  });

  it('preserves OpenAI enable and HTTP consent validation in the atomic save path', () => {
    const openAI = { ...original, id: 'openai_official', baseUrl: 'http://8.8.8.8' };
    store.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([openAI]));
    const before = [...store.entries()].sort();
    expect(() => commitProviderConfig(openAI, openAI, { openAI: { enabled: true, allowInsecureHttp: false } })).toThrow('明文传输');
    expect([...store.entries()].sort()).toEqual(before);
    expect(() => commitProviderConfig({ ...openAI, apiKey: '' }, openAI, { openAI: { enabled: true, allowInsecureHttp: true } })).toThrow('API Key');
    commitProviderConfig(openAI, openAI, { openAI: { enabled: true, allowInsecureHttp: true } });
    expect(store.get('openai_responses_enabled')).toBe('true');
    expect(store.get('openai_insecure_http_consent_url')).toBe(openAI.baseUrl);
  });
});

describe('connection test errors', () => {
  it.each([
    [401, 'sandai', 'serviceErrors.sandInvalidKey'],
    [403, 'sandai', 'serviceErrors.sandAccessDenied'],
    [401, undefined, 'serviceErrors.unauthorized'],
  ])('reports HTTP %s from provider %s with the appropriate guidance', async (status, provider, key) => {
    fetch.mockResolvedValueOnce({
      ok: false,
      status,
      json: async () => ({ success: false, provider }),
    });
    const outcome = await testModelConnection('Sand AI', {
      providerType: 'sandai', baseUrl: 'https://api.sand.ai', apiKey: 'test-key',
    });
    expect(outcome).toEqual({ ok: false, serviceName: 'Sand AI', message: { key, ...(provider ? {} : { status }) } });
  });

  it('surfaces upstream authentication_unavailable 503 diagnostics with catalogPath', async () => {
    fetch.mockResolvedValueOnce({
      ok: false,
      status: 503,
      json: async () => ({
        success: false,
        gatewayStatus: 503,
        code: 'authentication_unavailable',
        error: 'Authentication service is temporarily unavailable. Please retry.',
      }),
    });
    const outcome = await testModelConnection('soon', {
      providerType: 'openai',
      baseUrl: 'https://api.soonstudio.ai',
      apiKey: 'test-key',
      catalogPath: '/v1/model-catalog',
    });
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({
      baseUrl: 'https://api.soonstudio.ai',
      catalogPath: '/v1/model-catalog',
      isPing: true,
      strict: true,
    });
    expect(outcome).toEqual({
      ok: false,
      serviceName: 'soon',
      message: { key: 'serviceErrors.authUnavailable', status: 503 },
    });
  });
});

describe('parseCurl', () => {
  it('reads the Qianwen sync example into a request template', () => {
    const template = parseCurl(`curl --location 'https://maas.qianwenaiapi.com/api/v1/services/aigc/multimodal-generation/generation' \\
--header 'Content-Type: application/json' \\
--header "Authorization: Bearer $DASHSCOPE_API_KEY" \\
--data '{"model":"qwen-image-3.0","input":{"messages":[{"role":"user","content":[{"text":"一只柯基"}]}]}}'`);
    expect(template.submit.method).toBe('POST');
    expect(template.submit.url).toBe('https://maas.qianwenaiapi.com/api/v1/services/aigc/multimodal-generation/generation');
    expect(template.submit.headers?.Authorization).toBe('Bearer {{apiKey}}');
    expect(template.submit.body).toContain('qwen-image-3.0');
  });

  it('builds native sync and async presets from the provider base URL', () => {
    const sync = qwenSyncPreset('https://maas.qianwenaiapi.com/compatible-mode/v1');
    expect(sync.submit.url).toBe('https://maas.qianwenaiapi.com/api/v1/services/aigc/multimodal-generation/generation');
    expect(sync.result.imageUrlPath).toBe('output.choices.0.message.content.0.image');
    const asyncTemplate = qwenAsyncPreset('https://dashscope.aliyuncs.com');
    expect(asyncTemplate.submit.headers?.['X-DashScope-Async']).toBe('enable');
    expect(asyncTemplate.poll?.url).toBe('https://dashscope.aliyuncs.com/api/v1/tasks/{{taskId}}');
    expect(asyncTemplate.result.taskIdPath).toBe('output.task_id');
  });
});
