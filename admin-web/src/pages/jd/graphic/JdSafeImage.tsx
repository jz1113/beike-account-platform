import {
  LoadingOutlined,
  PictureOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { Image } from 'antd';
import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
} from 'react';
import { buildJdImageUrl } from '@/services/manage/jd';

// 800x800 浅灰矢量占位图 Data URI，供 Antd Image 的 fallback 属性使用（无文字，避免小框截断溢出）
export const JD_IMAGE_FALLBACK_DATA_URI =
  'data:image/svg+xml;utf8,' +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="800" height="800" viewBox="0 0 800 800">' +
      '<rect width="800" height="800" rx="48" fill="#f1f5f9"/>' +
      '<rect x="220" y="250" width="360" height="300" rx="28" fill="none" stroke="#94a3b8" stroke-width="24"/>' +
      '<circle cx="320" cy="340" r="32" fill="#94a3b8"/>' +
      '<path d="M256 508 L368 396 L444 472 L500 416 L548 508 Z" fill="#cbd5e1"/>' +
      '</svg>',
  );

const useIsomorphicLayoutEffect =
  typeof window !== 'undefined' ? useLayoutEffect : useEffect;

const JD_LOADED_URL_MAX_SIZE = 1024;
const jdLoadedUrls = new Set<string>();
const JD_DIRECT_PREVIEW_FAILED_MAX_SIZE = 256;
const jdDirectPreviewFailedUrls = new Set<string>();
// 直连外链原图超过该时间仍未就绪且存在同源代理地址时，自动切换至后端 /api/jd/proxy-image
const JD_PREVIEW_DIRECT_FALLBACK_TIMEOUT_MS = 8000;

export function markJdDirectPreviewFailed(url?: string) {
  const trimmed = (url || '').trim();
  if (!trimmed) return;
  if (jdDirectPreviewFailedUrls.size >= JD_DIRECT_PREVIEW_FAILED_MAX_SIZE) {
    const oldest = jdDirectPreviewFailedUrls.values().next().value;
    if (oldest) jdDirectPreviewFailedUrls.delete(oldest);
  }
  jdDirectPreviewFailedUrls.add(trimmed);
}

export function clearJdDirectPreviewFailed(url?: string) {
  const trimmed = (url || '').trim();
  if (!trimmed) return;
  jdDirectPreviewFailedUrls.delete(trimmed);
}

export function isJdDirectPreviewFailed(url?: string): boolean {
  const trimmed = (url || '').trim();
  return Boolean(trimmed && jdDirectPreviewFailedUrls.has(trimmed));
}

export function markJdImageLoaded(url?: string) {
  const trimmed = (url || '').trim();
  if (!trimmed) return;
  if (jdLoadedUrls.size >= JD_LOADED_URL_MAX_SIZE) {
    const oldest = jdLoadedUrls.values().next().value;
    if (oldest) jdLoadedUrls.delete(oldest);
  }
  jdLoadedUrls.add(trimmed);
}

export function isJdImageLoaded(url?: string): boolean {
  const trimmed = (url || '').trim();
  return Boolean(trimmed && jdLoadedUrls.has(trimmed));
}

export interface JdThumbProps {
  src?: string;
  width?: number;
  height?: number;
  borderRadius?: number;
  bordered?: boolean;
  dark?: boolean;
  iconSize?: number;
  emptyNode?: React.ReactNode;
  style?: React.CSSProperties;
}

/**
 * 京东图文安全缩略图组件：
 * 1. 强制 alt="" + 固定尺寸 overflow:hidden，杜绝慢网或裂图时中文 alt 溢出小框；
 * 2. 图片加载失败时 onError 自动切换为纯净圆角占位图标框；
 * 3. 加载完成后登记至内存缓存集合，供详情页同步秒出复用。
 */
export const JdThumb: React.FC<JdThumbProps> = ({
  src,
  width = 36,
  height = 36,
  borderRadius = 6,
  bordered = true,
  dark = false,
  iconSize,
  emptyNode,
  style,
}) => {
  const normalizedSrc = (src || '').trim();
  const [failedSrc, setFailedSrc] = useState<string>('');

  useEffect(() => {
    if (failedSrc && failedSrc !== normalizedSrc) {
      setFailedSrc('');
    }
  }, [normalizedSrc, failedSrc]);

  const showFallback = !normalizedSrc || failedSrc === normalizedSrc;
  const resolvedIconSize = iconSize ?? Math.max(14, Math.round(width * 0.42));

  return (
    <div
      style={{
        width,
        height,
        borderRadius,
        overflow: 'hidden',
        flexShrink: 0,
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        background: dark ? '#27272a' : '#f8fafc',
        border: bordered
          ? `1px solid ${dark ? 'rgba(255,255,255,0.12)' : '#e2e8f0'}`
          : undefined,
        color: dark ? '#a1a1aa' : '#94a3b8',
        ...style,
      }}
    >
      {showFallback ? (
        (emptyNode ?? (
          <PictureOutlined style={{ fontSize: resolvedIconSize }} />
        ))
      ) : (
        <img
          src={normalizedSrc}
          alt=""
          loading="lazy"
          decoding="async"
          onLoad={() => markJdImageLoaded(normalizedSrc)}
          onError={() => setFailedSrc(normalizedSrc)}
          style={{
            width: '100%',
            height: '100%',
            objectFit: 'cover',
            display: 'block',
          }}
        />
      )}
    </div>
  );
};

