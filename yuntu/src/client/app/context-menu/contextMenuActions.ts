import { stripMediaUrlQueryAndFragment } from '@shared/domain/media/mediaUrl';
import type { QuickGenMode } from '@shared/domain/media/depthVideo';

/** 右键媒体来源标记 */
export type ContextMediaSource = 'home' | 'generate' | 'assets' | 'lightbox' | 'canvas' | 'dom';

/** 媒体右键上下文元数据（由 DOM 属性或回退探测提取） */
export interface ContextMediaMetadata {
  url: string;
  mediaType: 'image' | 'video';
  alt?: string;
  dbId?: string;
  localId?: string;
  localRecordId?: string;
  prompt?: string;
  title?: string;
  builtIn?: boolean;
  homePublished?: boolean;
  source?: ContextMediaSource;
  canvasProjectId?: string;
  nodeId?: string;
}

/** 全局右键菜单当前状态 */
export interface ContextMenuState {
  visible: boolean;
  x: number;
  y: number;
  type: 'image' | 'video' | 'selection' | null;
  mediaUrl?: string;
  mediaAlt?: string;
  selectedText?: string;
  meta?: ContextMediaMetadata;
}

/** 首页展示项动作状态 */
export interface HomeShowcaseState {
  mode: 'publish' | 'unpublish' | 'already-built-in';
  published: boolean;
  disabled: boolean;
}

/** 删除策略判定结果 */
export type DeleteStrategy =
  | { kind: 'generation'; ids: string[]; urls: string[]; clearHomeShowcase: boolean }
  | { kind: 'canvas-node'; projectId: string; nodeId: string }
  | { kind: 'home-showcase'; url: string }
  | { kind: 'none' };

/** 将被用作参考的当前生成草稿快照 */
export interface ReferenceDraftSnapshot {
  quickGenMode: QuickGenMode;
  quickRefImages: string[];
  quickVideoRefMode: string;
  quickVideoFirstFrame: string | null;
  quickVideoLastFrame: string | null;
  quickVideoMultiFrames: string[];
}

/** 用作参考计算后的状态补丁 */
export interface UseAsReferencePatch {
  quickGenMode: 'image' | 'video';
  quickVideoRefMode?: 'omni';
  quickRefImages: string[];
  quickRefImage: string | null;
}

const VALID_SOURCES = new Set<ContextMediaSource>([
  'home',
  'generate',
  'assets',
  'lightbox',
  'canvas',
  'dom',
]);

const BRAND_OR_UI_ICON_RE = /(?:^|\/)(?:app_logo|favicon[^/]*)\.[a-z0-9]+$/i;

/**
 * 清洗并解包后端代理媒体 URL（如 `/api/system/proxy-image`、`/api/system/proxy-video`），
 * 还原原始媒体链接用于下载、复制、首页展示与删除匹配。
 */
export function cleanOriginalMediaUrl(rawUrl: string): string {
  const trimmed = rawUrl.trim();
  if (!trimmed) return '';
  try {
    const parsed = new URL(trimmed, 'http://localhost');
    const isProxyPath =
      parsed.pathname.includes('proxy-image') || parsed.pathname.includes('proxy-video');
    const wrapped = parsed.searchParams.get('url');
    if (wrapped && isProxyPath) {
      return cleanOriginalMediaUrl(wrapped);
    }
    return trimmed;
  } catch {
    return trimmed;
  }
}

/**
 * 判断 URL 是否为品牌 Logo、Favicon 或内联 SVG 占位图，避免界面装饰图标误触发媒体右键菜单。
 */
export function isExcludedBrandOrUiUrl(rawUrl: string): boolean {
  const trimmed = rawUrl.trim();
  if (!trimmed || trimmed.startsWith('data:image/svg')) return true;
  try {
    const parsed = new URL(trimmed, 'http://localhost');
    return BRAND_OR_UI_ICON_RE.test(parsed.pathname);
  } catch {
    const withoutQuery = stripMediaUrlQueryAndFragment(trimmed);
    return BRAND_OR_UI_ICON_RE.test(withoutQuery);
  }
}

/**
 * 解析挂载在元素上的 `data-context-*` 属性集合。
 */
