import type { JdSkuPoolItem } from '@/services/manage/types';

/**
 * 判断商品是否处于「AI 筛图零命中、待人工挑图」回捞态。
 */
export function isJdImageFilterSalvage(
  sku?: Partial<JdSkuPoolItem> | null,
): boolean {
  if (!sku) return false;
  return (
    (sku.imageFilter?.status || '').trim().toLowerCase() === 'manual_salvage'
  );
}

/**
 * 判断商品是否处于「多视图生成失败、待人工复核采用或删除」回捞态。
 * 若同时存在筛图零匹配，仍优先归为挑图回捞，避免未过筛图商品直接采用多视图。
 */
export function isJdMultiviewFailedSalvage(
  sku?: Partial<JdSkuPoolItem> | null,
): boolean {
  if (!sku || isJdImageFilterSalvage(sku)) return false;
  return (sku.multiview?.status || '').trim().toLowerCase() === 'failed';
}

/**
 * 判断商品是否属于人工回捞池（筛图零匹配 或 多视图生成失败）。
 */
export function isJdManualSalvageSku(
  sku?: Partial<JdSkuPoolItem> | null,
): boolean {
  return isJdImageFilterSalvage(sku) || isJdMultiviewFailedSalvage(sku);
}

export type JdSalvageSourceFilter = 'all' | 'multiview_failed' | 'image_filter';

/**
 * 规范化人工回捞池来源子标签。
 */
export function normalizeJdSalvageSourceFilter(
  raw?: string | null,
): JdSalvageSourceFilter {
  if (raw === 'multiview_failed' || raw === 'image_filter') {
    return raw;
  }
  return 'all';
}

/**
 * 按回捞来源子标签过滤商品列表。
 */
export function filterJdSalvageItemsBySource<T extends Partial<JdSkuPoolItem>>(
  items: T[],
  source: JdSalvageSourceFilter,
): T[] {
  if (source === 'multiview_failed') {
    return items.filter((it) => isJdMultiviewFailedSalvage(it));
  }
  if (source === 'image_filter') {
    return items.filter((it) => isJdImageFilterSalvage(it));
  }
  return items;
}

/**
 * 解析人工回捞池右上角快速按钮的作用范围：
 * - salvageTargets：用于「去回捞」连续跳转的有序目标列表；
 * - multiviewRetryIds：仅包含多视图失败且未在生成中的 SKU ID，用于「重跑多视图」。
 */
export function resolveJdSalvageQuickTargets<
  T extends Partial<JdSkuPoolItem> & { id: number },
>(
  displayedItems: T[],
  selectedKeys: readonly (string | number | bigint)[],
): {
  salvageTargets: T[];
  multiviewRetryIds: number[];
} {
  const selectedSet = new Set(
    selectedKeys
      .map((k) => Number(k))
      .filter((n) => Number.isFinite(n) && n > 0),
  );
  const salvageTargets =
    selectedSet.size > 0
      ? displayedItems.filter((it) => selectedSet.has(it.id))
      : displayedItems;
  const multiviewRetryIds = salvageTargets
    .filter(
      (it) =>
        isJdMultiviewFailedSalvage(it) &&
        !it.autoProducing &&
        it.multiview?.status !== 'generating',
    )
    .map((it) => it.id);
  return { salvageTargets, multiviewRetryIds };
}
