import { describe, expect, it } from 'vitest';
import {
  buildJdProductionFilterMeta,
  computeJdProductionTrackCounts,
  filterJdProductionItemsByFacets,
  filterJdProductionItemsByTrack,
  type JdProductionCountFields,
  type JdProductionFacetFields,
  partitionJdProductionRetryTargets,
  resolveJdProductionBarColor,
  resolveJdProductionCardStatusMeta,
} from './jdProductionPoolTrack';

describe('jdProductionPoolTrack', () => {
  it('真实库内 131 个商品（90 未制作 + 41 待审）不应将未审核成片计入已达标', () => {
    const unproduced: JdProductionCountFields[] = Array.from(
      { length: 90 },
      () => ({
        maxCount: 1,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
      }),
    );
    const pendingItems: JdProductionCountFields[] = Array.from(
      { length: 41 },
      () => ({
        maxCount: 1,
        producedCount: 1,
        approvedCount: 0,
        pendingCount: 1,
        rejectedCount: 0,
      }),
    );
    const items = [...unproduced, ...pendingItems];

    const counts = computeJdProductionTrackCounts(items);
    expect(counts).toEqual({
      all: 131,
      unproduced: 90,
      producing: 0,
      pending_audit: 41,
      fulfilled: 0,
      rejected: 0,
    });
    expect(filterJdProductionItemsByTrack(items, 'fulfilled')).toHaveLength(0);
    expect(filterJdProductionItemsByTrack(items, 'pending_audit')).toHaveLength(
      41,
    );

    expect(resolveJdProductionBarColor(pendingItems[0])).toBe('#d97706');
    expect(resolveJdProductionCardStatusMeta(pendingItems[0])).toEqual({
      tone: 'gold',
      label: '待审 1',
    });
  });

  it('审核通过 10 个后：pending_audit=31、fulfilled=10，过审项进度条绿色且卡片显示已达标', () => {
    const unproduced: JdProductionCountFields[] = Array.from(
      { length: 90 },
      () => ({
        maxCount: 1,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
      }),
    );
    const pendingItems: JdProductionCountFields[] = Array.from(
      { length: 31 },
      () => ({
        maxCount: 1,
        producedCount: 1,
        approvedCount: 0,
        pendingCount: 1,
        rejectedCount: 0,
      }),
    );
    const approvedItems: JdProductionCountFields[] = Array.from(
      { length: 10 },
      () => ({
        maxCount: 1,
        producedCount: 1,
        approvedCount: 1,
        pendingCount: 0,
        rejectedCount: 0,
      }),
    );
    const items = [...unproduced, ...pendingItems, ...approvedItems];

    const counts = computeJdProductionTrackCounts(items);
    expect(counts.pending_audit).toBe(31);
    expect(counts.fulfilled).toBe(10);
    expect(filterJdProductionItemsByTrack(items, 'fulfilled')).toHaveLength(10);

    expect(resolveJdProductionBarColor(approvedItems[0])).toBe('#16a34a');
    expect(resolveJdProductionCardStatusMeta(approvedItems[0])).toEqual({
      tone: 'green',
      label: '已达标',
    });
  });

  it('多槽位部分过审（maxCount=2）即计入已过审且待补做不漏导，全满额过审标为已达标', () => {
    const partial: JdProductionCountFields = {
      maxCount: 2,
      producedCount: 2,
      approvedCount: 1,
      pendingCount: 1,
      rejectedCount: 0,
    };
    expect(computeJdProductionTrackCounts([partial])).toEqual({
      all: 1,
      unproduced: 0,
      producing: 0,
      pending_audit: 1,
      fulfilled: 1,
      rejected: 0,
    });

    const completed: JdProductionCountFields = {
      maxCount: 2,
      producedCount: 2,
      approvedCount: 2,
      pendingCount: 0,
      rejectedCount: 0,
    };
    expect(computeJdProductionTrackCounts([completed])).toEqual({
      all: 1,
      unproduced: 0,
      producing: 0,
      pending_audit: 0,
      fulfilled: 1,
      rejected: 0,
    });
    expect(resolveJdProductionCardStatusMeta(completed)).toEqual({
      tone: 'green',
      label: '已达标',
    });

    const activeQueueItem: JdProductionCountFields = {
      maxCount: 2,
      producedCount: 0,
      approvedCount: 0,
      pendingCount: 0,
      rejectedCount: 0,
      autoProducing: true,
    };
    const stalledPartialItem: JdProductionCountFields = {
      maxCount: 3,
      producedCount: 1,
      approvedCount: 1,
      pendingCount: 0,
      rejectedCount: 0,
      autoProducing: false,
    };
    expect(
      computeJdProductionTrackCounts([activeQueueItem, stalledPartialItem]),
    ).toEqual({
      all: 2,
      unproduced: 1,
      producing: 1,
      pending_audit: 0,
      fulfilled: 1,
      rejected: 0,
    });
    expect(resolveJdProductionCardStatusMeta(activeQueueItem)).toEqual({
      tone: 'blue',
      label: '制作中',
    });
    expect(resolveJdProductionCardStatusMeta(stalledPartialItem)).toEqual({
      tone: 'green',
      label: '已过审 1/3',
    });
  });

  it('驳回场景：rejected=1、fulfilled=0，卡片显示驳回 1 且进度条红色', () => {
    const rejectedItem: JdProductionCountFields = {
      maxCount: 1,
      producedCount: 1,
      approvedCount: 0,
      pendingCount: 0,
      rejectedCount: 1,
    };
    const counts = computeJdProductionTrackCounts([rejectedItem]);
    expect(counts.rejected).toBe(1);
    expect(counts.fulfilled).toBe(0);
    expect(filterJdProductionItemsByTrack([rejectedItem], 'rejected')).toEqual([
      rejectedItem,
    ]);
    expect(resolveJdProductionCardStatusMeta(rejectedItem)).toEqual({
      tone: 'red',
      label: '驳回 1',
    });
    expect(resolveJdProductionBarColor(rejectedItem)).toBe('#dc2626');
  });

  it('按制作池状态与级联类目动态收敛筛选选项（有啥筛啥）', () => {
    const sampleItems: JdProductionFacetFields[] = [
      // 待审核：冲锋衣裤 2 条、户外照明 3 条
      {
        catL1: '运动户外',
        catL2: '户外服饰',
        catL3: '冲锋衣裤',
        maxCount: 1,
        producedCount: 1,
        approvedCount: 0,
        pendingCount: 1,
        rejectedCount: 0,
      },
      {
        catL1: '运动户外',
        catL2: '户外服饰',
        catL3: '冲锋衣裤',
        maxCount: 3,
        producedCount: 3,
        approvedCount: 0,
        pendingCount: 3,
        rejectedCount: 0,
      },
      {
        catL1: '运动户外',
        catL2: '户外照明',
        catL3: '',
        maxCount: 1,
        producedCount: 1,
        approvedCount: 0,
        pendingCount: 1,
        rejectedCount: 0,
      },
      {
        catL1: '运动户外',
        catL2: '户外照明',
        catL3: '',
        maxCount: 1,
        producedCount: 1,
        approvedCount: 0,
        pendingCount: 1,
        rejectedCount: 0,
      },
      {
        catL1: '运动户外',
        catL2: '户外照明',
        catL3: '',
        maxCount: 3,
        producedCount: 3,
        approvedCount: 0,
        pendingCount: 3,
        rejectedCount: 0,
      },
      // 待制作：跑步鞋、卫衣/套头衫、数码配件（不应出现在待审核筛选中）
      {
        catL1: '运动户外',
        catL2: '运动鞋',
        catL3: '跑步鞋',
        maxCount: 2,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
      },
      {
        catL1: '运动户外',
        catL2: '运动服饰',
        catL3: '卫衣/套头衫',
        maxCount: 5,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
      },
      {
        catL1: '数码电子',
        catL2: '数码配件',
        catL3: '充电宝',
        maxCount: 4,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
      },
    ];

    // 1. 切到 pending_audit 时，只返回待审核里真实存在的类目与数量
    const pendingMeta = buildJdProductionFilterMeta(
      sampleItems,
      'pending_audit',
      {
        catL1: 'ALL',
        catL2: 'ALL',
        catL3: 'ALL',
        maxCount: 0,
      },
    );
    expect(pendingMeta.l1List).toEqual(['运动户外']);
    expect(pendingMeta.l1Counts).toEqual({ 运动户外: 5 });
    expect(pendingMeta.l2List).toEqual(['户外照明', '户外服饰']);
    expect(pendingMeta.l2Counts).toEqual({ 户外照明: 3, 户外服饰: 2 });
    expect(pendingMeta.l3List).toEqual(['户外照明', '冲锋衣裤']);
    expect(pendingMeta.l3Counts).toEqual({ 户外照明: 3, 冲锋衣裤: 2 });
    // 不含 2/4/5 条（它们只存在于待制作商品中）
    expect(pendingMeta.maxList).toEqual([1, 3]);
    expect(pendingMeta.maxCounts).toEqual({ '1': 3, '3': 2 });

    // 2. 选中 catL1 / catL2 后级联收敛
    const cascadeMeta = buildJdProductionFilterMeta(
      sampleItems,
      'pending_audit',
      {
        catL1: '运动户外',
        catL2: '户外服饰',
        catL3: 'ALL',
        maxCount: 0,
      },
    );
    expect(cascadeMeta.l3List).toEqual(['冲锋衣裤']);
    expect(cascadeMeta.l3Counts).toEqual({ 冲锋衣裤: 2 });
    expect(cascadeMeta.maxList).toEqual([1, 3]);
    expect(cascadeMeta.maxCounts).toEqual({ '1': 1, '3': 1 });

    // 3. 选中某三级类目时，l3List 仍保留同级类目便于切换
    const selectedL3Meta = buildJdProductionFilterMeta(
      sampleItems,
      'pending_audit',
      {
        catL1: '运动户外',
        catL2: 'ALL',
        catL3: '冲锋衣裤',
        maxCount: 0,
      },
    );
    expect(selectedL3Meta.l3List).toEqual(['户外照明', '冲锋衣裤']);

    // 4. 已选条件在切换 track 后变成 0 条时，以 count=0 保留在末尾避免渲染裸值
    const emptySelectedMeta = buildJdProductionFilterMeta(
      sampleItems,
      'pending_audit',
      {
        catL1: '数码电子',
        catL2: '数码配件',
        catL3: '充电宝',
        maxCount: 4,
      },
    );
    expect(emptySelectedMeta.l1List).toEqual(['运动户外', '数码电子']);
    expect(emptySelectedMeta.l1Counts.数码电子).toBe(0);
    expect(emptySelectedMeta.l2List).toEqual(['数码配件']);
    expect(emptySelectedMeta.l2Counts.数码配件).toBe(0);
    expect(emptySelectedMeta.l3List).toEqual(['充电宝']);
    expect(emptySelectedMeta.l3Counts.充电宝).toBe(0);
    expect(emptySelectedMeta.maxList).toEqual([4]);
    expect(emptySelectedMeta.maxCounts['4']).toBe(0);

    // 5. 分面过滤结果正确
    const filtered = filterJdProductionItemsByFacets(sampleItems, {
      catL1: '运动户外',
      catL2: '户外照明',
      catL3: '户外照明',
      maxCount: 1,
    });
    expect(filtered).toHaveLength(2);
  });

  it('按阶段拆解待补做目标：区分多视图与正式生图且排除制作中项', () => {
    const items: Array<JdProductionCountFields & { id: number }> = [
      // 24 个多视图已就绪且未出正式图
      ...Array.from({ length: 24 }, (_, idx) => ({
        id: 100 + idx,
        maxCount: 1,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
        multiview: { status: 'ready', url: `/mv/${100 + idx}.jpg` },
      })),
      // 45 个多视图待生成
      ...Array.from({ length: 45 }, (_, idx) => ({
        id: 200 + idx,
        maxCount: 1,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
        multiview: { status: 'pending' },
      })),
      // 2 个多视图生成失败
      ...Array.from({ length: 2 }, (_, idx) => ({
        id: 300 + idx,
        maxCount: 1,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
        multiview: { status: 'failed' },
      })),
      // 1 个正在生成中的项（不得重复计入任何待重跑队列）
      {
        id: 999,
        maxCount: 1,
        producedCount: 0,
        approvedCount: 0,
        pendingCount: 0,
        rejectedCount: 0,
        autoProducing: true,
        multiview: { status: 'generating' },
      },
    ];

    const res = partitionJdProductionRetryTargets(items);
    expect(res.multiviewIds).toHaveLength(47);
    expect(res.multiviewFailedCount).toBe(2);
    expect(res.multiviewPendingCount).toBe(45);
    expect(res.postIds).toHaveLength(24);
    expect(res.multiviewIds).not.toContain(999);
    expect(res.postIds).not.toContain(999);
  });
});
