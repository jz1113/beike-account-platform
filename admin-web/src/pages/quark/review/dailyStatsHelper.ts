import type { QuarkReviewDailyOrgStat } from '@/services/manage/types';

/**
 * 计算合作机构当日终审通过率（%）：当日通过数量 / 当日终审合计数量，保留最多 1 位小数。
 */
export function calcOrgDailyApproveRate(
  stat: Pick<QuarkReviewDailyOrgStat, 'approved' | 'total'>,
): number {
  const approved = Number(stat.approved) || 0;
  const total = Number(stat.total) || 0;
  if (approved <= 0 || total <= 0) {
    return 0;
  }
  return Math.round((approved / total) * 1000) / 10;
}
