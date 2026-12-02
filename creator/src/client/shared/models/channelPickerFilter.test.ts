import { describe, expect, it, afterEach, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { API_PROVIDERS_STORAGE_KEY, getModalityStorageKey, modalityPickerSelections } from '@client/shared/models/modalityPreferences';
import { setPlatformEnterpriseMode, setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { pickerProviderBrands } from './providerBrands';
import {
  ALL_PROVIDERS_CHIP,
  buildChannelPickerSummary,
  filterModelsByChannelAndProvider,
  resolveConnectSettingsSection,
  resolveDefaultProviderForChannel,
} from './channelPickerFilter';

afterEach(() => {
  setPlatformEnterpriseMode(false);
  setPlatformRelayCatalog([]);
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

describe('channelPickerFilter', () => {
  it('规范品牌拼写并保留用户命名的独立渠道', () => {
    const brands = pickerProviderBrands(['Soon studio', 'Openai', 'Openai', '我的 OpenAI 线路']);
    expect(brands.get('Soon studio')?.label).toBe('SoonStudio');
    expect(brands.get('Openai')?.label).toBe('OpenAI');
    expect(brands.get('我的 OpenAI 线路')).toEqual({ label: '我的 OpenAI 线路', logo: undefined });
    const aliases = pickerProviderBrands(['Openai', 'OpenAI']);
    expect([...aliases.values()].map(brand => brand.label)).toEqual(['Openai', 'OpenAI']);
  });

  it.each([
    ['https://ai.comfly.org/v1/', 'Comfly'],
    ['https://another.example/v1', '全局默认'],
  ])('lists models under 自配 for %s without requiring multi-channel split', (baseUrl, expectedProvider) => {
    const stored = new Map([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'comfly_gateway', name: 'Comfly', baseUrl: 'https://ai.comfly.org', enabled: true },
        { id: 'custom_111', name: '111', baseUrl: 'https://relay-111.example.com/v1', enabled: true },
        { id: 'disabled', name: 'Disabled', baseUrl: 'https://another.example/v1', enabled: false },
      ])],
      ['beike_modality_global_config_v1', JSON.stringify({ baseUrl })],
      [getModalityStorageKey('image'), JSON.stringify([
        { id: 'global-entry', modelId: 'seedream-v5.5', modality: 'image', isCustom: true, useGlobalChannel: true },
        { id: 'comfly-entry', modelId: 'gpt-image-2', modality: 'image', isCustom: true, channelId: 'comfly_gateway' },
      ])],
    ]);
    configureBrowserRuntime({ storage: {
      getItem: key => stored.get(key) ?? null,
      setItem: (key, value) => { stored.set(key, value); },
      removeItem: key => { stored.delete(key); },
    } });

    const summary = buildChannelPickerSummary(modalityPickerSelections('image') ?? [], 'image');
    expect(summary.fixedChannels).toEqual(['平台算力', '自配']);
    expect(summary.providersByChannel.get('平台算力')).toEqual([]);
    expect(summary.providersByChannel.get('自配')).toEqual(['全部', 'Comfly', '111', ...(expectedProvider === '全局默认' ? ['全局默认'] : [])]);
    expect(filterModelsByChannelAndProvider(summary, '自配', expectedProvider, 'image').map(model => model.entryId))
      .toContain('global-entry');
    expect(filterModelsByChannelAndProvider(summary, '自配', ALL_PROVIDERS_CHIP, 'image').length).toBeGreaterThanOrEqual(2);
  });

  it('merges enabled custom providers into 自配 with 全部 filter chip when >= 2 providers exist', () => {
    const store = new Map<string, string>([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', providerType: 'openai', enabled: true },
        { id: 'custom_111', name: '111', baseUrl: 'https://relay-111.example.com/v1', providerType: 'openai', enabled: true },
        { id: 'disabled_gw', name: 'Disabled GW', baseUrl: 'https://disabled.example.com/v1', providerType: 'openai', enabled: false },
      ])],
    ]);
    const mockStorage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => store.set(key, value),
      removeItem: (key: string) => store.delete(key),
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);

    const summary = buildChannelPickerSummary([
      { id: 'gpt-image-2', upstreamId: 'gpt-image-2', provider: 'Comfly 网关' },
      { id: 'legacy-unnamed', upstreamId: 'flux-dev', provider: 'API' },
    ], 'image');

    expect(summary.fixedChannels).toEqual(['平台算力', '自配']);
    expect(summary.providersByChannel.get('平台算力')).toEqual([]);
    expect(summary.providersByChannel.get('自配')).toEqual(['全部', 'Comfly 网关', '111']);

    expect(resolveDefaultProviderForChannel(summary, '平台算力')).toBe('');
    expect(resolveDefaultProviderForChannel(summary, '自配')).toBe('全部');
    expect(filterModelsByChannelAndProvider(summary, '自配', '全部', 'image').map((m) => m.id)).toEqual([
      'gpt-image-2',
      'legacy-unnamed',
    ]);
    expect(filterModelsByChannelAndProvider(summary, '自配', 'Comfly 网关', 'image').map((m) => m.id)).toEqual([
      'gpt-image-2',
    ]);
    expect(filterModelsByChannelAndProvider(summary, '自配', '111', 'image')).toEqual([]);

    expect(resolveConnectSettingsSection(summary, '自配', 'image')).toBe('image');
    expect(resolveConnectSettingsSection(summary, '平台算力', 'image')).toBe('api');

    const singleProviderSummary = buildChannelPickerSummary([
      { id: 'm-111', upstreamId: 'gpt-image-2', provider: '111' },
    ], 'image');
    expect(singleProviderSummary.providersByChannel.get('自配')).toEqual(['全部', 'Comfly 网关', '111']);
  });

  it('hides level-2 provider chips when 自配 has at most one provider', () => {
    const store = new Map<string, string>([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'fal_direct', name: 'Fal 直连', baseUrl: 'https://queue.fal.run', providerType: 'fal', enabled: true },
      ])],
    ]);
    const mockStorage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: () => {},
      removeItem: () => {},
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);

    const summary = buildChannelPickerSummary([], 'audio');
    expect(summary.fixedChannels).toEqual(['平台算力', '自配']);
    expect(summary.providersByChannel.get('自配')).toEqual([]);
    expect(resolveConnectSettingsSection(summary, '自配', 'audio')).toBe('voice');
    expect(resolveConnectSettingsSection(summary, '平台算力', 'audio')).toBe('api');
  });

  it('places platform catalog models under 平台算力 and custom models under 自配', () => {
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
    const summary = buildChannelPickerSummary([
      { id: 'cloud:gpt-6-luna', upstreamId: 'gpt-6-luna', provider: '平台算力' },
      { id: 'gpt-6-luna', upstreamId: 'gpt-6-luna', provider: 'OpenAI 官方' },
    ], 'chat');

    expect(summary.fixedChannels).toEqual(['平台算力', '自配']);
    expect(summary.modelsByChannel.get('平台算力')?.map((m) => m.id)).toEqual(['cloud:gpt-6-luna']);
    expect(summary.modelsByChannel.get('自配')?.map((m) => m.id)).toEqual(['gpt-6-luna']);
    expect(summary.providersByChannel.get('平台算力')).toEqual([]);
    expect(resolveDefaultProviderForChannel(summary, '平台算力')).toBe('');
    expect(filterModelsByChannelAndProvider(summary, '平台算力', '', 'chat').map((m) => m.id)).toEqual(['cloud:gpt-6-luna']);
    expect(resolveConnectSettingsSection(summary, '平台算力', 'chat')).toBe('api');
  });

  it('deduplicates Comfly · Fal label and hides unconfigured builtin empty slots', () => {
    const stored = new Map([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', apiKey: '', enabled: true },
        { id: 'fal_official', name: 'Fal', baseUrl: 'https://queue.fal.run', apiKey: '', enabled: true },
        { id: 'custom_fal_relay', name: 'Fal', baseUrl: 'https://ai.comfly.org/fal', apiKey: 'sk-1', providerType: 'fal', enabled: true },
        { id: 'custom_openai', name: 'OpenAI', baseUrl: 'https://api.openai.com', apiKey: 'sk-2', providerType: 'openai', enabled: true },
      ])],
      [getModalityStorageKey('image'), JSON.stringify([
        { id: 'img-fal', modelId: 'gpt-image-2', modality: 'image', isCustom: true, channelId: 'custom_fal_relay' },
        { id: 'img-oa', modelId: 'gpt-image-2.6-sunburst', modality: 'image', isCustom: true, channelId: 'custom_openai' },
      ])],
    ]);
    configureBrowserRuntime({ storage: {
      getItem: key => stored.get(key) ?? null,
      setItem: (key, value) => { stored.set(key, value); },
      removeItem: key => { stored.delete(key); },
    } });

    const selections = modalityPickerSelections('image') ?? [];
    expect(selections.find(item => item.entryId === 'img-fal')?.provider).toBe('Comfly · Fal');

    const summary = buildChannelPickerSummary(selections, 'image');
    const customProviders = summary.providersByChannel.get('自配') || [];
    expect(customProviders).toEqual(['全部', 'Comfly · Fal', 'OpenAI']);
  });

  it('collapses picker to 平台算力 only in enterprise mode and ignores local custom models', () => {
    const stored = new Map([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'custom_openai', name: 'OpenAI', baseUrl: 'https://api.openai.com', apiKey: 'sk-2', providerType: 'openai', enabled: true },
      ])],
      [getModalityStorageKey('image'), JSON.stringify([
        { id: 'img-oa', modelId: 'gpt-image-2', modality: 'image', isCustom: true, channelId: 'custom_openai' },
      ])],
    ]);
    configureBrowserRuntime({ storage: {
      getItem: key => stored.get(key) ?? null,
      setItem: () => {},
      removeItem: () => {},
    } });
    setPlatformEnterpriseMode(true);
    setPlatformRelayCatalog([
      {
        modelId: 'gpt-image-2',
        name: 'GPT-Image-2',
        vendor: 'openai',
        modality: 'image',
        billing: 'unit',
        unit: 'image',
        points: 4,
        priceInPoints: 0,
        priceOutPoints: 0,
        protocols: ['openai'],
      },
    ]);

    const selections = modalityPickerSelections('image') ?? [];
    expect(selections.map(item => item.id)).toEqual(['cloud:gpt-image-2']);
    const summary = buildChannelPickerSummary(selections, 'image');
    expect(summary.fixedChannels).toEqual(['平台算力']);
  });
});
