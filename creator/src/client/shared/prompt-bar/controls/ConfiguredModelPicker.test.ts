import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { modalityPickerSelections } from '@client/shared/models/modalityPreferences';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { ConfiguredModelPicker, toPreferenceModelItems } from './ConfiguredModelPicker';
import { PromptBarModelPickerModal } from './PromptBarModelPickerModal';

vi.mock('../PromptBarProvider', () => ({
  usePromptBarBindings: () => ({ useSelection: () => vi.fn() }),
}));

const data = new Map<string, string>();
const storage = {
  getItem: (key: string) => data.get(key) ?? null,
  setItem: (key: string, value: string) => { data.set(key, value); },
  removeItem: (key: string) => { data.delete(key); },
};

beforeEach(() => {
  data.clear();
  configureBrowserRuntime({ storage });
  vi.stubGlobal('window', {
    localStorage: storage,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  });
  vi.stubGlobal('localStorage', storage);
});

afterEach(() => {
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

describe('ConfiguredModelPicker', () => {
  it('shows an unavailable saved model instead of displaying the first configured model as selected', () => {
    const html = renderToStaticMarkup(createElement(ConfiguredModelPicker, {
      ariaLabel: '视觉分析模型', options: [{ id: 'gpt-6-luna', name: 'GPT 6 Luna' }], value: 'deleted-model', onChange: vi.fn(),
    }));
    expect(html).toContain('模型不可用');
    expect(html).toContain('deleted-model');
    expect(html).not.toContain('GPT 6 Luna');
  });
  it('extracts channels and upstream model IDs for the grouped model picker', () => {
    const items = toPreferenceModelItems([
      { id: 'gemini-3.7-flash', name: 'Gemini 3.7 Flash · Comfly 网关' },
      { id: 'deepseek:deepseek-v4.1-flash', name: 'DeepSeek V4.1 Flash · DeepSeek 官方' },
    ], '反推视觉模型');

    expect(items).toEqual([
      {
        id: 'gemini-3.7-flash',
        name: 'Gemini 3.7 Flash',
        desc: '反推视觉模型',
        provider: 'Comfly 网关',
        upstreamId: 'gemini-3.7-flash',
      },
      {
        id: 'deepseek:deepseek-v4.1-flash',
        name: 'DeepSeek V4.1 Flash',
        desc: '反推视觉模型',
        provider: 'DeepSeek 官方',
        upstreamId: 'deepseek-v4.1-flash',
      },
    ]);

    const triggerHtml = renderToStaticMarkup(createElement(ConfiguredModelPicker, {
      ariaLabel: '反推视觉模型',
      options: [
        { id: 'gemini-3.7-flash', name: 'Gemini 3.7 Flash · Comfly 网关' },
        { id: 'deepseek:deepseek-v4.1-flash', name: 'DeepSeek V4.1 Flash · DeepSeek 官方' },
      ],
      value: 'gemini-3.7-flash',
      onChange: vi.fn(),
    }));
    expect(triggerHtml).toContain('aria-label="反推视觉模型"');
    expect(triggerHtml).toContain('Gemini 3.7 Flash');
    expect(triggerHtml).toContain('Comfly 网关');

    const agentHtml = renderToStaticMarkup(createElement(ConfiguredModelPicker, {
      ariaLabel: '参考脚本拆解模型',
      options: [
        { id: 'gemini-3.8-flash', name: 'Gemini 3.8 Flash · 默认' },
      ],
      value: 'gemini-3.8-flash',
      onChange: vi.fn(),
      variant: 'agent',
      showReasoning: true,
    }));
    expect(agentHtml).toContain('aria-label="参考脚本拆解模型"');
    expect(agentHtml).toContain('Gemini 3.8 Flash');
    expect(agentHtml).toContain('思考强度：中');

    const modalHtml = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      isOpen: true,
      onClose: vi.fn(),
      triggerRef: { current: null },
      isUp: true,
      models: items,
      selectedModelId: 'gemini-3.7-flash',
      modalityKind: 'chat',
      onSelectModel: vi.fn(),
    }));
    expect(modalHtml).toContain('aria-label="模型渠道"');
    expect(modalHtml).toContain('>平台算力</button>');
    expect(modalHtml).toContain('>自配</button>');
    expect(modalHtml).toContain('Gemini 3.7 Flash');
  });

  it('reads synced chat models and offers no channel options on cold start', () => {
    expect(modalityPickerSelections('chat')).toBeNull();
    expect(modalityPickerSelections('image')).toBeNull();

    data.set('beike_api_providers_v2', JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', enabled: true },
    ]));
    data.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'chat_gpt61', name: 'GPT 6.1 Sol', modality: 'chat', vendor: 'openai', modelId: 'gpt-6.1-sol', channelId: 'comfly_gateway', isDefault: true },
      { id: 'chat_claudefable', name: 'Claude Fable 5.2', modality: 'chat', vendor: 'anthropic', modelId: 'claude-fable-5-2', channelId: 'comfly_gateway' },
    ]));
    expect(modalityPickerSelections('chat')?.map(item => item.modelId)).toEqual(expect.arrayContaining(['gpt-6.1-sol', 'claude-fable-5-2']));
  });

  it('omits redundant platform badge on trigger for cloud models and marks custom BYOK models with 自配 when platform catalog is active', () => {
    setPlatformRelayCatalog([
      {
        modelId: 'gpt-image-2.6-sunburst',
        name: 'GPT Image 2.6',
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
    data.set('beike_modality_models_v1_image', JSON.stringify([
      { id: 'img_custom', name: 'GPT Image 2', modality: 'image', vendor: 'openai', modelId: 'gpt-image-2', channelId: 'comfly_gateway' },
    ]));
    data.set('beike_api_providers_v2', JSON.stringify([
      { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', enabled: true },
    ]));
    try {
      const options = modalityPickerSelections('image') ?? [];
      expect(options[0]?.id).toBe('cloud:gpt-image-2.6-sunburst');
      const platformHtml = renderToStaticMarkup(createElement(ConfiguredModelPicker, {
        ariaLabel: '主图生成模型',
        options,
        value: options[0]?.id || '',
        onChange: vi.fn(),
        modalityKind: 'image',
      }));
      expect(platformHtml).not.toContain('>云图</span>');
      expect(platformHtml).not.toContain('>平台算力</span>');
      expect(platformHtml).not.toContain('>自配</span>');

      const customOption = options.find((item) => item.modelId === 'gpt-image-2');
      expect(customOption).toBeTruthy();
      const customHtml = renderToStaticMarkup(createElement(ConfiguredModelPicker, {
        ariaLabel: '主图生成模型',
        options,
        value: customOption!.id,
        onChange: vi.fn(),
        modalityKind: 'image',
      }));
      expect(customHtml).toContain('>自配</span>');
    } finally {
      setPlatformRelayCatalog([]);
    }
  });
});