const JD_SAFE_IMAGE_STYLE_ID = 'jd-safe-image-shimmer-keyframes';

function ensureShimmerKeyframes() {
  if (typeof document === 'undefined') return;
  if (document.getElementById(JD_SAFE_IMAGE_STYLE_ID)) return;
  const styleEl = document.createElement('style');
  styleEl.id = JD_SAFE_IMAGE_STYLE_ID;
  styleEl.textContent =
    '@keyframes jdImageBreathe{0%{background-position:100% 0}100%{background-position:-100% 0}}';
  document.head?.appendChild(styleEl);
}

const JD_PRELOADED_MAX_SIZE = 512;
// 浏览器同源 HTTP/1.1 最多 6 条并发连接：预加载上限压至 2，为屏幕可见 4 张成图留足直通通道
const JD_PRELOAD_MAX_CONCURRENCY = 2;
const JD_PRELOAD_TIMEOUT_MS = 15_000;
const JD_PRELOAD_QUEUE_MAX_SIZE = 64;
const jdPreloadedFullUrls = new Set<string>();
const jdPreloadingFullUrls = new Set<string>();
const jdPreloadQueue: string[] = [];
const jdPreloadQueuedSet = new Set<string>();
let jdPreloadInFlightCount = 0;

function markJdImagePreloaded(url: string) {
  if (!url) return;
  markJdImageLoaded(url);
  if (jdPreloadedFullUrls.size >= JD_PRELOADED_MAX_SIZE) {
    const oldest = jdPreloadedFullUrls.values().next().value;
    if (oldest) jdPreloadedFullUrls.delete(oldest);
  }
  jdPreloadedFullUrls.add(url);
}

function drainJdPreloadQueue() {
  if (typeof window === 'undefined' || typeof window.Image === 'undefined') {
    return;
  }
  while (
    jdPreloadInFlightCount < JD_PRELOAD_MAX_CONCURRENCY &&
    jdPreloadQueue.length > 0
  ) {
    const nextUrl = jdPreloadQueue.shift();
    if (!nextUrl) continue;
    jdPreloadQueuedSet.delete(nextUrl);
    if (
      jdPreloadedFullUrls.has(nextUrl) ||
      jdLoadedUrls.has(nextUrl) ||
      jdPreloadingFullUrls.has(nextUrl)
    ) {
      continue;
    }
    jdPreloadingFullUrls.add(nextUrl);
    jdPreloadInFlightCount += 1;
    const img = new window.Image();
    img.decoding = 'async';
    img.fetchPriority = 'low';
    let settled = false;
    let timeoutId: ReturnType<typeof setTimeout> | undefined;
    const settle = (ok: boolean) => {
      if (settled) return;
      settled = true;
      if (timeoutId !== undefined) {
        clearTimeout(timeoutId);
        timeoutId = undefined;
      }
      img.onload = null;
      img.onerror = null;
      jdPreloadingFullUrls.delete(nextUrl);
      jdPreloadInFlightCount = Math.max(0, jdPreloadInFlightCount - 1);
      if (ok) {
        markJdImagePreloaded(nextUrl);
      }
      drainJdPreloadQueue();
    };
    timeoutId = setTimeout(() => {
      img.src = '';
      settle(false);
    }, JD_PRELOAD_TIMEOUT_MS);
    img.onload = () => settle(true);
    img.onerror = () => settle(false);
    img.src = nextUrl;
  }
}

export interface JdPreloadImageOptions {
  priority?: 'high' | 'low';
}

/** 并发受控的后台预加载队列：高优先级插队（悬停/即将查看），低优先级尾部排队，避免挤占首屏关键图片 */
export function preloadJdImageUrl(
  url?: string,
  options?: JdPreloadImageOptions,
) {
  const trimmed = (url || '').trim();
  if (
    !trimmed ||
    typeof window === 'undefined' ||
    typeof window.Image === 'undefined'
  ) {
    return;
  }
  if (
    jdPreloadedFullUrls.has(trimmed) ||
    jdLoadedUrls.has(trimmed) ||
    jdPreloadingFullUrls.has(trimmed)
  ) {
    return;
  }
  const priority = options?.priority ?? 'low';
  if (jdPreloadQueuedSet.has(trimmed)) {
    if (priority === 'high') {
      const idx = jdPreloadQueue.indexOf(trimmed);
      if (idx > 0) {
        jdPreloadQueue.splice(idx, 1);
        jdPreloadQueue.unshift(trimmed);
      }
    }
    return;
  }
  if (jdPreloadQueue.length >= JD_PRELOAD_QUEUE_MAX_SIZE) {
    if (priority === 'low') {
      return;
    }
    const evicted = jdPreloadQueue.pop();
    if (evicted) {
      jdPreloadQueuedSet.delete(evicted);
    }
  }
  jdPreloadQueuedSet.add(trimmed);
  if (priority === 'high') {
    jdPreloadQueue.unshift(trimmed);
  } else {
    jdPreloadQueue.push(trimmed);
  }
  drainJdPreloadQueue();
}

