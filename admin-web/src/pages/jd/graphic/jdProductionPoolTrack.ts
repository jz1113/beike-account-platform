export type ProductionTrackKey =
  | 'all'
  | 'unproduced'
  | 'producing'
  | 'pending_audit'
  | 'fulfilled'
  | 'rejected';

export interface JdProductionCountFields {
  maxCount?: number;
  producedCount: number;
  approvedCount: number;
  pendingCount: number;
  rejectedCount: number;
}

export interface JdProductionTrackCounts {
  all: number;
  unproduced: number;
  producing: number;
  pending_audit: number;
  fulfilled: number;
  rejected: number;
}

export type JdProductionCardTone =
  | 'neutral'
  | 'red'
  | 'gold'
  | 'green'
  | 'blue';

/**
 * 获取 SKU 的目标可制槽位数（至少为 1）。
 */
export function getTargetSlotCount(
  r: Pick<JdProductionCountFields, 'maxCount'>,
): number {
  return Math.max(1, r.maxCount || 1);
}

/**
 * 判定 SKU 是否真正达标：过审篇数达到目标可制数，且无待审、无驳回。
 */
export function isJdSkuFulfilled(r: JdProductionCountFields): boolean {
  const target = getTargetSlotCount(r);
  return (
    r.approvedCount >= target && r.pendingCount === 0 && r.rejectedCount === 0
  );
}

function matchesJdProductionTrack(
  r: JdProductionCountFields,
  track: ProductionTrackKey,
): boolean {
  switch (track) {
    case 'unproduced':
      return r.producedCount === 0;
    case 'producing':
      return r.producedCount > 0 && r.producedCount < getTargetSlotCount(r);
    case 'pending_audit':
      return r.pendingCount > 0;
    case 'fulfilled':
      return isJdSkuFulfilled(r);
    case 'rejected':
      return r.rejectedCount > 0;
    default:
      return true;
  }
}

/**
 * 统计制作池各状态分组的商品数量。
 */
export function computeJdProductionTrackCounts<
  T extends JdProductionCountFields,
>(items: T[]): JdProductionTrackCounts {
  const counts: JdProductionTrackCounts = {
    all: items.length,
    unproduced: 0,
    producing: 0,
    pending_audit: 0,
    fulfilled: 0,
    rejected: 0,
  };
  for (const r of items) {
    if (matchesJdProductionTrack(r, 'unproduced')) counts.unproduced += 1;
    if (matchesJdProductionTrack(r, 'producing')) counts.producing += 1;
    if (matchesJdProductionTrack(r, 'pending_audit')) counts.pending_audit += 1;
    if (matchesJdProductionTrack(r, 'fulfilled')) counts.fulfilled += 1;
    if (matchesJdProductionTrack(r, 'rejected')) counts.rejected += 1;
  }
  return counts;
}

/**
 * 按当前选中的制作池分组过滤商品列表。
 */
export function filterJdProductionItemsByTrack<
  T extends JdProductionCountFields,
>(items: T[], track: ProductionTrackKey): T[] {
  if (track === 'all') return items;
  return items.filter((r) => matchesJdProductionTrack(r, track));
}

/**
 * 解析卡片视图左下角状态标签的颜色语义与文案。
 */
export function resolveJdProductionCardStatusMeta(r: JdProductionCountFields): {
  tone: JdProductionCardTone;
  label: string;
} {
  if (r.producedCount === 0) {
    return { tone: 'neutral', label: '待自动化制作' };
  }
  if (r.rejectedCount > 0) {
    return { tone: 'red', label: `驳回 ${r.rejectedCount}` };
  }
  if (r.pendingCount > 0) {
    return { tone: 'gold', label: `待审 ${r.pendingCount}` };
  }
  if (isJdSkuFulfilled(r)) {
    return { tone: 'green', label: '已达标' };
  }
  return { tone: 'blue', label: '制作中' };
}

/**
 * 解析表格「制作进度（产出 / 目标）」进度条背景色。
 */
export function resolveJdProductionBarColor(
  r: JdProductionCountFields,
): string {
  if (isJdSkuFulfilled(r)) {
    return '#16a34a';
  }
  if (r.rejectedCount > 0) {
    return '#dc2626';
  }
  if (r.pendingCount > 0) {
    return '#d97706';
  }
  return '#2563eb';
}
