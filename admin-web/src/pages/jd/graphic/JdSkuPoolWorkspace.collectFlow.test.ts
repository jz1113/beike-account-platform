import { describe, expect, it } from 'vitest';
import type { JdSkuPoolItem } from '@/services/manage/types';
import { getCollectFlow } from './JdSkuPoolWorkspace';

function makeSku(overrides: Partial<JdSkuPoolItem> = {}): JdSkuPoolItem {
  return {
    id: 1,
    skuId: '100001',
    skuName: '测试商品',
    catL1: '服饰内衣',
    catL2: '男装',
    catL3: '羽绒服',
    maxCount: 1,
    assignDate: '2026-12-01',
    sourceSheet: '测试表.xlsx',
    nodeKey: 'node-1',
    nodeIndex: 1,
    nodeLabel: '第 1 节点',
    nodeRange: '12.01 - 12.03',
    dayInNode: 1,
    collectedTitle: '测试商品',
    productUrl: 'https://item.jd.com/100001.html',
    coverUrl: '',
    price: 199,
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
    ...overrides,
  };
}

describe('getCollectFlow 商详状态判定', () => {
  it('已采集但未筛选（无 imageFilter / none / rule_cleaned）显示橘黄色「已采集」', () => {
    expect(getCollectFlow(makeSku())).toEqual({
      label: '已采集',
      tone: 'orange',
    });
    expect(
      getCollectFlow(makeSku({ imageFilter: { status: 'none' } })),
    ).toEqual({
      label: '已采集',
      tone: 'orange',
    });
    expect(
      getCollectFlow(makeSku({ imageFilter: { status: 'rule_cleaned' } })),
    ).toEqual({
      label: '已采集',
      tone: 'orange',
    });
  });

  it('已通过 AI 筛选或人工确认显示绿色「已筛选」', () => {
    expect(
      getCollectFlow(makeSku({ imageFilter: { status: 'ai_filtered' } })),
    ).toEqual({
      label: '已筛选',
      tone: 'green',
    });
    expect(
      getCollectFlow(makeSku({ imageFilter: { status: 'manual_verified' } })),
    ).toEqual({
      label: '已筛选',
      tone: 'green',
    });
  });

  it('无匹配待回捞仍优先显示橘黄色「无匹配 待回捞」', () => {
    expect(
      getCollectFlow(makeSku({ imageFilter: { status: 'manual_salvage' } })),
    ).toEqual({
      label: '无匹配 待回捞',
      tone: 'orange',
    });
  });

  it('多视图生成失败自动归入待回捞并显示红色「多视图失败 待回捞」', () => {
    expect(
      getCollectFlow(
        makeSku({
          imageFilter: { status: 'ai_filtered' },
          multiview: {
            status: 'failed',
            error: '质检未通过',
            hasSide: false,
            hasBack: false,
          },
        }),
      ),
    ).toEqual({
      label: '多视图失败 待回捞',
      tone: 'red',
    });
  });

  it('待采集、重试中、失败放弃及人工建档状态保持不变', () => {
    expect(getCollectFlow(makeSku({ collectStatus: 'pending' }))).toEqual({
      label: '商详 待采集',
      tone: 'gold',
    });
    expect(
      getCollectFlow(makeSku({ collectStatus: 'pending', collectAttempts: 3 })),
    ).toEqual({
      label: '待采 (3/10)',
      tone: 'gold',
    });
    expect(getCollectFlow(makeSku({ collectStatus: 'failed' }))).toEqual({
      label: '超10次 已放弃',
      tone: 'red',
    });
    expect(getCollectFlow(makeSku({ collectStatus: 'manual' }))).toEqual({
      label: '人工 已建档',
      tone: 'blue',
    });
  });
});