export function parseContextMediaDataset(
  dataset: Record<string, string | undefined>,
): Partial<ContextMediaMetadata> {
  const rawSource = dataset.contextMediaSource as ContextMediaSource | undefined;
  const mediaType =
    dataset.contextMediaType === 'video' || dataset.contextMediaType === 'image'
      ? dataset.contextMediaType
      : undefined;

  return {
    url: dataset.contextMediaUrl?.trim() || undefined,
    mediaType,
    alt: dataset.contextMediaAlt?.trim() || undefined,
    dbId: dataset.contextMediaId?.trim() || undefined,
    localId: dataset.contextMediaLocalId?.trim() || undefined,
    localRecordId: dataset.contextMediaLocalRecordId?.trim() || undefined,
    prompt: dataset.contextMediaPrompt?.trim() || undefined,
    title: dataset.contextMediaTitle?.trim() || undefined,
    builtIn: dataset.contextMediaBuiltIn === 'true',
    homePublished: dataset.contextMediaHomePublished === 'true',
    source: rawSource && VALID_SOURCES.has(rawSource) ? rawSource : undefined,
    canvasProjectId: dataset.contextMediaProjectId?.trim() || undefined,
    nodeId: dataset.contextMediaNodeId?.trim() || undefined,
  };
}

/**
 * 判断在交互控件（按钮、链接、下拉框、输入框）上右键时是否应当拦截掉媒体菜单：
 * - 普通交互控件一律放行原生行为或自身菜单；
 * - 若元素本身既是 `[data-context-media-trigger]` 卡片触发器（如带预览点击层的卡片 `<button>`），则允许弹出媒体菜单；
 * - 若点击的是卡片内部的子操作按钮（删除、勾选、重试等），依然阻止媒体菜单误触。
 */
export function shouldBlockContextMenuForInteractiveControl(params: {
  hasMediaTrigger: boolean;
  isInteractiveControl: boolean;
  interactiveIsTriggerItself: boolean;
}): boolean {
  if (!params.isInteractiveControl) return false;
  if (!params.hasMediaTrigger) return true;
  return !params.interactiveIsTriggerItself;
}

/**
 * 判断回退探测到的普通 DOM 图片/视频是否应当忽略（例如小头像/小图标或隐藏装饰元素）。
 * 带显式 `data-context-media-trigger` 的媒体不受小尺寸限制（始终受显式配置控制）。
 */
export function shouldIgnoreDetectedMediaElement(params: {
  url: string;
  hasNoContextMenuAncestor: boolean;
  hasExplicitTrigger: boolean;
  ariaHidden: boolean;
  width?: number;
  height?: number;
}): boolean {
  if (params.hasNoContextMenuAncestor) return true;
  if (isExcludedBrandOrUiUrl(params.url)) return true;
  if (!params.hasExplicitTrigger && params.ariaHidden) return true;
  if (
    !params.hasExplicitTrigger &&
    typeof params.width === 'number' &&
    typeof params.height === 'number' &&
    params.width > 0 &&
    params.height > 0 &&
    params.width <= 40 &&
    params.height <= 40
  ) {
    return true;
  }
  return false;
}

/**
 * 去重并保留插入顺序的辅助函数。
 */
function dedupePreserveOrder(urls: string[]): string[] {
  const seen = new Set<string>();
  const result: string[] = [];
  for (const url of urls) {
    const cleaned = url.trim();
    if (!cleaned || seen.has(cleaned)) continue;
    seen.add(cleaned);
    result.push(cleaned);
  }
  return result;
}

/**
 * 收集视频模式下首尾帧 / 多帧参考槽位中已有的素材，避免切入全能参考时丢失已有参考图。
 */
function collectExistingVideoSlotFrames(current: ReferenceDraftSnapshot): string[] {
  if (current.quickGenMode !== 'video') return [];
  if (current.quickVideoRefMode === 'first_last_frame') {
    return [current.quickVideoFirstFrame, current.quickVideoLastFrame].filter(
      (item): item is string => Boolean(item),
    );
  }
  if (current.quickVideoRefMode === 'multi_frame') {
    return current.quickVideoMultiFrames.filter(Boolean);
  }
  return [];
}

/**
 * 计算将图片或视频「用作参考」后的 Store 更新补丁。
 * - 视频参考：自动切换到 `video` + `omni` 全能参考模式并追加到参考列表；
 * - 图片参考：在 `video` 模式下保留 `video` 并将子模式切换至 `omni` 以容纳参考图；其余模式确保切入 `image` 并追加到参考图列表。
 */
