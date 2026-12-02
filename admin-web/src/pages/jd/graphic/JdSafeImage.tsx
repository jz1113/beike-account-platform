import {
  LoadingOutlined,
  PictureOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { Image } from 'antd';
import React, { useEffect, useMemo, useReducer, useState } from 'react';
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
 * 2. 图片加载失败时 onError 自动切换为纯净圆角占位图标框。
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

const JD_PRELOADED_MAX_SIZE = 256;
const jdPreloadedFullUrls = new Set<string>();
const jdPreloadingFullUrls = new Set<string>();

function markJdImagePreloaded(url: string) {
  if (!url) return;
  if (jdPreloadedFullUrls.size >= JD_PRELOADED_MAX_SIZE) {
    const oldest = jdPreloadedFullUrls.values().next().value;
    if (oldest) jdPreloadedFullUrls.delete(oldest);
  }
  jdPreloadedFullUrls.add(url);
}

/** 后台预加载单张大图至浏览器缓存，避免点击查看或切图时才开始下载 */
export function preloadJdImageUrl(url?: string) {
  const trimmed = (url || '').trim();
  if (
    !trimmed ||
    typeof window === 'undefined' ||
    typeof window.Image === 'undefined'
  ) {
    return;
  }
  if (jdPreloadedFullUrls.has(trimmed) || jdPreloadingFullUrls.has(trimmed)) {
    return;
  }
  jdPreloadingFullUrls.add(trimmed);
  const img = new window.Image();
  img.decoding = 'async';
  img.onload = () => {
    jdPreloadingFullUrls.delete(trimmed);
    markJdImagePreloaded(trimmed);
  };
  img.onerror = () => {
    jdPreloadingFullUrls.delete(trimmed);
  };
  img.src = trimmed;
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
    preloadJdImageUrl(fullUrls[idx]);
  }
}

/** 判断原始图片地址是否支持后端 s800x800_jfs -> s360x360_jfs 缩略图转换 */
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
    return isJdHost && parsed.pathname.includes('/s800x800_jfs/');
  } catch {
    return false;
  }
}

