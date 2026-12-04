import { describe, expect, it } from 'vitest';
import { calcOrgDailyApproveRate } from './dailyStatsHelper';

describe('dailyStatsHelper', () => {
  it('按 当日通过数量 / 当日终审合计数量 计算当日通过率并保留最多 1 位小数', () => {
    expect(calcOrgDailyApproveRate({ approved: 0, total: 17 })).toBe(0);
    expect(calcOrgDailyApproveRate({ approved: 0, total: 0 })).toBe(0);
    expect(calcOrgDailyApproveRate({ approved: 17, total: 17 })).toBe(100);
    expect(calcOrgDailyApproveRate({ approved: 14, total: 18 })).toBe(77.8);
    expect(calcOrgDailyApproveRate({ approved: 4, total: 11 })).toBe(36.4);
  });
});
