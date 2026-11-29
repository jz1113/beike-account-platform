import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { API_PROVIDERS_STORAGE_KEY, getModalityStorageKey } from '@client/shared/models/modalityPreferences';
import { buildChannelPickerSummary, filterModelsByChannelAndProvider } from '@client/shared/models/channelPickerFilter';
import { ChannelEmptyConnectState, ChannelProviderFilterHeader } from '@client/shared/models/ChannelProviderTabs';
import { loadConfiguredAudioModels } from './canvasAudioCatalog';

afterEach(() => {
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

describe('canvasAudioCatalog two-tier source and provider filtering', () => {
  it('preserves provider names from configured voice routes and renders 平台算力/自配 + 去配置自配接口', () => {
    const store = new Map<string, string>([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', providerType: 'openai', enabled: true },
        { id: 'custom_111', name: '111', baseUrl: 'https://relay-111.example.com/v1', providerType: 'openai', enabled: true },
        { id: 'openai_official', name: 'OpenAI 官方', baseUrl: 'https://api.openai.com/v1', providerType: 'openai', enabled: true },
      ])],
      [getModalityStorageKey('voice'), JSON.stringify([
        { id: 'voice_speech', name: 'MiniMax Speech', modality: 'voice', vendor: 'minimax', modelId: 'speech-2.8-hd', channelId: 'comfly_gateway' },
        { id: 'voice_openai', name: 'GPT-4o Mini TTS', modality: 'voice', vendor: 'openai', modelId: 'gpt-4o-mini-tts', channelId: 'openai_official' },
      ])],
    ]);
    const mockStorage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => store.set(key, value),
      removeItem: (key: string) => store.delete(key),
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('window', { localStorage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);

    const models = loadConfiguredAudioModels();
    const comflyVoice = models.find((item) => item.modelId === 'speech-2.8-hd');
    const openaiVoice = models.find((item) => item.modelId === 'gpt-4o-mini-tts');
    expect(comflyVoice?.provider).toBe('Comfly 网关');
    expect(comflyVoice?.channel).toBe('custom');
    expect(openaiVoice?.provider).toBe('OpenAI 官方');
    expect(openaiVoice?.channel).toBe('custom');

    const summary = buildChannelPickerSummary(models, 'audio');
    expect(summary.fixedChannels).toEqual(['平台算力', '自配']);
    expect(summary.providersByChannel.get('自配')).toEqual(['全部', 'Comfly 网关', '111', 'OpenAI 官方']);
    expect(filterModelsByChannelAndProvider(summary, '自配', 'Comfly 网关', 'audio').map((m) => m.id)).toEqual(['speech-2.8-hd']);
    expect(filterModelsByChannelAndProvider(summary, '自配', '111', 'audio')).toEqual([]);

    const emptyProviderHtml = renderToStaticMarkup(createElement('div', null,
      createElement(ChannelProviderFilterHeader, {
        fixedChannels: summary.fixedChannels,
        activeChannel: '自配',
        onSelectChannel: () => {},
        providers: summary.providersByChannel.get('自配') || [],
        activeProvider: '111',
        onSelectProvider: () => {},
        tone: 'canvasDark',
      }),
      createElement(ChannelEmptyConnectState, {
        activeChannel: '自配',
        onConnect: () => {},
        tone: 'canvasDark',
      }),
    ));
    expect(emptyProviderHtml.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
    expect(emptyProviderHtml).not.toContain('>全部服务商<');
    expect(emptyProviderHtml).not.toContain('>默认<');
    expect(emptyProviderHtml).toContain('>Comfly 网关</span>');
    expect(emptyProviderHtml).toMatch(/aria-pressed="true"[^>]*><span[^>]*>111<\/span><\/button>/);
    expect(emptyProviderHtml).toContain('暂未配置自配模型');
    expect(emptyProviderHtml).toContain('>去配置自配接口</button>');
  });

  it('returns empty list on cold start without falling back to AUDIO_MODEL_CATALOG', () => {
    const emptyStore = new Map<string, string>();
    const mockStorage = {
      getItem: (key: string) => emptyStore.get(key) ?? null,
      setItem: () => {},
      removeItem: () => {},
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('window', { localStorage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);
    expect(loadConfiguredAudioModels()).toEqual([]);
  });
});
