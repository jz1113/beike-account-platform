import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import type { JdVisualAssetItem } from '@/services/manage/types';

vi.mock('./JdSafeImage', () => ({
  JdGridPreviewImage: ({
    rawUrl,
    alt,
  }: {
    rawUrl?: string;
    alt?: string;
  }) => <img data-testid="grid-preview-img" src={rawUrl} alt={alt || ''} />,
}));

import { JdVisualAssetCardHeader } from './JdVisualAssetHeaderRenderers';

const baseColorItem: JdVisualAssetItem = {
  id: 101,
  assetUid: 'color:COLOR-DARK-TONE',
  assetKind: 'color_harmony',
  catL3: '通用基础',
  slot: 'ALL',
  productMode: 'wearable',
  gender: 'none',
  hasBackPose: false,
  title: '深暗色主品配色方案（纯黑/藏青/炭灰）',
  fileUrl: 'https://jdtw.tos-cn-beijing.volces.com/color_1.png',
  promptText: '深色主品搭配浅暖灰内搭与米色下装',
  metaJson: '{}',
  enabled: true,
  updatedAt: 1700000000000,
};

describe('JdVisualAssetCardHeader', () => {
  it('穿搭色卡存在 fileUrl 时优先渲染高清色卡图片而非纯色块兜底', () => {
    const html = renderToStaticMarkup(
      <JdVisualAssetCardHeader
        item={baseColorItem}
        title={baseColorItem.title || ''}
        meta={{
          primary_hex: '#2A2C30',
          inner_layer_hex: '#F5F5F3',
          secondary_garment_hex: '#E3DDD3',
        }}
      />,
    );

    expect(html).toContain('data-testid="grid-preview-img"');
    expect(html).toContain(
      'https://jdtw.tos-cn-beijing.volces.com/color_1.png?v=1700000000000',
    );
    expect(html).toContain('aspect-ratio:4 / 3');
    expect(html).not.toContain('#ffffff');
    expect(html).not.toContain('主品基调');
  });

  it('穿搭色卡缺少 fileUrl 时回退渲染主品基调与陪衬色块面板', () => {
    const html = renderToStaticMarkup(
      <JdVisualAssetCardHeader
        item={{ ...baseColorItem, fileUrl: '' }}
        title={baseColorItem.title || ''}
        meta={{
          primary_hex: '#2A2C30',
          inner_layer_hex: '#F5F5F3',
          secondary_garment_hex: '#E3DDD3',
          footwear_hex: '#D8D6D1',
          background_hex: '#D4D3CE',
        }}
      />,
    );

    expect(html).not.toContain('data-testid="grid-preview-img"');
    expect(html).toContain('主品基调');
    expect(html).toContain('#2A2C30');
    expect(html).toContain('#F5F5F3');
  });
});
