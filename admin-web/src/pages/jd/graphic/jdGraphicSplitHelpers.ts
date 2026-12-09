import { buildJdImageUrl } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdFilteredImageEntry,
  JdMediaFile,
  JdSkuPoolItem,
  JdVisualAssetItem,
} from '@/services/manage/types';

export const PLACEHOLDER_SLOTS = [
  'slot-1',
  'slot-2',
  'slot-3',
  'slot-4',
] as const;

export interface FinishedImageItem {
  key: string;
  url: string;
  mediaFile?: JdMediaFile;
}

export interface DeletePanelModalState {
  target: FinishedImageItem;
  panelIndex: number;
  loading: boolean;
  poseUid: string;
  poseAsset: JdVisualAssetItem | null;
  disposition: 'keep' | 'needs_adjust' | 'delete_asset';
  adjustNote: string;
}

export interface JdPartitionedImages {
  kept: JdFilteredImageEntry[];
  rejected: JdFilteredImageEntry[];
  filterStatus: string;
  filterModel?: string;
  summary?: string;
}

/**
 * 拆分当前 SKU 的「保留图」与「已剔除图」（无 imageFilter 时保持 SKU 图优先 + 主图去重）。
 */
export function partitionCollectedImages(
  sku?: JdSkuPoolItem | null,
): JdPartitionedImages {
  if (!sku) {
    return { kept: [], rejected: [], filterStatus: 'none' };
  }
  const allEntries: JdFilteredImageEntry[] = [];
  const seen = new Set<string>();
  const pushRaw = (raw?: string, source?: 'sku' | 'main') => {
    const trimmed = (raw || '').trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    allEntries.push({
      url: trimmed,
      status: 'kept',
      role: allEntries.length === 0 ? 'primary' : 'detail',
      source,
    });
  };
  for (const url of sku.skuImages || []) pushRaw(url, 'sku');
  for (const url of sku.mainImages || []) pushRaw(url, 'main');
  if (allEntries.length === 0 && sku.coverUrl) pushRaw(sku.coverUrl, 'main');

  const filter = sku.imageFilter;
  if (!filter?.entries || filter.entries.length === 0) {
    const coverTrimmed = (sku.coverUrl || '').trim();
    if (coverTrimmed && allEntries.length > 1) {
      const coverIdx = allEntries.findIndex((e) => e.url === coverTrimmed);
      if (coverIdx > 0) {
        const [picked] = allEntries.splice(coverIdx, 1);
        allEntries.unshift(picked);
      }
    }
    const normalized = allEntries.map((e, idx) => ({
      ...e,
      role: idx === 0 ? 'primary' : 'detail',
    }));
    return {
      kept: normalized,
      rejected: [],
      filterStatus: filter?.status || 'none',
      filterModel: filter?.model,
      summary: filter?.summary,
    };
  }

  const entryMap = new Map<string, JdFilteredImageEntry>();
  for (const e of filter.entries) {
    const u = (e.url || '').trim();
    if (u && !entryMap.has(u)) {
      entryMap.set(u, { ...e, url: u });
    }
  }

  const keptPrimary: JdFilteredImageEntry[] = [];
  const keptRest: JdFilteredImageEntry[] = [];
  const rejected: JdFilteredImageEntry[] = [];
  const handled = new Set<string>();

  for (const e of filter.entries) {
    const u = (e.url || '').trim();
    if (!u || handled.has(u)) continue;
    handled.add(u);
    if (e.status === 'rejected') {
      rejected.push({ ...e, url: u, status: 'rejected' });
    } else if (e.role === 'primary') {
      keptPrimary.push({ ...e, url: u, status: 'kept' });
    } else {
      keptRest.push({ ...e, url: u, status: 'kept' });
    }
  }

  // 兜底补入尚未进 filter.entries 的新图片
  for (const raw of allEntries) {
    if (!handled.has(raw.url)) {
      keptRest.push({ ...raw, status: 'kept', role: 'detail' });
    }
  }

  const kept = [...keptPrimary, ...keptRest];
  if (kept.length === 0 && allEntries.length > 0) {
    kept.push(allEntries[0]);
  }

  return {
    kept,
    rejected,
    filterStatus: filter.status || 'none',
    filterModel: filter.model,
    summary: filter.summary,
  };
}

