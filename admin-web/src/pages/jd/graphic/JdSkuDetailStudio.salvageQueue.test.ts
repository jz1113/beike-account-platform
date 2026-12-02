import { describe, expect, it } from 'vitest';
import type { JdSkuPoolItem } from '@/services/manage/types';
import { pickNextSalvageSku } from './JdSkuDetailStudio';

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
