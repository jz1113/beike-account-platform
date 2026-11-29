import type { ProductWidgetData } from '@client/shared/media/creationTypes';

/** Identifies image galleries stored by older versions in productWidget. */
export function isArchivedImageGallery(widget: ProductWidgetData): boolean {
  return ['social', 'xiaohongshu', 'douyin', 'kuaishou', 'weibo'].includes(widget.platform);
}

export function readProductWidget(value: unknown): ProductWidgetData | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined;
  const widget = value as Record<string, unknown>;
  if (typeof widget.title !== 'string') return undefined;
  if (widget.platform === undefined && Array.isArray(widget.imageSources) && Array.isArray(widget.allImages)) {
    // Older gallery snapshots predate the platform discriminator.
    return { ...widget, platform: 'social', itemId: '', detailImages: [], skuImages: [] } as unknown as ProductWidgetData;
  }
  if (typeof widget.platform !== 'string' || typeof widget.itemId !== 'string') return undefined;
  return widget as unknown as ProductWidgetData;
}
