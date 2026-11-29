import { describe, it, expect, beforeEach, vi } from 'vitest';
import { API_PROVIDERS_STORAGE_KEY, classifyChatPickerChannel, classifyMediaPickerChannel, getModalityStorageKey, isOfficialOpenAIHost, isOfficialProviderHost, listPickerProvidersForModality, modalityPickerSelections, resolveConfiguredModalitySelection, resolveModalityModelRoute, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';

const memoryStore = new Map<string, string>();

describe('modality route credentials and protocols', () => {
  beforeEach(() => {
    memoryStore.clear();
    const mockStorage = {
      getItem: (key: string) => memoryStore.get(key) ?? null,
      setItem: (key: string, value: string) => {
        memoryStore.set(key, value);
      },
      removeItem: (key: string) => {
        memoryStore.delete(key);
      },
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);
  });

  it('resolves model credentials by item id or model id, then channel, then global', () => {
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://global.example',
      apiKey: 'sk-global',
    }));
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://channel.example', apiKey: 'sk-channel' },
    ]));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([
      {
        id: 'img_own',
        name: 'Own',
        modality: 'image',
        modelId: 'own-model',
        baseUrl: 'https://own.example',
        apiKey: 'sk-own',
        channelId: 'comfly_gateway',
      },
      {
        id: 'img_channel',
        name: 'Channel',
        modality: 'image',
        modelId: 'gpt-image-2.6-sunburst',
        channelId: 'comfly_gateway',
        isDefault: true,
      },
      {
        id: 'img_missing',
        name: 'Missing',
        modality: 'image',
        modelId: 'missing-model',
        channelId: 'gone',
      },
      {
        id: 'img_partial',
        name: 'Partial',
        modality: 'image',
        modelId: 'partial-model',
        apiKey: 'sk-partial',
        channelId: 'comfly_gateway',
      },
    ]));

    expect(resolveModalityModelRoute('image', 'img_own')).toEqual({
      modelId: 'own-model',
      baseUrl: 'https://own.example',
      apiKey: 'sk-own',
    });
    expect(resolveModalityModelRoute('image', 'gpt-image-2.6-sunburst')).toEqual({
      modelId: 'gpt-image-2.6-sunburst',
      baseUrl: 'https://channel.example',
      apiKey: 'sk-channel',
    });
    expect(resolveModalityModelRoute('image', 'img_channel').modelId).toBe('gpt-image-2.6-sunburst');
    expect(resolveModalityModelRoute('image', 'img_missing')).toEqual({
      modelId: 'missing-model',
      baseUrl: 'https://global.example',
      apiKey: 'sk-global',
    });
    expect(resolveModalityModelRoute('image', 'img_partial')).toEqual({
      modelId: 'partial-model',
      baseUrl: 'https://channel.example',
      apiKey: 'sk-partial',
    });
    expect(resolveModalityModelRoute('image')).toMatchObject({
      modelId: 'gpt-image-2.6-sunburst',
      baseUrl: 'https://channel.example',
    });
  });

  it('removes access to retired image routes and their saved selections', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', enabled: true },
    ]));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([
      { id: 'legacy-image', name: 'GPT Image 2 All', modality: 'image', vendor: 'openai', modelId: 'gpt-image-2-all', channelId: 'comfly_gateway' },
      { id: 'flash-route', name: 'Nano Banana 2', modality: 'image', vendor: 'google', modelId: 'nano-banana-2', channelId: 'comfly_gateway' },
    ]));
    const options = modalityPickerSelections('image')!;
    expect(options.some(option => option.modelId === 'gpt-image-2-all')).toBe(false);
    expect(options.some(option => option.modelId === 'gemini-3.1-flash-image')).toBe(false);
    expect(options.some(option => option.modelId === 'nano-banana-2')).toBe(false);
    expect(resolveConfiguredModalitySelection('image', 'legacy-image', 'gpt-image-2-all')).toBeNull();
  });

  it('keeps Fal accounts separate and lists Muse only on a queue route', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'normal', name: 'Comfly', baseUrl: 'https://ai.comfly.org', providerType: 'openai' },
      { id: 'relay', name: 'Comfly · Fal', baseUrl: 'https://ai.comfly.org/fal', providerType: 'fal' },
      { id: 'direct-a', name: 'Fal 直连', baseUrl: 'https://queue.fal.run', providerType: 'fal' },
      { id: 'direct-b', name: 'Fal 直连', baseUrl: 'https://queue.fal.run', providerType: 'fal' },
    ]));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify(
      ['normal', 'relay', 'direct-a', 'direct-b'].map(channelId => ({
        id: 'muse-' + channelId, name: 'Muse Image', modality: 'image', vendor: 'meta', modelId: 'muse-image', channelId, isCustom: true,
      })),
    ));
    expect(modalityPickerSelections('image')?.filter(item => item.modelId === 'muse-image').map(item => [item.id, item.provider])).toEqual([
      ['muse-relay', 'Comfly · Fal'], ['muse-direct-a', 'Fal 直连'], ['muse-direct-b', 'Fal 直连 2'],
    ]);
    expect(resolveConfiguredModalitySelection('image', 'muse-normal', 'muse-image')).toBeNull();
  });

  it('offers adjustable GPT Image routes while retaining the saved fixed-size routes', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'main', name: 'Main', baseUrl: 'https://main.example' },
      { id: 'fixed', name: 'Fixed', baseUrl: 'https://fixed.example' },
    ]));
    memoryStore.set(getModalityStorageKey('image'), JSON.stringify([
      { id: 'gpt-base', modelId: 'gpt-image-2.6-flare', channelId: 'main' },
      { id: 'gpt-2k', modelId: 'gpt-image-2.6-flare-2k', channelId: 'main' },
      { id: 'gpt-4k', modelId: 'gpt-image-2.6-flare-4k', channelId: 'fixed' },
      { id: 'banana-base', modelId: 'gemini-nano-banana-2.1', channelId: 'main' },
      { id: 'banana-512', modelId: 'gemini-3.1-flash-image-preview-512px', channelId: 'main' },
    ].map(item => ({ ...item, name: item.modelId, modality: 'image', isCustom: true }))));
    expect(modalityPickerSelections('image')?.map(item => item.entryId).sort())
      .toEqual(['banana-base', 'gpt-base']);
    expect(resolveConfiguredModalitySelection('image', 'gpt-2k', 'gpt-image-2.6-flare-2k')).toBe('gpt-2k');
    expect(resolveConfiguredModalitySelection('image', 'gpt-4k', 'gpt-image-2.6-flare-4k')).toBe('gpt-4k');
  });

  it.each([
    ['image', ['gemini-nano-banana-2.1', 'qwen-image-3', 'gpt-image-2'], [
      'gemini-3.1-flash-image', 'nano-banana-pro', 'wan2.7-image', 'wan2.7-image-pro',
      'gemini-3.1-flash-image-preview', 'google/gemini-3.1-flash-lite-image', 'nano-banana-lite',
      'gemini-3-pro-image', 'gpt-image-2-all',
    ]],
    ['video', ['wan3.0-video', 'kling-4.0', 'gemini-omni-1.2-flash'], [
      'veo3.1-components', 'omni_flash-10s', 'omni-flash-10s', 'gemini-omni-1.1-flash', 'google/gemini-omni-1.1-flash',
      'grok-imagine-video', 'grok-imagine-video-1.5', 'grok-imagine-video-1.5-preview', 'veo-3.1-components-4k',
    ]],
  ] as const)('hides retired %s options without merging distinct model IDs', (kind, retained, retired) => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'fal-queue', name: 'Fal', baseUrl: 'https://queue.fal.run', providerType: 'fal' },
    ]));
    const rows = [...retained, ...retired].map((modelId, index) => ({
      id: `route-${index}`, name: modelId, modelId, modality: kind,
      channelId: modelId === 'qwen-image-3' || modelId.startsWith('gemini-omni-') ? 'fal-queue' : 'comfly_gateway', isCustom: true,
    }));
    memoryStore.set(getModalityStorageKey(kind), JSON.stringify(rows));
    expect(modalityPickerSelections(kind)?.map(item => item.modelId).sort()).toEqual([...retained].sort());
    const saved = rows.at(-1)!;
    expect(resolveConfiguredModalitySelection(kind, saved.id, saved.modelId)).toBeNull();
  });

  it('retains the native Claude protocol on a compatible gateway by default', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', baseUrl: 'https://channel.example', apiKey: 'sk-channel', providerType: 'openai' },
    ]));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_claude_channel',
        name: 'Claude 5.5 Haiku · Comfly',
        modality: 'chat',
        vendor: 'anthropic',
        modelId: 'claude-5.5-haiku',
        channelId: 'comfly_gateway',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_claude_channel')).toMatchObject({
      modelId: 'claude-5.5-haiku',
      textProtocol: 'anthropic',
      baseUrl: 'https://channel.example',
      apiKey: 'sk-channel',
    });
  });

  it('retains the native Gemini protocol when a model uses the global channel', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', baseUrl: 'https://channel.example/v1', apiKey: 'sk-channel', providerType: 'openai' },
    ]));
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://channel.example/v1', apiKey: 'sk-channel',
    }));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_global_gemini',
        name: 'Gemini via global gateway',
        modality: 'chat',
        vendor: 'google',
        modelId: 'gemini-2.5-flash',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_global_gemini')).toMatchObject({
      textProtocol: 'gemini',
      baseUrl: 'https://channel.example/v1',
      apiKey: 'sk-channel',
    });
  });

  it('reads the legacy provider field when restoring a saved channel', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'legacy_gateway', baseUrl: 'https://legacy.example', apiKey: 'sk-legacy', provider: 'openai' },
    ]));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_legacy_claude',
        name: 'Claude via legacy gateway',
        modality: 'chat',
        vendor: 'anthropic',
        modelId: 'claude-haiku-5-5',
        channelId: 'legacy_gateway',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_legacy_claude')).toMatchObject({
      textProtocol: 'anthropic',
      baseUrl: 'https://legacy.example',
      apiKey: 'sk-legacy',
    });
  });

  it('recognizes official native endpoints when no provider record is available', () => {
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://generativelanguage.googleapis.com', apiKey: 'google-key',
    }));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_native_gemini',
        name: 'Gemini native',
        modality: 'chat',
        vendor: 'google',
        modelId: 'gemini-2.5-flash',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_native_gemini')).toMatchObject({
      textProtocol: 'gemini',
      baseUrl: 'https://generativelanguage.googleapis.com',
      apiKey: 'google-key',
    });
  });

  it('uses the native Gemini protocol on the configured global endpoint by default', () => {
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://ai.comfly.org', apiKey: 'comfly-key',
    }));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_comfly_gemini',
        name: 'Gemini via Comfly',
        modality: 'chat',
        vendor: 'google',
        modelId: 'gemini-2.5-flash',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_comfly_gemini').textProtocol).toBe('gemini');
  });

  it('honors an explicit Claude protocol on the configured global endpoint', () => {
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://ai.comfly.org', apiKey: 'comfly-key',
    }));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_comfly_claude',
        name: 'Claude 5.5 Haiku',
        modality: 'chat',
        vendor: 'anthropic',
        modelId: 'claude-haiku-5-5',
        textProtocol: 'anthropic',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_comfly_claude')).toMatchObject({
      textProtocol: 'anthropic',
      baseUrl: 'https://ai.comfly.org',
      apiKey: 'comfly-key',
    });
  });

  it('restores credentials from a legacy workflow model selected by route id', () => {
    memoryStore.set('custom_models', JSON.stringify([
      {
        id: 'claude-haiku-5-5',
        routeId: 'legacy-claude-route',
        customBaseUrl: 'https://legacy-relay.example/v1',
        customApiKey: 'legacy-key',
        textProtocol: 'openai',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'legacy-claude-route')).toMatchObject({
      modelId: 'claude-haiku-5-5',
      textProtocol: 'openai',
      baseUrl: 'https://legacy-relay.example/v1',
      apiKey: 'legacy-key',
    });
  });

  it('can force the global default channel while keeping the selected model id', () => {
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({
      baseUrl: 'https://ai.comfly.org',
      apiKey: 'default-key',
    }));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_claude_default',
        name: 'Claude 5.5 Haiku',
        modality: 'chat',
        vendor: 'anthropic',
        modelId: 'claude-haiku-5-5',
        baseUrl: 'https://old-model.example/v1',
        apiKey: 'old-model-key',
        textProtocol: 'anthropic',
      },
    ]));
    memoryStore.set('custom_models', JSON.stringify([
      {
        id: 'claude-haiku-5-5',
        routeId: 'legacy-claude-route',
        customBaseUrl: 'https://old-legacy.example/v1',
        customApiKey: 'old-legacy-key',
        textProtocol: 'anthropic',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_claude_default', { channel: 'default' })).toEqual({
      modelId: 'claude-haiku-5-5',
      textProtocol: 'anthropic',
      baseUrl: 'https://ai.comfly.org',
      apiKey: 'default-key',
    });
    expect(resolveModalityModelRoute('chat', 'legacy-claude-route', { channel: 'default' })).toEqual({
      modelId: 'claude-haiku-5-5',
      textProtocol: 'anthropic',
      baseUrl: 'https://ai.comfly.org',
      apiKey: 'default-key',
    });
  });

  it('keeps an explicit model protocol override over the channel protocol', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', baseUrl: 'https://channel.example', apiKey: 'sk-channel', providerType: 'openai' },
    ]));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      {
        id: 'chat_claude_native',
        name: 'Claude Native',
        modality: 'chat',
        vendor: 'anthropic',
        modelId: 'claude-5.5-haiku',
        textProtocol: 'anthropic',
        channelId: 'comfly_gateway',
      },
    ]));

    expect(resolveModalityModelRoute('chat', 'chat_claude_native').textProtocol).toBe('anthropic');
  });

  it('classifies official vendor hosts and relays accurately for media and chat pickers', () => {
    expect(isOfficialOpenAIHost('https://api.openai.com/v1')).toBe(true);
    expect(isOfficialOpenAIHost('https://ai.comfly.org')).toBe(false);
    expect(isOfficialProviderHost('https://generativelanguage.googleapis.com')).toBe(true);
    expect(isOfficialProviderHost('https://ark.cn-beijing.volces.com/api/v3')).toBe(true);
    expect(isOfficialProviderHost('https://openrouter.ai/api/v1')).toBe(false);

    expect(classifyMediaPickerChannel({ baseUrl: 'https://ai.comfly.org', modelId: 'gpt-image-1' })).toBe('API');
    expect(classifyMediaPickerChannel({ baseUrl: 'https://queue.fal.run', protocol: 'fal', modelId: 'flux-pro' })).toBe('Fal');
    expect(classifyMediaPickerChannel({ baseUrl: 'https://api.openai.com', modelId: 'gpt-image-1' })).toBe('官渠');
    expect(classifyMediaPickerChannel({ defaultBaseUrl: 'https://api.openai.com/v1', modelId: 'gpt-image-2' })).toBe('官渠');

    expect(classifyChatPickerChannel({ baseUrl: 'https://ai.comfly.org', provider: 'Comfly 网关' })).toBe('API');
    expect(classifyChatPickerChannel({ provider: 'Comfly 网关' })).toBe('API');
    expect(classifyChatPickerChannel({ baseUrl: 'https://openrouter.ai/api/v1', provider: 'OpenRouter' })).toBe('API');
    expect(classifyChatPickerChannel({ provider: '网关甲' })).toBe('API');
    expect(classifyChatPickerChannel({ baseUrl: 'https://api.openai.com', provider: 'OpenAI 官方' })).toBe('官渠');
    expect(classifyChatPickerChannel({ provider: 'DeepSeek 官方' })).toBe('官渠');
  });

  it('lists enabled stored providers under the matching tier-1 channel without leaking disabled or Fal providers into chat', () => {
    const providers = [
      { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', providerType: 'openai', enabled: true },
      { id: 'custom_111', name: '111', baseUrl: 'https://relay.example.com/v1', providerType: 'openai', enabled: true },
      { id: 'fal_direct', name: 'Fal 直连', baseUrl: 'https://queue.fal.run', providerType: 'fal', enabled: true },
      { id: 'openai_off', name: 'OpenAI 官方', baseUrl: 'https://api.openai.com/v1', providerType: 'openai', enabled: true },
      { id: 'disabled_p', name: '已停用', baseUrl: 'https://disabled.example.com', providerType: 'openai', enabled: false },
    ];
    expect(listPickerProvidersForModality('chat', providers)).toEqual([
      { id: 'comfly_gateway', label: 'Comfly 网关', channel: 'API' },
      { id: 'custom_111', label: '111', channel: 'API' },
      { id: 'fal_direct', label: 'Fal 直连', channel: 'Fal' },
      { id: 'openai_off', label: 'OpenAI 官方', channel: '官渠' },
    ]);
    expect(listPickerProvidersForModality('image', providers)).toEqual([
      { id: 'comfly_gateway', label: 'Comfly 网关', channel: 'API' },
      { id: 'custom_111', label: '111', channel: 'API' },
      { id: 'fal_direct', label: 'Fal 直连', channel: 'Fal' },
      { id: 'openai_off', label: 'OpenAI 官方', channel: '官渠' },
    ]);
    expect(listPickerProvidersForModality('video', providers).map(provider => provider.id))
      .toEqual(['comfly_gateway', 'custom_111', 'fal_direct']);
  });

  it('excludes retired OpenAI video routes from new selections and validation of stored selections', () => {
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'openai_official', baseUrl: 'https://api.openai.com/v1', enabled: true },
      { id: 'comfly_gateway', baseUrl: 'https://ai.comfly.org', enabled: true },
    ]));
    const sora = { name: 'Sora 2', modality: 'video', modelId: 'sora-2', isCustom: true };
    memoryStore.set(getModalityStorageKey('video'), JSON.stringify([
      { ...sora, id: 'official-sora', channelId: 'openai_official' },
      { ...sora, id: 'relay-sora', channelId: 'comfly_gateway' },
    ]));

    expect(modalityPickerSelections('video')?.map(selection => selection.entryId)).toEqual(['relay-sora']);
    expect(resolveConfiguredModalitySelection('video', 'official-sora', 'sora-2')).toBeNull();
    expect(resolveConfiguredModalitySelection('video', 'relay-sora', 'sora-2')).toBe('relay-sora');
  });

  it('prepends 云图 cloud: routes from platform catalog without leaking BYOK credentials', () => {
    memoryStore.set('beike_modality_global_config_v1', JSON.stringify({ baseUrl: 'https://byok.example', apiKey: 'sk-byok' }));
    memoryStore.set(API_PROVIDERS_STORAGE_KEY, JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', apiKey: 'sk-comfly', providerType: 'openai', enabled: true },
    ]));
    memoryStore.set(getModalityStorageKey('chat'), JSON.stringify([
      { id: 'byok_gpt6', name: 'GPT-6.2 Sol', modality: 'chat', vendor: 'openai', modelId: 'gpt-6.2-sol', channelId: 'comfly_gateway' },
    ]));
    setPlatformRelayCatalog([
      {
        modelId: 'gpt-6.2-sol',
        name: 'GPT-6.2 Sol',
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
      const options = modalityPickerSelections('chat')!;
      expect(options.map((o) => [o.id, o.modelId, o.provider])).toEqual([
        ['cloud:gpt-6.2-sol', 'gpt-6.2-sol', '平台算力'],
        ['gpt-6.2-sol', 'gpt-6.2-sol', 'Comfly 网关'],
      ]);
      expect(upstreamModalityModelId('chat', 'cloud:gpt-6.2-sol')).toBe('gpt-6.2-sol');
      expect(resolveModalityModelRoute('chat', 'cloud:gpt-6.2-sol')).toEqual({
        modelId: 'gpt-6.2-sol',
        textProtocol: 'openai',
        baseUrl: '',
        apiKey: '',
      });
      expect(resolveConfiguredModalitySelection('chat', 'cloud:gpt-6.2-sol')).toBe('cloud:gpt-6.2-sol');
    } finally {
      setPlatformRelayCatalog([]);
    }
  });

});