/** 按距离当前预览索引由近及远预加载相邻原图（优先 +1/-1/+2/-2） */
export function preloadJdImageNeighbors(
  fullUrls: string[],
  centerIndex: number,
  radius = 3,
) {
  if (!fullUrls.length) return;
  const order: number[] = [];
  const pushIdx = (idx: number) => {
    if (idx >= 0 && idx < fullUrls.length && !order.includes(idx)) {
      order.push(idx);
    }
  };
  pushIdx(centerIndex);
  for (let offset = 1; offset <= radius; offset += 1) {
    pushIdx(centerIndex + offset);
    pushIdx(centerIndex - offset);
  }
  for (const idx of order) {
    preloadJdImageUrl(fullUrls[idx], { priority: 'high' });
  }
}

export interface JdSkuPreloadTarget {
  coverUrl?: string;
  skuImages?: string[];
  mainImages?: string[];
  imageFilter?: {
    status?: string;
    entries?: Array<{ url: string; status?: string }>;
  } | null;
}

export interface JdPreloadSkuOptions {
  includeFull?: boolean;
  priority?: 'high' | 'low';
}

/** 提取单个 SKU 保留图并按需预热缩略图及前几张原图 */
export function preloadJdSkuImages(
  sku?: JdSkuPreloadTarget | null,
  options?: JdPreloadSkuOptions,
) {
  if (!sku) return;
  const priority = options?.priority ?? 'low';
  const rawUrls: string[] = [];
  const seen = new Set<string>();
  const pushRaw = (u?: string) => {
    const trimmed = (u || '').trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    rawUrls.push(trimmed);
  };

  const entries = sku.imageFilter?.entries;
  if (entries && entries.length > 0) {
    const rejected = new Set<string>();
    for (const e of entries) {
      if (e.status === 'rejected' && e.url) {
        rejected.add(e.url.trim());
      }
    }
    if (sku.coverUrl && !rejected.has(sku.coverUrl.trim())) {
      pushRaw(sku.coverUrl);
    }
    for (const e of entries) {
      if (e.status !== 'rejected') {
        pushRaw(e.url);
      }
    }
    for (const u of sku.skuImages || []) {
      if (!rejected.has(u.trim())) pushRaw(u);
    }
    for (const u of sku.mainImages || []) {
      if (!rejected.has(u.trim())) pushRaw(u);
    }
  } else {
    pushRaw(sku.coverUrl);
    for (const u of sku.skuImages || []) pushRaw(u);
    for (const u of sku.mainImages || []) pushRaw(u);
  }

  for (const raw of rawUrls) {
    const { thumbSrc } = deriveJdGridImageUrls(raw);
    if (thumbSrc) {
      preloadJdImageUrl(thumbSrc, { priority });
    }
  }
  if (options?.includeFull) {
    for (const raw of rawUrls.slice(0, 4)) {
      if (/volces\.com/i.test(raw)) {
        continue;
      }
      const { thumbSrc, fullSrc } = deriveJdGridImageUrls(raw);
      if (fullSrc && fullSrc !== thumbSrc) {
        preloadJdImageUrl(fullSrc, { priority: 'low' });
      }
    }
  }
}

export interface JdPostPreloadTarget {
  coverUrl?: string;
  mediaFiles?: Array<{ url?: string }>;
}

/** 预热单篇种草成品的全部 4 张网格缩略图（严格对齐 thumb=1 缓存 Key） */
export function preloadJdPostImages(
  post?: JdPostPreloadTarget | null,
  options?: JdPreloadImageOptions,
) {
  if (!post) return;
  const priority = options?.priority ?? 'low';
  const seen = new Set<string>();
  const push = (raw?: string) => {
    const trimmed = (raw || '').trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    const thumbSrc = buildJdThumbImageUrl(trimmed);
    if (thumbSrc) {
      preloadJdImageUrl(thumbSrc, { priority });
    }
  };
  for (const mf of post.mediaFiles || []) {
    push(mf?.url);
  }
  push(post.coverUrl);
}

/** 判断原始图片地址是否支持后端缩略图转换（京东 360buyimg s800x800 或火山 TOS 源站图片） */
export function supportsJdThumbProxy(rawUrl?: string): boolean {
  const trimmed = (rawUrl || '').trim();
  if (!trimmed) return false;
  const normalized = trimmed.startsWith('//') ? `https:${trimmed}` : trimmed;
  if (!normalized.startsWith('http://') && !normalized.startsWith('https://')) {
    return false;
  }
  try {
    const parsed = new URL(normalized);
    const host = parsed.hostname.toLowerCase();
    const isJdHost =
      host === '360buyimg.com' || host.endsWith('.360buyimg.com');
    if (isJdHost && parsed.pathname.includes('/s800x800_jfs/')) {
      return true;
    }
    const isVolcTosOrigin =
      host === 'volces.com' ||
      host.endsWith('.volces.com') ||
      host === 'volccdn.com' ||
      host.endsWith('.volccdn.com');
    const isRasterImg = /\.(?:jpe?g|png|webp)$/i.test(parsed.pathname);
    return isVolcTosOrigin && isRasterImg;
  } catch {
    return false;
  }
}

