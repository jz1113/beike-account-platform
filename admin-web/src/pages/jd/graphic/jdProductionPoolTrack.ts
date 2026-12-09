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
  autoProducing?: boolean;
  multiview?: { status?: string; url?: string } | null;
}

export interface JdProductionFacetFields extends JdProductionCountFields {
  catL1?: string;
  catL2?: string;
  catL3?: string;
}

export interface JdProductionFacetFilter {
  catL1: string;
  catL2: string;
  catL3: string;
  maxCount: number;
}

export interface JdProductionFilterMeta {
  l1List: string[];
  l1Counts: Record<string, number>;
  l2List: string[];
  l2Counts: Record<string, number>;
  l3List: string[];
  l3Counts: Record<string, number>;
  maxList: number[];
  maxCounts: Record<string, number>;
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
 * 判定 SKU 当前是否正在后台排队或生成（自动流水线或 16:9 多视图生成中）。
 */
export function isJdSkuActivelyProducing(r: JdProductionCountFields): boolean {
  return Boolean(r.autoProducing || r.multiview?.status === 'generating');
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
      return (
        !isJdSkuActivelyProducing(r) && r.producedCount < getTargetSlotCount(r)
      );
    case 'producing':
      return isJdSkuActivelyProducing(r);
    case 'pending_audit':
      return r.pendingCount > 0;
    case 'fulfilled':
      return r.approvedCount > 0;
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
 * 获取 SKU 生效的三级类目（缺省时回退二级类目）。
 */
export function getEffectiveCatL3(
  r: Pick<JdProductionFacetFields, 'catL2' | 'catL3'>,
): string {
  return r.catL3 || r.catL2 || '';
}

/**
 * 获取 SKU 生效的可制条数档位（限制在 1~5 之间）。
 */
export function getEffectiveMaxCount(
  r: Pick<JdProductionFacetFields, 'maxCount'>,
): number {
  return Math.min(5, Math.max(1, r.maxCount || 1));
}

/**
 * 按一级/二级/三级类目与可制数过滤制作池商品列表。
 */
export function filterJdProductionItemsByFacets<
  T extends JdProductionFacetFields,
>(items: T[], filter: JdProductionFacetFilter): T[] {
  return items.filter((r) => {
    if (filter.catL1 !== 'ALL' && r.catL1 !== filter.catL1) {
      return false;
    }
    if (filter.catL2 !== 'ALL' && r.catL2 !== filter.catL2) {
      return false;
    }
    if (filter.catL3 !== 'ALL' && getEffectiveCatL3(r) !== filter.catL3) {
      return false;
    }
    if (filter.maxCount > 0 && getEffectiveMaxCount(r) !== filter.maxCount) {
      return false;
    }
    return true;
  });
}

function sortCategoryKeysByCount(m: Record<string, number>): string[] {
  return Object.keys(m).sort((a, b) => m[b] - m[a] || a.localeCompare(b, 'zh'));
}

/**
 * 基于当前制作池状态胶囊与上级类目，动态聚合有数据的筛选项（有啥筛啥）。
 */
export function buildJdProductionFilterMeta<T extends JdProductionFacetFields>(
  allReadyItems: T[],
  track: ProductionTrackKey,
  filter: JdProductionFacetFilter,
): JdProductionFilterMeta {
  const trackItems = filterJdProductionItemsByTrack(allReadyItems, track);
  const l1Counts: Record<string, number> = {};
  const l2Counts: Record<string, number> = {};
  const l3Counts: Record<string, number> = {};
  const maxCounts: Record<string, number> = {};

  for (const r of trackItems) {
    if (r.catL1) {
      l1Counts[r.catL1] = (l1Counts[r.catL1] || 0) + 1;
    }
    const matchL1 = filter.catL1 === 'ALL' || r.catL1 === filter.catL1;
    if (matchL1 && r.catL2) {
      l2Counts[r.catL2] = (l2Counts[r.catL2] || 0) + 1;
    }
    const matchL2 = filter.catL2 === 'ALL' || r.catL2 === filter.catL2;
    const effL3 = getEffectiveCatL3(r);
    if (matchL1 && matchL2 && effL3) {
      l3Counts[effL3] = (l3Counts[effL3] || 0) + 1;
    }
    const matchL3 = filter.catL3 === 'ALL' || effL3 === filter.catL3;
    if (matchL1 && matchL2 && matchL3) {
      const mk = String(getEffectiveMaxCount(r));
      maxCounts[mk] = (maxCounts[mk] || 0) + 1;
    }
  }

  const l1List = sortCategoryKeysByCount(l1Counts);
  if (filter.catL1 !== 'ALL' && l1Counts[filter.catL1] === undefined) {
    l1Counts[filter.catL1] = 0;
    l1List.push(filter.catL1);
  }

  const l2List = sortCategoryKeysByCount(l2Counts);
  if (filter.catL2 !== 'ALL' && l2Counts[filter.catL2] === undefined) {
    l2Counts[filter.catL2] = 0;
    l2List.push(filter.catL2);
  }

  const l3List = sortCategoryKeysByCount(l3Counts);
  if (filter.catL3 !== 'ALL' && l3Counts[filter.catL3] === undefined) {
    l3Counts[filter.catL3] = 0;
    l3List.push(filter.catL3);
  }

  const maxList = [1, 2, 3, 4, 5].filter(
    (n) => (maxCounts[String(n)] || 0) > 0,
  );
  if (filter.maxCount > 0 && !maxList.includes(filter.maxCount)) {
    maxCounts[String(filter.maxCount)] = 0;
    maxList.push(filter.maxCount);
  }

  return {
    l1List,
    l1Counts,
    l2List,
    l2Counts,
    l3List,
    l3Counts,
    maxList,
    maxCounts,
  };
}

/**
 * 解析卡片视图左下角状态标签的颜色语义与文案。
 */
export function resolveJdProductionCardStatusMeta(r: JdProductionCountFields): {
  tone: JdProductionCardTone;
  label: string;
} {
  if (isJdSkuActivelyProducing(r)) {
    return { tone: 'blue', label: '制作中' };
  }
  if (r.producedCount === 0) {
    if (r.multiview?.status === 'failed') {
      return { tone: 'red', label: '多视图失败' };
    }
    return { tone: 'neutral', label: '待制作' };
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
  if (r.approvedCount > 0) {
    return {
      tone: 'green',
      label: `已过审 ${r.approvedCount}/${getTargetSlotCount(r)}`,
    };
  }
  return {
    tone: 'neutral',
    label: `待补做 ${r.producedCount}/${getTargetSlotCount(r)}`,
  };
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
  if (r.approvedCount > 0) {
    return '#16a34a';
  }
  return '#2563eb';
}

export interface JdProductionStageRetryTargets {
  multiviewIds: number[];
  multiviewFailedCount: number;
  multiviewPendingCount: number;
  postIds: number[];
}

/**
 * 判定商品是否已完成 16:9 多视图锚点生成。
 */
export function isJdSkuMultiviewAnchorReady(
  r: Pick<JdProductionCountFields, 'multiview'>,
): boolean {
  return r.multiview?.status === 'ready' && Boolean(r.multiview?.url);
}

/**
 * 按制作阶段精准拆解待重试/补做商品：
 * - 多视图未就绪（待生成或生成失败）归入 multiviewIds；
 * - 多视图已就绪且仍有缺口或被驳回槽位归入 postIds；
 * - 正在后台制作中或生成中的项不重复计入。
 */
export function partitionJdProductionRetryTargets<
  T extends JdProductionCountFields & { id: number },
>(items: T[]): JdProductionStageRetryTargets {
  const multiviewIds: number[] = [];
  const postIds: number[] = [];
  let multiviewFailedCount = 0;
  let multiviewPendingCount = 0;

  for (const r of items) {
    if (!r?.id || isJdSkuActivelyProducing(r)) {
      continue;
    }
    if (!isJdSkuMultiviewAnchorReady(r)) {
      multiviewIds.push(r.id);
      if (r.multiview?.status === 'failed') {
        multiviewFailedCount += 1;
      } else {
        multiviewPendingCount += 1;
      }
      continue;
    }
    if (r.producedCount < getTargetSlotCount(r) || r.rejectedCount > 0) {
      postIds.push(r.id);
    }
  }

  return {
    multiviewIds,
    multiviewFailedCount,
    multiviewPendingCount,
    postIds,
  };
}