export function buildUseAsReferencePatch(
  current: ReferenceDraftSnapshot,
  mediaUrl: string,
  mediaType: 'image' | 'video',
): UseAsReferencePatch {
  const existingFrames = collectExistingVideoSlotFrames(current);
  const refs = dedupePreserveOrder([...current.quickRefImages, ...existingFrames, mediaUrl]);

  if (mediaType === 'video' || current.quickGenMode === 'video') {
    return {
      quickGenMode: 'video',
      quickVideoRefMode: 'omni',
      quickRefImages: refs,
      quickRefImage: refs[0] || null,
    };
  }

  return {
    quickGenMode: 'image',
    quickRefImages: refs,
    quickRefImage: refs[0] || null,
  };
}

/**
 * 判定执行「用作参考」后应停留在当前页面还是跳转到生成页：
 * 当用户在生成页、或首页正处于可编辑的创作模式（非画布最近项目列表）时留在当前页，其余页面跳转至生成页。
 */
export function resolveViewAfterUseAsReference(
  currentView: string,
  canKeepHomeComposer: boolean,
): 'stay' | 'generate' {
  if (currentView === 'generate') return 'stay';
  if (currentView === 'home' && canKeepHomeComposer) return 'stay';
  return 'generate';
}

/**
 * 解析右键菜单中「设置为首页展示」一项的当前状态与交互性。
 * 内置示例本身已在首页展示区，且未作为个人展示项追加时保持禁用态以防重复添加。
 */
export function resolveHomeShowcaseState(
  meta: ContextMediaMetadata | undefined,
  isPublishedInStore: boolean,
): HomeShowcaseState {
  if (meta?.builtIn && !isPublishedInStore) {
    return {
      mode: 'already-built-in',
      published: true,
      disabled: true,
    };
  }
  if (isPublishedInStore) {
    return {
      mode: 'unpublish',
      published: true,
      disabled: false,
    };
  }
  return {
    mode: 'publish',
    published: false,
    disabled: false,
  };
}

/**
 * 判定当前右键媒体目标所对应的安全删除策略。
 */
export function resolveDeleteStrategy(
  cleanUrl: string,
  meta: ContextMediaMetadata | undefined,
  isPublishedInStore: boolean,
): DeleteStrategy {
  if (!cleanUrl || meta?.builtIn) {
    return { kind: 'none' };
  }

  const selectedId = meta?.dbId || meta?.localId;
  if (selectedId) {
    return {
      kind: 'generation',
      ids: [selectedId],
      urls: [cleanUrl],
      clearHomeShowcase: isPublishedInStore,
    };
  }

  if (meta?.canvasProjectId && meta?.nodeId) {
    return {
      kind: 'canvas-node',
      projectId: meta.canvasProjectId,
      nodeId: meta.nodeId,
    };
  }

  if (meta?.source === 'home' && (meta.homePublished || isPublishedInStore)) {
    return {
      kind: 'home-showcase',
      url: cleanUrl,
    };
  }

  if (meta?.source === 'assets' || meta?.source === 'generate' || meta?.source === 'lightbox') {
    return {
      kind: 'generation',
      ids: [],
      urls: [cleanUrl],
      clearHomeShowcase: isPublishedInStore,
    };
  }

  return { kind: 'none' };
}

/**
 * 计算右键菜单在视口中的安全定位坐标，防止在边缘位置溢出屏幕。
 */
export function clampContextMenuPosition(params: {
  x: number;
  y: number;
  menuType: ContextMenuState['type'];
  viewportWidth: number;
  viewportHeight: number;
}): { x: number; y: number } {
  const menuWidth = params.menuType === 'selection' ? 148 : 204;
  const menuHeight = params.menuType === 'selection' ? 52 : 228;
  const padding = 12;

  let adjustedX = params.x;
  let adjustedY = params.y;

  if (adjustedX + menuWidth > params.viewportWidth - padding) {
    adjustedX = Math.max(padding, params.viewportWidth - menuWidth - padding);
  } else {
    adjustedX = Math.max(padding, adjustedX);
  }

  if (adjustedY + menuHeight > params.viewportHeight - padding) {
    adjustedY = Math.max(padding, params.viewportHeight - menuHeight - padding);
  } else {
    adjustedY = Math.max(padding, adjustedY);
  }

  return { x: adjustedX, y: adjustedY };
}
