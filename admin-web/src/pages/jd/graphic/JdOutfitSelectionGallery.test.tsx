import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';

const hookRuntime = vi.hoisted(() => ({
  recipeList: [] as Array<{ data?: unknown }>,
  activeFocusedId: 0,
  slideIdx: 0,
  callIdx: 0,
}));

vi.mock('react', async () => {
  const actual = await vi.importActual<typeof import('react')>('react');
  return {
    ...actual,
    useState: <T,>(initial: T | (() => T)) => {
      const idx = hookRuntime.callIdx;
      hookRuntime.callIdx += 1;
      const val =
        typeof initial === 'function' ? (initial as () => T)() : initial;
      if (idx === 0) {
        return [hookRuntime.activeFocusedId || val, vi.fn()];
      }
      return [hookRuntime.slideIdx || val, vi.fn()];
    },
    useEffect: vi.fn(),
  };
});

vi.mock('@tanstack/react-query', () => ({
  useQueries: () => hookRuntime.recipeList,
}));

vi.mock('@/services/manage/jd', () => ({
  buildJdImageUrl: (raw?: string, opts?: { thumb?: boolean }) =>
    `${raw || ''}${opts?.thumb ? '?thumb=1' : ''}`,
  jdApi: {
    getJdContentRecipe: vi.fn(),
  },
}));

import { JdOutfitSelectionGallery } from './JdOutfitSelectionGallery';

function buildMockPost(
  id: number,
  slotIndex: number,
  title: string,
): JdContentItem {
  return {
    id,
    bizType: 'graphic',
    itemCode: `item-${id}`,
    skuId: '100316646529',
    skuPoolId: 555,
    productName: 'JEEP黑色三合一冲锋衣',
    productUrl: 'https://item.jd.com/100316646529.html',
    category: '冲锋衣裤',
    channel: 'jd',
    title,
    bodyText: '实测正文',
    coverUrl: `/api/jd/files/${id}/01.jpg`,
    mediaFiles: [
      {
        name: '01.jpg',
        storedName: '01.jpg',
        url: `/api/jd/files/${id}/01.jpg`,
        mimeType: 'image/jpeg',
        size: 100,
      },
      {
        name: '02.jpg',
        storedName: '02.jpg',
        url: `/api/jd/files/${id}/02.jpg`,
        mimeType: 'image/jpeg',
        size: 100,
      },
      {
        name: '03.jpg',
        storedName: '03.jpg',
        url: `/api/jd/files/${id}/03.jpg`,
        mimeType: 'image/jpeg',
        size: 100,
      },
      {
        name: '04.jpg',
        storedName: '04.jpg',
        url: `/api/jd/files/${id}/04.jpg`,
        mimeType: 'image/jpeg',
        size: 100,
      },
    ],
    mediaCount: 4,
    totalSize: 400,
    durationSec: 0,
    aspectRatio: '3:4',
    slotIndex,
    uploaderId: 1,
    uploaderName: 'tester',
    auditStatus: 'pending',
    auditNote: '',
    auditorName: '',
    auditedAt: 0,
    publishedOnline: false,
    onlineContentId: '',
    createdAt: 0,
    updatedAt: 0,
  };
}

