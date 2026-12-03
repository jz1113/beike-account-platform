import { describe, expect, it } from 'vitest';
import {
  computeJdProductionTrackCounts,
  filterJdProductionItemsByTrack,
  type JdProductionCountFields,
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

  it('多槽位部分过审（maxCount=2）在全部过审前不计入已达标', () => {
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
      fulfilled: 0,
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
});
