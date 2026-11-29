import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { cleanProviderDescription, providerEndpointHost } from './ProviderBasicConfigCard';
import { ProviderShowcaseCard, collectProviderLinkedModels } from './ProviderShowcaseCard';

const store = new Map<string, string>();
const storage = {
  getItem: (key: string) => store.get(key) ?? null,
  setItem: (key: string, value: string) => { store.set(key, String(value)); },
  removeItem: (key: string) => { store.delete(key); },
};

describe('ProviderShowcaseCard helpers', () => {
  beforeEach(() => {
    store.clear();
    vi.stubGlobal('localStorage', storage);
    vi.stubGlobal('window', { localStorage: storage });
    configureBrowserRuntime({ storage });
  });

  it('strips verbose parenthetical protocol suffixes for compact display', () => {
    expect(cleanProviderDescription('OpenAI 兼容协议 (支持 Comfly、OneAPI、硅基流动等所有平台)')).toBe('OpenAI 兼容协议');
    expect(cleanProviderDescription('fal 队列协议')).toBe('fal 队列协议');
    expect(cleanProviderDescription('')).toBe('');
  });

  it('extracts hostnames safely from full URLs and bare hosts', () => {
    expect(providerEndpointHost('https://ai.comfly.org/v1')).toBe('ai.comfly.org');
    expect(providerEndpointHost('ai.comfly.org')).toBe('ai.comfly.org');
    expect(providerEndpointHost('   ')).toBe('');
  });

  it('renders streamlined editorial card without legacy credential/catalog/model pill clutter', () => {
    const html = renderToStaticMarkup(createElement(ProviderShowcaseCard, {
      provider: {
        id: 'comfly_gateway',
        name: 'Comfly 网关',
        providerType: 'openai',
        baseUrl: 'https://ai.comfly.org',
        apiKey: 'demo-placeholder-token',
        enabled: true,
        catalogPath: '/v1/models',
        isRemovable: false,
        iconType: 'comfly',
        description: '企业级大模型聚合网关',
      },
      onEdit: vi.fn(),
      onToggleEnabled: vi.fn(),
    }));
    expect(html.match(/<header\b[^>]*>.*?<\/header>/)?.[0]).toContain('企业级大模型聚合网关');
    expect(html).toContain('接入模型，开始创作');
    expect(html).toContain('接入协议为 OpenAI 兼容协议');
    expect(html.match(/ai\.comfly\.org/g)).toHaveLength(1);
    expect(html).toContain('https://ai.comfly.org');
    expect(html).toContain('模型能力');
    expect(html).toContain('编辑接入配置');
    expect(html).not.toContain('/v1/models');
    expect(html).not.toContain('凭证与连通');
    expect(html).not.toContain('检测连接');
    expect(html).not.toContain('协议与目录');
    expect(html).not.toContain('手动添加模型');
    expect(html).not.toContain('demo-placeholder');
    expect(html).not.toContain('token');
  });

  it('shows text, image, and audio for the official OpenAI endpoint, even with a stored Sora binding', () => {
    store.set('beike_modality_models_v1_video', JSON.stringify([
      { id: 'old_sora', modelId: 'sora-2', modality: 'video', channelId: 'openai_official' },
    ]));
    const html = renderToStaticMarkup(createElement(ProviderShowcaseCard, {
      provider: {
        id: 'openai_official',
        name: 'OpenAI',
        providerType: 'openai',
        baseUrl: 'https://api.openai.com/v1',
        apiKey: '',
        enabled: true,
        isRemovable: false,
      },
      onEdit: vi.fn(),
      onToggleEnabled: vi.fn(),
    }));

    expect(html).toContain('>文本<');
    expect(html).toContain('>图像<');
    expect(html).toContain('>音频<');
    expect(html).not.toContain('>视频<');
    expect(html).toContain('支持文本、图像与音频创作');
    expect(html).not.toContain('已关联 1 个本地模型');
  });

  it('summarizes linked modality models for custom and gateway providers', () => {
    store.set('beike_modality_models_v1_chat', JSON.stringify([
      { id: 'c1', name: 'DeepSeek-V3', modelId: 'deepseek-chat', modality: 'chat', vendor: 'deepseek', channelId: 'custom_comfly', isCustom: true },
    ]));
    store.set('beike_modality_models_v1_image', JSON.stringify([
      { id: 'i1', name: 'Nano Banana', modelId: 'nano-banana', modality: 'image', vendor: 'google', channelId: 'custom_comfly', isCustom: true },
    ]));

    const customSummary = collectProviderLinkedModels('custom_comfly');
    expect(customSummary.total).toBe(2);
    expect(customSummary.counts).toEqual({ chat: 1, image: 1, video: 0, voice: 0 });
    expect(customSummary.sampleNames).toEqual(['DeepSeek-V3', 'Nano Banana']);

    const emptyCustom = collectProviderLinkedModels('custom_other');
    expect(emptyCustom.total).toBe(0);
    expect(emptyCustom.sampleNames).toEqual([]);
  });
});
