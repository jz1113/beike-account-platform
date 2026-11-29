import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mockState = vi.hoisted(() => ({
  models: [
    { id: 'g1', modelId: 'gemini-3-flash', name: 'Gemini 3 Flash', modality: 'chat', vendor: 'google', isDefault: true },
    { id: 'o1', modelId: 'gpt-5', name: 'GPT-5', modality: 'chat', vendor: 'openai' },
    { id: 'x1', modelId: 'my-custom-route', name: 'Custom Route', modality: 'chat', vendor: 'other', isCustom: true },
  ],
}));

vi.mock('../../hooks/useModalityModels', () => ({
  useModalityModels: () => ({
    globalConfig: { baseUrl: 'https://ai.comfly.org', apiKey: '', baseUrlHistory: [], apiKeyHistory: [] },
    updateGlobalConfig: vi.fn(),
    saveGlobalConfig: vi.fn(),
    selectBaseUrl: vi.fn(),
    removeBaseUrlFromHistory: vi.fn(),
    selectApiKey: vi.fn(),
    removeApiKeyFromHistory: vi.fn(),
    models: mockState.models,
    updateModel: vi.fn(),
    setModelAsDefault: vi.fn(),
    removeModel: vi.fn(),
    addCustomModel: vi.fn(),
  }),
}));

vi.mock('../../hooks/useModalityChannels', () => ({
  useModalityChannels: () => ({
    channels: [{ id: '', name: '全局默认' }],
    providers: [],
    describeChannel: () => ({ name: '全局默认', missing: false, baseUrl: 'https://ai.comfly.org', apiKey: '' }),
  }),
}));

import { ModalityHubView } from './ModalityHubView';

describe('ModalityHubView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders only vendors represented in the configured models, with monochrome icons', () => {
    const html = renderToStaticMarkup(createElement(ModalityHubView, { kind: 'chat', showToast: vi.fn() }));
    expect(html).toContain('Google');
    expect(html).toContain('OpenAI');
    expect(html).not.toContain('data-vendor-id="anthropic"');
    expect(html).not.toContain('同步模型');
    expect(html).toContain('其他');
    expect(html).toContain('Gemini 3 Flash');
    expect(html).not.toContain('GPT-5');
    expect(html).not.toContain('全部厂商');
    expect(html).toContain('待配置');
    expect(html).not.toContain('全部平铺');
    expect(html).not.toContain('聚焦控制台');
    expect(html).not.toContain('>全部<');
    expect(html).not.toContain('单独配置');
    expect(html).not.toContain('向左切换厂商');
    expect(html).not.toContain('向右切换厂商');

    // 解码厂商按钮中的第一个内联 SVG 图标，验证已转为黑白单色
    const uriMatch = html.match(/src="(data:image\/svg\+xml;base64,[^"]+)"/);
    expect(uriMatch).toBeTruthy();
    const svg = Buffer.from(uriMatch![1].replace('data:image/svg+xml;base64,', ''), 'base64').toString('utf8');
    const hexMatches = svg.match(/#[0-9a-f]{6}/gi) || [];
    for (const rawHex of hexMatches) {
      const hex = rawHex.slice(1);
      expect(hex.slice(0, 2)).toBe(hex.slice(2, 4));
      expect(hex.slice(2, 4)).toBe(hex.slice(4, 6));
    }
  });

  it('shows API guide and server catalog empty hint when no models are configured', () => {
    const previous = mockState.models;
    mockState.models = [];
    try {
      const html = renderToStaticMarkup(createElement(ModalityHubView, {
        kind: 'video',
        showToast: vi.fn(),
        onOpenApi: vi.fn(),
      }));
      expect(html).toContain('当前还没有模型');
      expect(html).toContain('前往 API 接入');
      expect(html).toContain('当前服务端暂未上架可用平台模型');
    } finally {
      mockState.models = previous;
    }
  });
});