export function deriveJdGridImageUrls(rawUrl?: string): {
  thumbSrc: string;
  fullSrc: string;
} {
  const trimmed = (rawUrl || '').trim();
  if (!trimmed) {
    return { thumbSrc: '', fullSrc: '' };
  }
  const fullSrc = buildJdImageUrl(trimmed);
  // 仅当后端确实能生成更轻量的 s360x360 缩略图时才区分 thumbSrc，
  // 其余地址直接复用 fullSrc，避免大图预览与列表网格重复拉取同一份原图。
  const thumbSrc = supportsJdThumbProxy(trimmed)
    ? buildJdImageUrl(trimmed, { thumb: true })
    : fullSrc;
  return { thumbSrc, fullSrc };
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

export interface JdGridPreviewImageProps {
  rawUrl: string;
  alt?: string;
  width?: number | string;
  height?: number | string;
  style?: React.CSSProperties;
  className?: string;
}

/**
 * 京东图文网格安全预览图组件：
 * 1. 列表网格默认加载 thumb=1 轻量缩略图，Antd Image 弹窗预览保持 800x800 原图；
 * 2. 加载期间展示柔和呼吸骨架与加载图标，避免空白灰框；
 * 3. 缩略图首次 onError 自动降级回退原图 URL 重试 1 次，仍失败则展示可点击重试占位块。
 */
export const JdGridPreviewImage: React.FC<JdGridPreviewImageProps> = ({
  rawUrl,
  alt = '',
  width = '100%',
  height = '100%',
  style,
  className,
}) => {
  const [state, dispatch] = useReducer(
    jdGridImageReducer,
    rawUrl,
    createInitialJdGridImageState,
  );

  useEffect(() => {
    ensureShimmerKeyframes();
  }, []);

  useEffect(() => {
    dispatch({ type: 'SYNC_URL', rawUrl });
  }, [rawUrl]);

  const { thumbSrc, fullSrc } = useMemo(
    () => deriveJdGridImageUrls(rawUrl),
    [rawUrl],
  );
  const activeSrc = state.usingFallbackFull ? fullSrc : thumbSrc;
  const canFallbackToFull = Boolean(
    fullSrc && thumbSrc && thumbSrc !== fullSrc,
  );
  const previewConfig = useMemo(() => ({ src: fullSrc }), [fullSrc]);

  return (
    <div
      className={className}
      data-jd-image-phase={state.phase}
      onMouseEnter={() => {
        if (fullSrc && fullSrc !== activeSrc) {
          preloadJdImageUrl(fullSrc);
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
          <Image
            key={`${activeSrc}-${state.retryCount}`}
            src={activeSrc}
            alt={alt}
            width="100%"
            height="100%"
            preview={previewConfig}
            onLoad={() => {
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
            styles={{
              root: {
                width: '100%',
                height: '100%',
                display: 'block',
              },
              image: {
                width: '100%',
                height: '100%',
                objectFit: style?.objectFit ?? 'cover',
                display: 'block',
                opacity: state.phase === 'loaded' ? 1 : 0,
                transition: 'opacity 0.2s ease',
              },
            }}
          />
        </>
      )}
    </div>
  );
};

interface JdPreviewStageImageProps {
  originalNode: React.ReactElement<React.ImgHTMLAttributes<HTMLImageElement>>;
  fullSrc: string;
  thumbSrc: string;
}

/**
 * 预览弹窗内的单图过渡舞台：
 * - 以 fullSrc 作为 key 重新挂载，彻底避免切换页码时旧图残留假死；
 * - 原图未下载完时先用已缓存的缩略图秒出占位 + 居中加载提示，原图就绪后无闪烁切入。
 */
const JdPreviewStageImage: React.FC<JdPreviewStageImageProps> = ({
  originalNode,
  fullSrc,
  thumbSrc,
}) => {
  const [loaded, setLoaded] = useState<boolean>(() =>
    Boolean(fullSrc && jdPreloadedFullUrls.has(fullSrc)),
  );
  const showThumbPlaceholder = Boolean(
    !loaded && thumbSrc && thumbSrc !== fullSrc,
  );

  const origProps = originalNode.props || {};
  const clonedNode = React.cloneElement(originalNode, {
    onLoad: (ev: React.SyntheticEvent<HTMLImageElement>) => {
      if (fullSrc) markJdImagePreloaded(fullSrc);
      setLoaded(true);
      origProps.onLoad?.(ev);
    },
    onError: (ev: React.SyntheticEvent<HTMLImageElement>) => {
      setLoaded(true);
      origProps.onError?.(ev);
    },
    style: {
      ...(origProps.style || {}),
      opacity: loaded ? 1 : 0,
      transition: 'opacity 0.16s ease',
    },
  });

  return (
    <div
      style={{
        position: 'relative',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        minWidth: 260,
        minHeight: 260,
      }}
    >
      {showThumbPlaceholder && (
        <img
          src={thumbSrc}
          alt=""
          aria-hidden="true"
          style={{
            position: 'absolute',
            maxWidth: '100%',
            maxHeight: '100%',
            objectFit: 'contain',
            filter: 'blur(2px)',
            opacity: 0.9,
            pointerEvents: 'none',
          }}
        />
      )}
      {!loaded && (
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
          <span>图片加载中...</span>
        </div>
      )}
      {clonedNode}
    </div>
  );
};

export interface JdImagePreviewGroupProps {
  rawUrls: string[];
  children: React.ReactNode;
}

/**
 * 京东图文增强型图片预览组：
 * 1. 打开预览与切换页码时自动预加载相邻原图（+/-3 张），大幅降低换图等待；
 * 2. 换图加载期间即时清除旧图画面，优先展示缩略图占位与加载提示，避免“页码变了但画面不动”。
 */
export const JdImagePreviewGroup: React.FC<JdImagePreviewGroupProps> = ({
  rawUrls,
  children,
}) => {
  const derivedList = useMemo(
    () => rawUrls.map((raw) => deriveJdGridImageUrls(raw)),
    [rawUrls],
  );
  const fullUrls = useMemo(
    () => derivedList.map((item) => item.fullSrc),
    [derivedList],
  );

  const previewConfig = useMemo(
    () => ({
      onOpenChange: (open: boolean, info: { current: number }) => {
        if (open) {
          preloadJdImageNeighbors(fullUrls, info.current, 3);
        }
      },
      onChange: (current: number) => {
        preloadJdImageNeighbors(fullUrls, current, 3);
      },
      imageRender: (
        originalNode: React.ReactElement,
        info: { current: number; image: { url?: string } },
      ) => {
        const entry = derivedList[info.current];
        const fullSrc = entry?.fullSrc || info.image?.url || '';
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
            thumbSrc={thumbSrc}
          />
        );
      },
    }),
    [derivedList, fullUrls],
  );

  return (
    <Image.PreviewGroup preview={previewConfig}>{children}</Image.PreviewGroup>
  );
};