function deriveDirectOriginFallbackUrl(
  rawUrl: string,
  fullSrc: string,
): string {
  const trimmed = rawUrl.trim();
  if (!trimmed || !fullSrc || trimmed === fullSrc) return '';
  if (
    !trimmed.startsWith('//') &&
    !trimmed.startsWith('http://') &&
    !trimmed.startsWith('https://')
  ) {
    return '';
  }
  const normalized = trimmed.startsWith('//') ? `https:${trimmed}` : trimmed;
  try {
    const parsed = new URL(normalized);
    // HTTPS 页面禁止直连 http:// 源站，防止 Mixed Content 拦截
    if (
      typeof window !== 'undefined' &&
      window.location.protocol === 'https:' &&
      parsed.protocol === 'http:'
    ) {
      return '';
    }
    const host = parsed.hostname.toLowerCase();
    // 仅对无 CDN 火山 TOS 源站在主通道走服务端热缓存代理时，保留源站直连作为二级容灾兜底
    if (host === 'volces.com' || host.endsWith('.volces.com')) {
      return normalized !== fullSrc ? normalized : '';
    }
  } catch {
    return '';
  }
  return '';
}

export function deriveJdGridImageUrls(rawUrl?: string): {
  thumbSrc: string;
  fullSrc: string;
  proxyFullSrc: string;
  directFallbackSrc: string;
} {
  const trimmed = (rawUrl || '').trim();
  if (!trimmed) {
    return {
      thumbSrc: '',
      fullSrc: '',
      proxyFullSrc: '',
      directFallbackSrc: '',
    };
  }
  const fullSrc = buildJdImageUrl(trimmed);
  // 仅当后端确实能生成更轻量的 s360x360 / 480px 缩略图时才区分 thumbSrc，
  // 其余地址直接复用 fullSrc，避免大图预览与列表网格重复拉取同一份原图。
  const thumbSrc = supportsJdThumbProxy(trimmed)
    ? buildJdImageUrl(trimmed, { thumb: true })
    : fullSrc;
  const candidateProxy = buildJdImageUrl(trimmed, { forceProxy: true });
  const proxyFullSrc =
    candidateProxy && candidateProxy !== fullSrc ? candidateProxy : '';
  const directFallbackSrc = deriveDirectOriginFallbackUrl(trimmed, fullSrc);
  return { thumbSrc, fullSrc, proxyFullSrc, directFallbackSrc };
}

/** 全站列表与卡片缩略图统一入口：命中 360buyimg s800x800 自动使用 thumb=1 轻量 WebP 通道并与详情页网格共享缓存 */
export function buildJdThumbImageUrl(rawUrl?: string): string {
  return deriveJdGridImageUrls(rawUrl).thumbSrc;
}

export type JdGridImagePhase = 'loading' | 'loaded' | 'failed';

export interface JdGridImageState {
  rawUrl: string;
  phase: JdGridImagePhase;
  usingFallbackFull: boolean;
  retryCount: number;
}

export type JdGridImageAction =
  | { type: 'SYNC_URL'; rawUrl: string }
  | { type: 'LOAD_SUCCESS' }
  | { type: 'LOAD_ERROR'; canFallbackToFull: boolean }
  | { type: 'RETRY' };

export function createInitialJdGridImageState(
  rawUrl: string,
): JdGridImageState {
  const { thumbSrc, fullSrc } = deriveJdGridImageUrls(rawUrl);
  if (!fullSrc) {
    return {
      rawUrl,
      phase: 'failed',
      usingFallbackFull: true,
      retryCount: 0,
    };
  }
  return {
    rawUrl,
    phase: 'loading',
    usingFallbackFull: thumbSrc === fullSrc,
    retryCount: 0,
  };
}

export function jdGridImageReducer(
  state: JdGridImageState,
  action: JdGridImageAction,
): JdGridImageState {
  switch (action.type) {
    case 'SYNC_URL':
      if (action.rawUrl === state.rawUrl) return state;
      return createInitialJdGridImageState(action.rawUrl);
    case 'LOAD_SUCCESS':
      if (state.phase === 'loaded') return state;
      return { ...state, phase: 'loaded' };
    case 'LOAD_ERROR':
      if (!state.usingFallbackFull && action.canFallbackToFull) {
        return {
          ...state,
          phase: 'loading',
          usingFallbackFull: true,
        };
      }
      return { ...state, phase: 'failed' };
    case 'RETRY': {
      const { thumbSrc, fullSrc } = deriveJdGridImageUrls(state.rawUrl);
      if (!fullSrc) {
        return { ...state, phase: 'failed' };
      }
      return {
        ...state,
        phase: 'loading',
        usingFallbackFull: thumbSrc === fullSrc,
        retryCount: state.retryCount + 1,
      };
    }
    default:
      return state;
  }
}

interface JdPreviewGroupContextValue {
  openPreview: (targetFullSrc: string) => void;
}

const JdPreviewGroupContext = createContext<JdPreviewGroupContextValue | null>(
  null,
);

export interface JdGridPreviewImageProps {
  rawUrl: string;
  alt?: string;
  width?: number | string;
  height?: number | string;
  priority?: 'high' | 'low';
  style?: React.CSSProperties;
  className?: string;
}

/**
 * 京东图文网格安全预览图组件：
 * 1. 使用原生 <img> 渲染 thumb=1 轻量缩略图，彻底消除 Antd <Image> 内部 isImageValid 引起的双份请求与 onLoad 遗漏；
 * 2. 浏览器端 useLayoutEffect 同步检测缓存就绪状态，已缓存缩略图 0ms 无骨架闪烁直出；
 * 3. 点击或键盘触发时才按需唤醒受控高清原图预览，平时不抢占首屏缩略图连接池；
 * 4. 缩略图首次 onError 自动降级回退原图 URL 重试 1 次，仍失败则展示可点击重试占位块。
 */
