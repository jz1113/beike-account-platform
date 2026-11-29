import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { API_PROVIDERS_STORAGE_KEY } from '@client/shared/models/modalityPreferences';
import { getModelLogoDataUri } from '@client/shared/ui/ModelIcons';
import ModelPicker from './ModelPicker';

afterEach(() => {
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

describe('assistant ModelPicker channel and provider filter', () => {
  it('renders fixed API and 官渠 tabs with level-2 provider chips for assistant chat models', () => {
    const store = new Map<string, string>([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', providerType: 'openai', enabled: true },
        { id: 'custom_111', name: '111', baseUrl: 'https://relay-111.example.com/v1', providerType: 'openai', enabled: true },
      ])],
    ]);
    const mockStorage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: () => {},
      removeItem: () => {},
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('window', { localStorage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);

    const html = renderToStaticMarkup(createElement(ModelPicker, {
      models: [
        { id: 'gpt-5', modelId: 'gpt-5', name: 'GPT-5', provider: 'Comfly 网关' },
        { id: 'claude-5', modelId: 'claude-5', name: 'Claude 5', provider: '111' },
        { id: 'deepseek-v4.1-flash', modelId: 'deepseek-v4.1-flash', name: 'DeepSeek', provider: 'DeepSeek 官方' },
      ],
      model: 'gpt-5',
      current: { name: 'GPT-5', modelId: 'gpt-5', provider: 'Comfly 网关' },
      onModelChange: () => {},
      onConnectSettings: () => {},
      effort: 'auto',
      onEffortChange: () => {},
      open: true,
      onOpenChange: () => {},
      menuRef: { current: null },
    }));

    expect(html.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
    expect(html).not.toContain('>自定义</button>');
    expect(html).not.toContain('>全部服务商</button>');
    expect(html).not.toContain('>默认</button>');
    expect(html).toMatch(/aria-pressed="true"[^>]*>全部<\/button>/);
    expect(html).toContain('>Comfly 网关</button>');
    expect(html).toContain('>111</button>');
    expect(html).toContain('GPT-5');
    expect(html).toContain('Claude 5');
    expect(html).toContain('DeepSeek 4.1 Flash');
  });

  it('shows 当前模态暂无平台算力模型 and 切换至自配 when platform models are empty', () => {
    const store = new Map<string, string>([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'custom_111', name: '111', baseUrl: 'https://relay-111.example.com/v1', providerType: 'openai', enabled: true },
      ])],
    ]);
    const mockStorage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: () => {},
      removeItem: () => {},
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('window', { localStorage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);

    const html = renderToStaticMarkup(createElement(ModelPicker, {
      models: [],
      model: '',
      current: { name: '' },
      onModelChange: () => {},
      onConnectSettings: () => {},
      effort: 'auto',
      onEffortChange: () => {},
      open: true,
      onOpenChange: () => {},
      menuRef: { current: null },
    }));

    expect(html.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
    expect(html).not.toContain('>全部服务商</button>');
    expect(html).not.toContain('>默认</button>');
    expect(html).toContain('当前模态暂无平台算力模型');
    expect(html).toContain('>切换至自配</button>');
  });

  it('renders monochrome model logos in trigger and model list', () => {
    const store = new Map<string, string>([
      [API_PROVIDERS_STORAGE_KEY, JSON.stringify([
        { id: 'comfly_gateway', name: 'Comfly 网关', baseUrl: 'https://ai.comfly.org', providerType: 'openai', enabled: true },
      ])],
    ]);
    const mockStorage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: () => {},
      removeItem: () => {},
    };
    configureBrowserRuntime({ storage: mockStorage });
    vi.stubGlobal('window', { localStorage: mockStorage });
    vi.stubGlobal('localStorage', mockStorage);

    const html = renderToStaticMarkup(createElement(ModelPicker, {
      models: [
        { id: 'gemini-3.8-flash', modelId: 'gemini-3.8-flash', name: 'Gemini 3.8 Flash', provider: 'Comfly 网关' },
      ],
      model: 'gemini-3.8-flash',
      current: { name: 'Gemini 3.8 Flash', modelId: 'gemini-3.8-flash', provider: 'Comfly 网关' },
      onModelChange: () => {},
      onConnectSettings: () => {},
      effort: 'auto',
      onEffortChange: () => {},
      open: true,
      onOpenChange: () => {},
      menuRef: { current: null },
    }));

    expect(html).toContain(getModelLogoDataUri('gemini-3.8-flash', false, true)!);
    expect(html).toContain(getModelLogoDataUri('gemini-3.8-flash', true, true)!);
    expect(html).not.toContain(getModelLogoDataUri('gemini-3.8-flash', false, false)!);
  });
});