describe('JdOutfitSelectionGallery', () => {
  beforeEach(() => {
    hookRuntime.callIdx = 0;
    hookRuntime.activeFocusedId = 340;
    hookRuntime.slideIdx = 0;
    hookRuntime.recipeList = [];
  });

  it('renders JD Bento gallery and verifies multi-slot scene/persona/title diversity', () => {
    hookRuntime.recipeList = [
      {
        data: {
          selected_assets: {
            env_sheet: {
              scene_group_id: 'ENV-DYN-GRP-0001',
              space_type: 'outdoor_nature',
            },
            persona_card: {
              asset_uid: 'persona:PERSONA-DYN-M-YOUNG-003',
              gender: '男',
            },
          },
        },
      },
      {
        data: {
          selected_assets: {
            env_sheet: {
              scene_group_id: 'ENV-DYN-GRP-0024',
              space_type: 'outdoor_street',
            },
            persona_card: {
              asset_uid: 'persona:PERSONA-DYN-M-YOUNG-018',
              gender: '男',
            },
          },
        },
      },
    ];

    const sku = {
      id: 555,
      skuId: '100316646529',
      skuName: 'JEEP黑色三合一冲锋衣',
      brand: 'JEEP',
      price: 238,
      skuImages: ['/api/jd/sku/555.jpg'],
      catL3: '冲锋衣裤',
      maxCount: 5,
    } as JdSkuPoolItem;

    const posts = [
      buildMockPost(340, 1, '十二月初冬风大，这件黑壳直接焊在身上'),
      buildMockPost(353, 2, '红砖墙配深炭黑，街头冷感穿法稳了'),
    ];

    const html = renderToStaticMarkup(
      <JdOutfitSelectionGallery
        sku={sku}
        posts={posts}
        activePostId={340}
        maxSlots={5}
        onSelectPost={vi.fn()}
      />,
    );

    expect(html).toContain('穿搭精选');
    expect(html).toContain('选好物 逛点评');
    expect(html).toContain('场景多样：2/2 不重样');
    expect(html).toContain('模特区分：2/2 不同素人');
    expect(html).toContain('标题句式：0 撞前缀');
    expect(html).toContain('立即购买');
  });

  it('flags colliding 5-char title prefixes across sibling posts', () => {
    hookRuntime.recipeList = [{ data: null }, { data: null }];
    const posts = [
      buildMockPost(340, 1, 'JEEP黑色三合一冲锋衣，山风再大也不透'),
      buildMockPost(353, 2, 'JEEP黑色三合一冲锋衣，山野挡风保暖'),
    ];

    const html = renderToStaticMarkup(
      <JdOutfitSelectionGallery
        posts={posts}
        activePostId={340}
        maxSlots={5}
        onSelectPost={vi.fn()}
      />,
    );

    expect(html).toContain('标题撞前缀：2 篇需重润');
    expect(html).toContain('标题前5字雷同');
  });

  it('never spills single-post sub-shots (镜2/镜3/镜4) into Bento tiles when only 1/1 post exists', () => {
    hookRuntime.activeFocusedId = 364;
    hookRuntime.recipeList = [
      {
        data: {
          selected_assets: {
            env_sheet: {
              scene_group_id: 'ENV-DYN-GRP-0001',
              space_type: 'outdoor_nature',
            },
            persona_card: {
              asset_uid: 'persona:PERSONA-DYN-M-YOUNG-016',
              gender: '男',
            },
          },
        },
      },
    ];

    const singlePost = {
      ...buildMockPost(364, 1, '山风刮脸的初冬，空间灰硬壳真扛风'),
      bodyText: '十二月初进山风大，空间灰硬壳抗风耐刮很实穿。',
    };

    const html = renderToStaticMarkup(
      <JdOutfitSelectionGallery
        posts={[singlePost]}
        activePostId={364}
        maxSlots={1}
        onSelectPost={vi.fn()}
      />,
    );

    expect(html).toContain('data-testid="gallery-hero-slot"');
    expect(html).toContain('1/4');
    expect(html).toContain('十二月初进山风大，空间灰硬壳抗风耐刮很实穿。');
    expect(html).toContain('data-testid="gallery-slot-placeholder-2"');
    expect(html).toContain('data-testid="gallery-slot-placeholder-5"');
    expect(html).toContain('槽位未开启');
    expect(html).not.toContain('镜2');
    expect(html).not.toContain('镜3');
    expect(html).not.toContain('镜4');
  });

  it('maps 5 posts to exact 5 Bento slots (1 hero + 4 sibling covers) with zero placeholders or sub-shot leaks', () => {
    hookRuntime.activeFocusedId = 401;
    const spaces = [
      'outdoor_nature',
      'outdoor_street',
      'park_trail',
      'indoor_commercial',
      'outdoor_waterfront',
    ];
    hookRuntime.recipeList = spaces.map((sp, i) => ({
      data: {
        mode: i === 3 ? 'grid' : 'single',
        selected_assets: {
          env_sheet: {
            scene_group_id: `ENV-DYN-GRP-00${i + 10}`,
            space_type: sp,
          },
          persona_card: {
            asset_uid: `persona:PERSONA-DYN-M-YOUNG-00${i + 1}`,
            gender: '男',
          },
        },
      },
    }));

    const fivePosts = [
      buildMockPost(401, 1, '山野松林防风实测'),
      buildMockPost(402, 2, '城市红砖街头上身效果'),
      buildMockPost(403, 3, '公园木栈道轻徒步搭配'),
      buildMockPost(404, 4, '商场通勤立体剪裁细节'),
      buildMockPost(405, 5, '湖畔大风天防风锁温表现'),
    ];

    const html = renderToStaticMarkup(
      <JdOutfitSelectionGallery
        posts={fivePosts}
        activePostId={401}
        maxSlots={5}
        onSelectPost={vi.fn()}
      />,
    );

    expect(html).toContain('场景多样：5/5 不重样');
    expect(html).toContain('4K四宫格');
    expect(html).toContain('端侧 5 席精选预览 · 已产 5/5 组');
    expect(html).toContain('data-testid="gallery-slot-tile-2"');
    expect(html).toContain('data-testid="gallery-slot-tile-3"');
    expect(html).toContain('data-testid="gallery-slot-tile-4"');
    expect(html).toContain('data-testid="gallery-slot-tile-5"');
    expect(html).toContain('4图');
    expect(html).not.toContain('待生成新组');
    expect(html).not.toContain('镜2');
    expect(html).not.toContain('镜3');
    expect(html).not.toContain('镜4');
  });

  it('renders clean symmetric dual-column gallery without mobile frame or placeholders in auditMode', () => {
    hookRuntime.activeFocusedId = 364;
    hookRuntime.recipeList = [
      {
        data: {
          mode: 'grid',
          selected_assets: {
            env_sheet: {
              scene_group_id: 'ENV-DYN-GRP-0001',
              space_type: 'outdoor_nature',
              lighting: { title: '林间漫射光' },
            },
            persona_card: {
              asset_uid: 'persona:PERSONA-DYN-M-YOUNG-001',
              gender: '男',
            },
          },
        },
      },
    ];

    const singlePost = buildMockPost(
      364,
      1,
      '山风刮脸的初冬，空间灰硬壳真扛风',
    );

    const html = renderToStaticMarkup(
      <JdOutfitSelectionGallery
        posts={[singlePost]}
        activePostId={364}
        maxSlots={2}
        auditMode
        canAudit
        onSelectPost={vi.fn()}
        onAuditPost={vi.fn()}
      />,
    );

    expect(html).toContain('同品多篇对照');
    expect(html).toContain('槽位 #1');
    expect(html).toContain('单篇精审');
    expect(html).not.toContain('data-testid="gallery-hero-slot"');
    expect(html).not.toContain('立即购买');
    expect(html).not.toContain('未开启配额');
    expect(html).not.toContain('4K四宫格');
    expect(html).not.toContain('林间漫射光');
    expect(html).not.toContain('通过本条');
    expect(html).not.toContain('驳回本条');
  });
});