export const JdGridPreviewImage: React.FC<JdGridPreviewImageProps> = ({
  rawUrl,
  alt = '',
  width = '100%',
  height = '100%',
  priority = 'high',
  style,
  className,
}) => {
  const [state, dispatch] = useReducer(
    jdGridImageReducer,
    rawUrl,
    createInitialJdGridImageState,
  );
  const groupCtx = useContext(JdPreviewGroupContext);
  const [singlePreviewOpen, setSinglePreviewOpen] = useState(false);
  const imgRef = useRef<HTMLImageElement | null>(null);

  useEffect(() => {
    ensureShimmerKeyframes();
  }, []);

  useEffect(() => {
    dispatch({ type: 'SYNC_URL', rawUrl });
  }, [rawUrl]);

  const { thumbSrc, fullSrc, proxyFullSrc, directFallbackSrc } = useMemo(
    () => deriveJdGridImageUrls(rawUrl),
    [rawUrl],
  );
  const activeSrc = state.usingFallbackFull ? fullSrc : thumbSrc;
  const canFallbackToFull = Boolean(
    fullSrc && thumbSrc && thumbSrc !== fullSrc,
  );

  useIsomorphicLayoutEffect(() => {
    if (!activeSrc || state.phase === 'loaded' || state.phase === 'failed') {
      return;
    }
    const imgEl = imgRef.current;
    if (
      isJdImageLoaded(activeSrc) ||
      (imgEl?.complete && imgEl.naturalWidth > 0)
    ) {
      markJdImageLoaded(activeSrc);
      if (activeSrc === fullSrc) {
        markJdImagePreloaded(fullSrc);
      }
      dispatch({ type: 'LOAD_SUCCESS' });
    }
  }, [activeSrc, fullSrc, state.phase, state.retryCount]);

  const handleOpenPreview = useCallback(() => {
    if (!fullSrc) return;
    if (groupCtx) {
      groupCtx.openPreview(fullSrc);
    } else {
      setSinglePreviewOpen(true);
    }
  }, [fullSrc, groupCtx]);

  const singlePreviewConfig = useMemo(
    () => ({
      open: singlePreviewOpen,
      onOpenChange: (next: boolean) => setSinglePreviewOpen(next),
      mask: { blur: true },
      imageRender: (originalNode: React.ReactElement) => (
        <JdPreviewStageImage
          key={fullSrc}
          originalNode={
            originalNode as React.ReactElement<
              React.ImgHTMLAttributes<HTMLImageElement>
            >
          }
          fullSrc={fullSrc}
          proxyFullSrc={proxyFullSrc}
          directFallbackSrc={directFallbackSrc}
          thumbSrc={thumbSrc}
        />
      ),
    }),
    [singlePreviewOpen, fullSrc, proxyFullSrc, directFallbackSrc, thumbSrc],
  );

  return (
    <div
      className={className}
      data-jd-image-phase={state.phase}
      onMouseEnter={() => {
        if (fullSrc && fullSrc !== activeSrc) {
          preloadJdImageUrl(fullSrc, { priority: 'high' });
        }
      }}
      style={{
        position: 'relative',
        width,
        height,
        overflow: 'hidden',
        background: '#f8fafc',
        ...style,
      }}
    >
      {state.phase === 'failed' || !activeSrc ? (
        <button
          type="button"
          aria-label="图片失效·点击重试"
          onClick={(ev) => {
            ev.stopPropagation();
            dispatch({ type: 'RETRY' });
          }}
          style={{
            width: '100%',
            height: '100%',
            padding: 6,
            border: 'none',
            background: '#f8fafc',
            color: '#64748b',
            cursor: 'pointer',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 4,
            fontSize: 11,
            lineHeight: 1.35,
            textAlign: 'center',
          }}
        >
          <ReloadOutlined style={{ fontSize: 16, color: '#94a3b8' }} />
          <span>图片失效·点击重试</span>
        </button>
      ) : (
        <>
          <button
            type="button"
            aria-label={alt || '查看大图'}
            onClick={handleOpenPreview}
            style={{
              position: 'relative',
              width: '100%',
              height: '100%',
              padding: 0,
              border: 'none',
              background: 'transparent',
              display: 'block',
              cursor: 'pointer',
            }}
          >
            {state.phase === 'loading' && (
              <div
                aria-hidden="true"
                data-jd-image-skeleton="true"
                style={{
                  position: 'absolute',
                  inset: 0,
                  zIndex: 1,
                  pointerEvents: 'none',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  background:
                    'linear-gradient(110deg, #f1f5f9 25%, #e2e8f0 45%, #f1f5f9 65%)',
                  backgroundSize: '200% 100%',
                  animation: 'jdImageBreathe 1.4s ease-in-out infinite',
                  color: '#94a3b8',
                }}
              >
                <LoadingOutlined spin style={{ fontSize: 16 }} />
              </div>
            )}
            <img
              ref={imgRef}
              key={`${activeSrc}-${state.retryCount}`}
              src={activeSrc}
              alt={alt}
              decoding="async"
              fetchPriority={priority}
              onLoad={() => {
                markJdImageLoaded(activeSrc);
                if (activeSrc === fullSrc) {
                  markJdImagePreloaded(fullSrc);
                }
                dispatch({ type: 'LOAD_SUCCESS' });
              }}
              onError={() =>
                dispatch({
                  type: 'LOAD_ERROR',
                  canFallbackToFull,
                })
              }
              style={{
                width: '100%',
                height: '100%',
                objectFit: style?.objectFit ?? 'cover',
                objectPosition: style?.objectPosition,
                display: 'block',
                opacity: state.phase === 'loaded' ? 1 : 0,
                transition: 'opacity 0.16s ease',
              }}
            />
          </button>
          {!groupCtx && singlePreviewOpen && (
            <Image.PreviewGroup
              items={[fullSrc]}
              preview={singlePreviewConfig}
            />
          )}
        </>
      )}
    </div>
  );
};

