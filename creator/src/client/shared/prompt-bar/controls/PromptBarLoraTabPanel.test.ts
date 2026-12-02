import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { PromptBarLoraTabPanel } from './PromptBarLoraTabPanel';

vi.mock('@client/shared/i18n', async (importOriginal) => {
  const i18n = await importOriginal<typeof import('@client/shared/i18n')>();
  return { ...i18n, useI18n: () => ({ locale: 'zh-CN', t: i18n.t }) };
});

describe('PromptBarLoraTabPanel', () => {
  it('renders dynamic LoRAs as standard SkillCard entries and empty state cleanly', () => {
    const html = renderToStaticMarkup(
      createElement(PromptBarLoraTabPanel, {
        options: [
          {
            alias: 'vintage_film_v2',
            filename: 'vintage_film_v2.safetensors',
            path: '/root/autodl-tmp/loras/vintage_film_v2/vintage_film_v2.safetensors',
            sizeMb: 192.0,
            isActive: false,
          },
          {
            alias: 'studio_shot',
            filename: 'studio_shot.safetensors',
            path: '/root/autodl-tmp/loras/studio_shot/studio_shot.safetensors',
            sizeMb: 128.0,
            isActive: false,
            title: '商业实拍',
            badge: '静物增强',
          },
        ],
        loading: false,
        warning: '',
        searchQuery: '',
        activeLora: '',
        favorites: new Set<string>(),
        onRefresh: vi.fn(),
        onToggleFavorite: vi.fn(),
        onSelectLora: vi.fn(),
        onClearLora: vi.fn(),
        onOpenDetail: vi.fn(),
      }),
    );

    expect(html).toContain('Vintage Film V2');
    expect(html).toContain('商业实拍');
    expect(html).toContain('使用示例');
    expect(html).toContain('>使用<');
    expect(html).toContain('图片');
    expect(html).toContain('<img');
    expect(html).toContain('动态 LoRA');
    expect(html).not.toContain('角色替换');
    expect(html).not.toContain('应用自定义 LoRA');

    const emptyHtml = renderToStaticMarkup(
      createElement(PromptBarLoraTabPanel, {
        options: [],
        loading: false,
        warning: '',
        searchQuery: '',
        activeLora: '',
        favorites: new Set<string>(),
        onRefresh: vi.fn(),
        onToggleFavorite: vi.fn(),
        onSelectLora: vi.fn(),
        onClearLora: vi.fn(),
        onOpenDetail: vi.fn(),
      }),
    );
    expect(emptyHtml).toContain('当前云端尚未安装 LoRA');
  });
});
