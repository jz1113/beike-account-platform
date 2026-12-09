import { describe, expect, it } from 'vitest';
import type { JdSkuPoolItem } from '@/services/manage/types';
import { pickNextSalvageSku } from './JdSkuDetailStudio';
import {
  filterJdSalvageItemsBySource,
  normalizeJdSalvageSourceFilter,
  resolveJdSalvageQuickTargets,
} from './jdSalvageHelpers';

function makeSalvageSku(id: number): JdSkuPoolItem {
  return {
    id,
    skuId: String(100000 + id),
    skuName: `回捞商品-${id}`,
    catL1: '服饰内衣',
    catL2: '男装',
    catL3: '卫衣',
    maxCount: 1,
    assignDate: '2026-12-01',
    sourceSheet: '测试表.xlsx',
    nodeKey: 'node-1',
    nodeIndex: 1,
    nodeLabel: '第 1 节点',
    nodeRange: '12.01 - 12.03',
    dayInNode: 1,
    collectedTitle: `回捞商品-${id}`,
    productUrl: `https://item.jd.com/${100000 + id}.html`,
    coverUrl: '',
    price: 99,
    brand: '测试品牌',
    shopName: '测试店铺',
    mainImages: [],
    skuImages: [],
    detailImages: [],
    props: {},
    directions: [],
    collectStatus: 'success',
    collectSource: 'wanbang',
    collectError: '',
    collectedAt: 0,
    orgId: 0,
    orgName: '',
    creatorId: 1,
    creatorName: '管理员',
    createdAt: 0,
    updatedAt: 0,
    producedCount: 0,
    approvedCount: 0,
    excellentCount: 0,
    pendingCount: 0,
    rejectedCount: 0,
    items: [],
    imageFilter: { status: 'manual_salvage' },
  };
}

describe('pickNextSalvageSku 人工回捞自动跳转选品逻辑', () => {
  it('按原列表顺序推进到下一条待回捞商品', () => {
    const prev = [makeSalvageSku(10), makeSalvageSku(20), makeSalvageSku(30)];
    const fresh = [makeSalvageSku(20), makeSalvageSku(30)];
    expect(pickNextSalvageSku(prev, fresh, 10)?.id).toBe(20);
  });

  it('后继首项已被并发处理时，顺延至后续首个仍在队列的商品', () => {
    const prev = [
      makeSalvageSku(10),
      makeSalvageSku(20),
      makeSalvageSku(30),
      makeSalvageSku(40),
    ];
    const fresh = [makeSalvageSku(10), makeSalvageSku(30), makeSalvageSku(40)];
    expect(pickNextSalvageSku(prev, fresh, 10)?.id).toBe(30);
  });

  it('处理列表末尾项且前序仍有未回捞商品时，自动回绕到首条剩余商品', () => {
    const prev = [makeSalvageSku(10), makeSalvageSku(20), makeSalvageSku(30)];
    const fresh = [makeSalvageSku(10), makeSalvageSku(20)];
    expect(pickNextSalvageSku(prev, fresh, 30)?.id).toBe(10);
  });

  it('初始队列尚无 currentSkuId 时，直接取最新队列首条剩余商品', () => {
    const fresh = [makeSalvageSku(10), makeSalvageSku(55), makeSalvageSku(66)];
    expect(pickNextSalvageSku([], fresh, 10)?.id).toBe(55);
  });

  it('最后一条待回捞商品处理完毕时返回 null 以返回列表', () => {
    const prev = [makeSalvageSku(10)];
    const fresh = [makeSalvageSku(10)];
    expect(pickNextSalvageSku(prev, fresh, 10)).toBeNull();
    expect(pickNextSalvageSku(prev, [], 10)).toBeNull();
  });
});

function makeMultiviewFailedSku(
  id: number,
  extra?: Partial<JdSkuPoolItem>,
): JdSkuPoolItem {
  return {
    ...makeSalvageSku(id),
    imageFilter: { status: 'ai_filtered' },
    multiview: {
      status: 'failed',
      hasSide: false,
      hasBack: false,
      error: '质检不通过',
    },
    ...extra,
  };
}

describe('人工回捞来源过滤与快速按钮目标解析', () => {
  it('规范化回捞来源子标签，非法值回退为 all', () => {
    expect(normalizeJdSalvageSourceFilter(null)).toBe('all');
    expect(normalizeJdSalvageSourceFilter('')).toBe('all');
    expect(normalizeJdSalvageSourceFilter('unknown')).toBe('all');
    expect(normalizeJdSalvageSourceFilter('multiview_failed')).toBe(
      'multiview_failed',
    );
    expect(normalizeJdSalvageSourceFilter('image_filter')).toBe('image_filter');
  });

  it('按来源子标签准确过滤筛图零匹配与多视图失败项', () => {
    const filterItem = makeSalvageSku(1);
    const mvFailedItem = makeMultiviewFailedSku(2);
    const bothItem = makeSalvageSku(3);
    bothItem.multiview = { status: 'failed', hasSide: false, hasBack: false };
    const list = [filterItem, mvFailedItem, bothItem];

    expect(filterJdSalvageItemsBySource(list, 'all').map((it) => it.id)).toEqual(
      [1, 2, 3],
    );
    expect(
      filterJdSalvageItemsBySource(list, 'multiview_failed').map((it) => it.id),
    ).toEqual([2]);
    expect(
      filterJdSalvageItemsBySource(list, 'image_filter').map((it) => it.id),
    ).toEqual([1, 3]);
  });

  it('未勾选时取全量当前列表并仅将未运行的多视图失败项纳入重跑列表', () => {
    const list = [
      makeSalvageSku(101),
      makeMultiviewFailedSku(102),
      makeMultiviewFailedSku(103, { autoProducing: true }),
      makeMultiviewFailedSku(104, {
        multiview: { status: 'generating', hasSide: false, hasBack: false },
      }),
      makeMultiviewFailedSku(105),
    ];

    const res = resolveJdSalvageQuickTargets(list, []);
    expect(res.salvageTargets.map((it) => it.id)).toEqual([
      101, 102, 103, 104, 105,
    ]);
    expect(res.multiviewRetryIds).toEqual([102, 105]);
  });

  it('勾选子集时严格限定在勾选范围并保持列表首条跳转顺序', () => {
    const list = [
      makeSalvageSku(201),
      makeMultiviewFailedSku(202),
      makeSalvageSku(203),
      makeMultiviewFailedSku(204),
    ];

    const res = resolveJdSalvageQuickTargets(list, [204, 201, 'bad']);
    expect(res.salvageTargets.map((it) => it.id)).toEqual([201, 204]);
    expect(res.multiviewRetryIds).toEqual([204]);
  });
});