interface JdPreviewStageImageProps {
  originalNode: React.ReactElement<React.ImgHTMLAttributes<HTMLImageElement>>;
  fullSrc: string;
  proxyFullSrc?: string;
  directFallbackSrc?: string;
  thumbSrc: string;
}

/** 构造预览弹窗候选加载链路（去重）：主高清地址 -> 代理/源站互备高清地址 -> 已缓存缩略图兜底 */
export function buildJdPreviewCandidateUrls(
  fullSrc: string,
  proxyFullSrc?: string,
  thumbSrc?: string,
  directFallbackSrc?: string,
): string[] {
  const resolvedProxy = (() => {
    const explicit = (proxyFullSrc || '').trim();
    if (explicit) return explicit;
    const f = (fullSrc || '').trim();
    if (!f) return '';
    const auto = buildJdImageUrl(f, { forceProxy: true });
    return auto && auto !== f ? auto : '';
  })();

  const list: string[] = [];
  const pushUnique = (u?: string) => {
    const trimmed = (u || '').trim();
    if (trimmed && !list.includes(trimmed)) {
      list.push(trimmed);
    }
  };
  pushUnique(fullSrc);
  pushUnique(resolvedProxy);
  pushUnique(directFallbackSrc);
  pushUnique(thumbSrc);
  return list;
}

/**
 * 预览弹窗内的单图过渡舞台：
 * - 精准定位 `img[data-jd-preview-primary="true"]` 监听 load/error，避免误选中占位缩略图 <img>；
 * - 原图未下载完时先用已缓存的缩略图秒出占位 + 居中加载提示，原图就绪后无闪烁切入；
 * - 无 CDN 的火山 TOS 源站优先经由 `/api/jd/proxy-image` 拉取 1920px 高清 WebP 并复用服务端热缓存，失败时自动降级源站直连及缩略图兜底；
 * - 第三方 CDN 直连原图失败或超时时自动无缝降级到 `/api/jd/proxy-image` 服务端热缓存代理，仍失败则兜底展示已缓存缩略图，确保随时可放大缩放。
 */
