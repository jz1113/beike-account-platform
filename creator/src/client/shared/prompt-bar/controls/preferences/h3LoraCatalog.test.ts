import { describe, expect, it } from 'vitest';
import {
  buildFallbackLoraCoverDataUrl,
  filterH3LoraCards,
  formatH3LoraChipLabel,
  formatLoraAliasTitle,
  isMiniMaxH3SelfHostUrl,
  loraCardToSkillItem,
  resolveH3LoraCardMeta,
} from './h3LoraCatalog';

describe('h3LoraCatalog', () => {
  it('passes through dynamic LoRA metadata from backend including coverUrl and usageGuide', () => {
    const dynamicWithMeta = resolveH3LoraCardMeta({
      alias: 'studio_product_v1',
      filename: 'studio_product_v1.safetensors',
      path: '/root/autodl-tmp/loras/studio_product_v1/studio_product_v1.safetensors',
      sizeMb: 120.5,
      isActive: false,
      title: '商品棚拍',
      badge: '电商精修',
      description: '电商静物桌面实拍增强',
      examplePrompt: '将商品置于阳光木桌上',
      coverUrl: 'https://cdn.example.com/studio_product_v1.jpg',
    });
    expect(dynamicWithMeta.title).toBe('商品棚拍');
    expect(dynamicWithMeta.badge).toBe('电商精修');
    expect(dynamicWithMeta.description).toBe('电商静物桌面实拍增强');
    expect(dynamicWithMeta.examplePrompt).toBe('将商品置于阳光木桌上');
    expect(dynamicWithMeta.coverUrl).toBe('https://cdn.example.com/studio_product_v1.jpg');
    expect(dynamicWithMeta.usageGuide).toContain('使用方式');
    expect(dynamicWithMeta.isBuiltin).toBe(false);
    expect(dynamicWithMeta.sizeMb).toBe(120.5);

    const skillItem = loraCardToSkillItem(dynamicWithMeta);
    expect(skillItem.id).toBe('lora:studio_product_v1');
    expect(skillItem.genres).toEqual(['图片']);
    expect(skillItem.author).toBe('贝壳');
    expect(skillItem.category).toBe('动态 LoRA');
    expect(skillItem.example?.prompt).toBe('将商品置于阳光木桌上');
  });

  it('auto-formats custom LoRAs and generates stable SVG cover data URLs', () => {
    expect(formatLoraAliasTitle('vintage_film_v2')).toBe('Vintage Film V2');
    expect(formatLoraAliasTitle('国风工笔')).toBe('国风工笔');

    const custom = resolveH3LoraCardMeta({
      alias: 'my_brand_style',
      filename: 'my_brand_style.safetensors',
      path: '/root/autodl-tmp/loras/my_brand_style/my_brand_style.safetensors',
      sizeMb: 185,
      isActive: false,
    });
    expect(custom.title).toBe('My Brand Style');
    expect(custom.badge).toBe('动态 LoRA');
    expect(custom.isBuiltin).toBe(false);
    expect(custom.coverUrl.startsWith('data:image/svg+xml;charset=utf-8,')).toBe(true);
    expect(decodeURIComponent(custom.coverUrl)).toContain('My Brand Style');

    const customSkill = loraCardToSkillItem(custom);
    expect(customSkill.category).toBe('动态 LoRA');
    expect(customSkill.coverUrl).toBe(custom.coverUrl);

    const escaped = buildFallbackLoraCoverDataUrl('a&b<tag>', 'Test <Style>', 96);
    expect(escaped).toContain('Test%20%26lt%3BStyle%26gt%3B');
  });

  it('filters dynamic LoRA cards by title, alias, or description', () => {
    const cards = [
      resolveH3LoraCardMeta({
        alias: 'product_clean',
        filename: 'product_clean.safetensors',
        path: '/root/autodl-tmp/loras/product_clean.safetensors',
        sizeMb: 96,
        isActive: false,
        title: '商品白底精修',
      }),
      resolveH3LoraCardMeta('anime_cel_v1'),
    ];
    expect(filterH3LoraCards(cards, '白底').map((c) => c.alias)).toEqual(['product_clean']);
    expect(filterH3LoraCards(cards, 'anime_cel').map((c) => c.alias)).toEqual(['anime_cel_v1']);
    expect(filterH3LoraCards(cards, '').length).toBe(2);
  });

  it('formats active LoRA chip label with non-default scale', () => {
    expect(formatH3LoraChipLabel('custom_lora', 1.0)).toBe('Custom Lora');
    expect(formatH3LoraChipLabel('custom_lora', 0.65)).toBe('Custom Lora · 0.7');
    expect(formatH3LoraChipLabel('国风摄影', 0.8)).toBe('国风摄影 · 0.8');
  });

  it('identifies MiniMax-H3 self-hosted endpoints accurately', () => {
    expect(isMiniMaxH3SelfHostUrl('https://u1315441.westd.seetacloud.com:8443')).toBe(true);
    expect(isMiniMaxH3SelfHostUrl('http://127.0.0.1:6006')).toBe(true);
    expect(isMiniMaxH3SelfHostUrl('https://ai.comfly.org')).toBe(false);
    expect(isMiniMaxH3SelfHostUrl(undefined)).toBe(false);
  });
});