export interface JdRecipeSkipState {
  key: string;
  skipped: boolean;
  reason?: string;
}

/**
 * 配方卡 SKIPPED 状态归约：当 key/skipped/reason 值完全一致时直接返回原对象引用，避免无效 state 更新。
 */
export function reduceRecipeSkipState(
  prev: JdRecipeSkipState | null,
  key: string,
  skipped: boolean,
  reason?: string,
): JdRecipeSkipState | null {
  if (!key) return prev;
  if (
    prev &&
    prev.key === key &&
    prev.skipped === skipped &&
    prev.reason === reason
  ) {
    return prev;
  }
  return { key, skipped, reason };
}

/**
 * 提取单篇成品的图片列表：保留 mediaFiles 原始图片顺序，无 mediaFiles 时回退 coverUrl。
 */
export function extractFinishedImages(
  post?: JdContentItem | null,
): FinishedImageItem[] {
  if (!post) return [];
  const imageMedia = (post.mediaFiles || []).filter(
    (mf) => mf.url && (!mf.mimeType || mf.mimeType.startsWith('image/')),
  );
  if (imageMedia.length > 0) {
    return imageMedia.map((mf, idx) => ({
      key: `${post.id}-${mf.storedName || mf.name || idx}-${idx}`,
      url: buildJdImageUrl(mf.url),
      mediaFile: mf,
    }));
  }
  if (post.coverUrl) {
    return [
      {
        key: `${post.id}-cover`,
        url: buildJdImageUrl(post.coverUrl),
      },
    ];
  }
  return [];
}

export function cleanMultiviewSummary(
  summary?: string,
  title?: string,
): string {
  const s = (summary || '').trim();
  if (!s) return '';
  const stripLeadingPunct = (val: string) =>
    val.replace(/^[；;，,：:\s·\-—]+/, '').trim();
  const t = (title || '').trim();
  if (t && s.startsWith(t)) {
    const rest = stripLeadingPunct(s.slice(t.length));
    if (rest) return rest;
  }
  const colonIdx = s.search(/[：:]/);
  if (colonIdx > 12) {
    const rest = stripLeadingPunct(s.slice(colonIdx + 1));
    if (rest) return rest;
  }
  return stripLeadingPunct(s);
}

export function cleanFilterSummaryText(summary?: string): string {
  const s = (summary || '').trim();
  if (!s) return '';
  return s
    .replace(
      /\s*[·•]\s*(glm|gpt|gemini|claude|qwen|doubao|deepseek|minimax)[\w.\-/:]*$/i,
      '',
    )
    .trim();
}

export function resolvePanelIndex(
  target: FinishedImageItem,
  finishedImages: FinishedImageItem[],
): number {
  const fname = (
    target.mediaFile?.storedName ||
    target.mediaFile?.name ||
    target.mediaFile?.url ||
    target.url ||
    ''
  ).trim();
  const m = fname.match(/0?([1-4])\.(?:jpg|jpeg|png|webp)(?:$|\?)/i);
  if (m) {
    return Number(m[1]);
  }
  const idx = finishedImages.findIndex((x) => x.key === target.key);
  return idx >= 0 ? idx + 1 : 1;
}

export interface AuditHotkeyGuardParams {
  metaKey?: boolean;
  ctrlKey?: boolean;
  altKey?: boolean;
  targetTagName?: string;
  isContentEditable?: boolean;
  isInsideInputLike?: boolean;
  modalOrDrawerOpen?: boolean;
  hasDomOverlay?: boolean;
  submitting?: boolean;
}

/**
 * 审核连审快捷键避让判定：编辑文案、打开弹窗/抽屉/大图预览或按住组合键时自动忽略。
 */
export function shouldIgnoreAuditHotkey({
  metaKey,
  ctrlKey,
  altKey,
  targetTagName,
  isContentEditable,
  isInsideInputLike,
  modalOrDrawerOpen,
  hasDomOverlay,
  submitting,
}: AuditHotkeyGuardParams): boolean {
  if (metaKey || ctrlKey || altKey) return true;
  if (modalOrDrawerOpen || hasDomOverlay || submitting) return true;
  if (isContentEditable || isInsideInputLike) return true;
  const tag = (targetTagName || '').toUpperCase();
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  return false;
}