export const JdPreviewStageImage: React.FC<JdPreviewStageImageProps> = ({
  originalNode,
  fullSrc,
  proxyFullSrc,
  directFallbackSrc,
  thumbSrc,
}) => {
  const stageRef = useRef<HTMLDivElement | null>(null);
  const candidates = useMemo(
    () =>
      buildJdPreviewCandidateUrls(
        fullSrc,
        proxyFullSrc,
        thumbSrc,
        directFallbackSrc,
      ),
    [fullSrc, proxyFullSrc, thumbSrc, directFallbackSrc],
  );
  const resolvedProxyFullSrc = useMemo(() => {
    const explicit = (proxyFullSrc || '').trim();
    if (explicit) return explicit;
    const f = (fullSrc || '').trim();
    if (!f) return '';
    const auto = buildJdImageUrl(f, { forceProxy: true });
    return auto && auto !== f ? auto : '';
  }, [fullSrc, proxyFullSrc]);

  const initialCandidateIdx = useMemo(() => {
    if (
      candidates.length > 1 &&
      fullSrc &&
      resolvedProxyFullSrc &&
      candidates[0] === fullSrc &&
      isJdDirectPreviewFailed(fullSrc)
    ) {
      const proxyIdx = candidates.indexOf(resolvedProxyFullSrc);
      if (proxyIdx > 0) return proxyIdx;
    }
    return 0;
  }, [candidates, fullSrc, resolvedProxyFullSrc]);

  const [candidateIdx, setCandidateIdx] = useState<number>(initialCandidateIdx);
  const [retryTick, setRetryTick] = useState<number>(0);

  useEffect(() => {
    setCandidateIdx(initialCandidateIdx);
  }, [fullSrc, resolvedProxyFullSrc, thumbSrc, initialCandidateIdx]);

  const activeSrc =
    candidates[candidateIdx] || candidates[0] || fullSrc || thumbSrc || '';
  const isAlreadyCached = Boolean(
    activeSrc &&
      (jdPreloadedFullUrls.has(activeSrc) || jdLoadedUrls.has(activeSrc)),
  );
  const [phase, setPhase] = useState<'loading' | 'loaded' | 'failed'>(() =>
    !activeSrc ? 'failed' : isAlreadyCached ? 'loaded' : 'loading',
  );

  // 当候选切换（如直连失败切代理、或重试）时同步刷新阶段状态
  useEffect(() => {
    if (!activeSrc) {
      setPhase('failed');
      return;
    }
    if (jdPreloadedFullUrls.has(activeSrc) || jdLoadedUrls.has(activeSrc)) {
      setPhase('loaded');
    } else {
      setPhase('loading');
    }
  }, [activeSrc, retryTick]);

  const loaded = phase === 'loaded';
  const showThumbPlaceholder = Boolean(
    phase === 'loading' && thumbSrc && thumbSrc !== activeSrc,
  );
  const isUsingProxyFallback = Boolean(
    resolvedProxyFullSrc && activeSrc === resolvedProxyFullSrc,
  );
  const isUsingThumbFallback = Boolean(
    phase === 'loaded' &&
      thumbSrc &&
      activeSrc === thumbSrc &&
      fullSrc &&
      thumbSrc !== fullSrc,
  );

  useIsomorphicLayoutEffect(() => {
    if (phase === 'failed' || !activeSrc) return;
    const imgEl = stageRef.current?.querySelector(
      'img[data-jd-preview-primary="true"]',
    ) as HTMLImageElement | null;
    if (!imgEl) return;

    let settled = false;
    const advanceOrFail = () => {
      if (settled) return;
      settled = true;
      if (candidateIdx === 0 && resolvedProxyFullSrc && activeSrc === fullSrc) {
        markJdDirectPreviewFailed(fullSrc);
      }
      if (candidateIdx + 1 < candidates.length) {
        setCandidateIdx((prev) => prev + 1);
      } else {
        setPhase('failed');
      }
    };

    if (imgEl.complete && imgEl.naturalWidth > 0) {
      markJdImagePreloaded(activeSrc);
      setPhase('loaded');
      return;
    }

    const handleLoad = () => {
      if (settled) return;
      settled = true;
      if (activeSrc === fullSrc) {
        clearJdDirectPreviewFailed(fullSrc);
      }
      markJdImagePreloaded(activeSrc);
      setPhase('loaded');
    };
    const handleError = () => {
      advanceOrFail();
    };
    imgEl.addEventListener('load', handleLoad);
    imgEl.addEventListener('error', handleError);

    const fallbackTimer =
      candidateIdx === 0 &&
      resolvedProxyFullSrc &&
      activeSrc === fullSrc &&
      typeof window !== 'undefined'
        ? window.setTimeout(() => {
            if (!settled && !(imgEl.complete && imgEl.naturalWidth > 0)) {
              advanceOrFail();
            }
          }, JD_PREVIEW_DIRECT_FALLBACK_TIMEOUT_MS)
        : undefined;

    return () => {
      settled = true;
      if (fallbackTimer !== undefined && typeof window !== 'undefined') {
        window.clearTimeout(fallbackTimer);
      }
      imgEl.removeEventListener('load', handleLoad);
      imgEl.removeEventListener('error', handleError);
    };
  }, [
    activeSrc,
    candidateIdx,
    candidates.length,
    fullSrc,
    phase,
    resolvedProxyFullSrc,
    retryTick,
  ]);

  const handleRetryFull = useCallback(
    (ev: React.MouseEvent) => {
      ev.stopPropagation();
      if (fullSrc) {
        clearJdDirectPreviewFailed(fullSrc);
      }
      // 重试时优先走服务端代理（若存在），避免重复踩直连异常
      const preferredIdx =
        resolvedProxyFullSrc && candidates.includes(resolvedProxyFullSrc)
          ? candidates.indexOf(resolvedProxyFullSrc)
          : 0;
      setCandidateIdx(preferredIdx);
      setPhase('loading');
      setRetryTick((prev) => prev + 1);
    },
    [candidates, fullSrc, resolvedProxyFullSrc],
  );

  const origProps = originalNode.props || {};
  const clonedNode = React.cloneElement(
    originalNode as React.ReactElement<
      React.ImgHTMLAttributes<HTMLImageElement> & Record<string, unknown>
    >,
    {
      key: `${activeSrc}-${retryTick}`,
      'data-jd-preview-primary': 'true',
      src: activeSrc,
      style: {
        ...(origProps.style || {}),
        maxWidth: 'min(86vw, 1240px)',
        maxHeight: 'calc(100vh - 208px)',
        width: 'auto',
        height: 'auto',
        objectFit: 'contain',
        pointerEvents: 'auto',
        opacity: loaded ? 1 : 0,
        transition: origProps.style?.transition
          ? `${origProps.style.transition}, opacity 0.16s ease`
          : 'transform 0.3s cubic-bezier(0.215, 0.61, 0.355, 1), opacity 0.16s ease',
      },
    },
  );

  return (
    <div
      ref={stageRef}
      style={{
        position: 'relative',
        width: '100%',
        height: '100%',
        paddingTop: 20,
        paddingBottom: 112,
        boxSizing: 'border-box',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        pointerEvents: 'none',
      }}
    >
      {showThumbPlaceholder && (
        <img
          data-jd-preview-placeholder="true"
          src={thumbSrc}
          alt=""
          aria-hidden="true"
          style={{
            position: 'absolute',
            maxWidth: 'min(86vw, 1240px)',
            maxHeight: 'calc(100vh - 208px)',
            objectFit: 'contain',
            filter: 'blur(2px)',
            opacity: 0.9,
            pointerEvents: 'none',
          }}
        />
      )}
      {phase === 'loading' && (
        <div
          aria-live="polite"
          style={{
            position: 'absolute',
            zIndex: 2,
            pointerEvents: 'none',
            display: 'inline-flex',
            alignItems: 'center',
            gap: 8,
            padding: '6px 14px',
            borderRadius: 999,
            background: 'rgba(15, 23, 42, 0.72)',
            color: '#f8fafc',
            fontSize: 12.5,
            boxShadow: '0 4px 16px rgba(0,0,0,0.28)',
          }}
        >
          <LoadingOutlined spin />
          <span>
            {isUsingProxyFallback
              ? '正在通过服务代理加载高清图...'
              : '图片加载中...'}
          </span>
        </div>
      )}
      {isUsingThumbFallback && (
        <button
          type="button"
          onClick={handleRetryFull}
          style={{
            position: 'absolute',
            top: 18,
            zIndex: 3,
            pointerEvents: 'auto',
            display: 'inline-flex',
            alignItems: 'center',
            gap: 6,
            padding: '5px 12px',
            borderRadius: 999,
            border: '1px solid rgba(255,255,255,0.22)',
            background: 'rgba(15, 23, 42, 0.72)',
            color: '#f8fafc',
            fontSize: 12,
            cursor: 'pointer',
            boxShadow: '0 4px 14px rgba(0,0,0,0.28)',
          }}
        >
          <ReloadOutlined />
          <span>高清原图暂不可达，已用缩略图兜底 · 点击重试</span>
        </button>
      )}
      {phase === 'failed' ? (
        <button
          type="button"
          aria-label="原图加载失败·点击重试"
          onClick={handleRetryFull}
          style={{
            pointerEvents: 'auto',
            display: 'inline-flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 10,
            padding: '22px 28px',
            borderRadius: 12,
            border: '1px solid rgba(255,255,255,0.18)',
            background: 'rgba(15, 23, 42, 0.78)',
            color: '#f8fafc',
            fontSize: 13,
            cursor: 'pointer',
            boxShadow: '0 8px 28px rgba(0,0,0,0.35)',
          }}
        >
          <ReloadOutlined style={{ fontSize: 22 }} />
          <span>图片加载失败 · 点击重试</span>
        </button>
      ) : (
        clonedNode
      )}
    </div>
  );
};

export interface JdImagePreviewGroupProps {
  rawUrls: string[];
  children: React.ReactNode;
}

/**
 * 京东图文增强型图片预览组：
 * 1. 通过独立上下文按需唤起受控 PreviewGroup，未点击预览时不提前请求原图；
 * 2. 打开预览与切换页码时自动预加载相邻原图（+/-3 张），大幅降低换图等待；
 * 3. 换图加载期间即时清除旧图画面，优先展示缩略图占位与加载提示，避免“页码变了但画面不动”。
 */
export const JdImagePreviewGroup: React.FC<JdImagePreviewGroupProps> = ({
  rawUrls,
  children,
}) => {
  const [previewOpen, setPreviewOpen] = useState(false);
  const [currentIdx, setCurrentIdx] = useState(0);

  const validDerivedList = useMemo(
    () =>
      rawUrls
        .map((raw) => deriveJdGridImageUrls(raw))
        .filter((item) => Boolean(item.fullSrc)),
    [rawUrls],
  );
  const fullUrls = useMemo(
    () => validDerivedList.map((item) => item.fullSrc),
    [validDerivedList],
  );
  const safeCurrentIdx = Math.min(currentIdx, Math.max(fullUrls.length - 1, 0));

  const openPreview = useCallback(
    (targetFullSrc: string) => {
      const idx = fullUrls.indexOf(targetFullSrc);
      const safeIdx = Math.max(idx, 0);
      setCurrentIdx(safeIdx);
      setPreviewOpen(true);
      preloadJdImageNeighbors(fullUrls, safeIdx, 3);
    },
    [fullUrls],
  );

  const contextValue = useMemo<JdPreviewGroupContextValue>(
    () => ({ openPreview }),
    [openPreview],
  );

  const previewConfig = useMemo(
    () => ({
      open: previewOpen,
      current: safeCurrentIdx,
      mask: { blur: true },
      onOpenChange: (open: boolean, info?: { current: number }) => {
        setPreviewOpen(open);
        if (open) {
          const idx = info?.current ?? safeCurrentIdx;
          preloadJdImageNeighbors(fullUrls, idx, 3);
        }
      },
      onChange: (current: number) => {
        setCurrentIdx(current);
        preloadJdImageNeighbors(fullUrls, current, 3);
      },
      imageRender: (
        originalNode: React.ReactElement,
        info: { current: number; image: { url?: string } },
      ) => {
        const entry = validDerivedList[info.current];
        const fullSrc = entry?.fullSrc || info.image?.url || '';
        const proxyFullSrc = entry?.proxyFullSrc || '';
        const directFallbackSrc = entry?.directFallbackSrc || '';
        const thumbSrc = entry?.thumbSrc || '';
        return (
          <JdPreviewStageImage
            key={`${info.current}-${fullSrc}`}
            originalNode={
              originalNode as React.ReactElement<
                React.ImgHTMLAttributes<HTMLImageElement>
              >
            }
            fullSrc={fullSrc}
            proxyFullSrc={proxyFullSrc}
            directFallbackSrc={directFallbackSrc}
            thumbSrc={thumbSrc}
          />
        );
      },
    }),
    [previewOpen, safeCurrentIdx, validDerivedList, fullUrls],
  );

  return (
    <JdPreviewGroupContext.Provider value={contextValue}>
      {children}
      {previewOpen && fullUrls.length > 0 && (
        <Image.PreviewGroup items={fullUrls} preview={previewConfig} />
      )}
    </JdPreviewGroupContext.Provider>
  );
};
