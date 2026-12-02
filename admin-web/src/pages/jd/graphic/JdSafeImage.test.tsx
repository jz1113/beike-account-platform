import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getAuthToken: vi.fn<() => string | null>(),
}));

vi.mock('@/requestErrorConfig', () => ({
  expireManageSession: vi.fn(),
  getAuthToken: mocks.getAuthToken,
}));

import { buildJdImageUrl } from '@/services/manage/jd';
import {
  createInitialJdGridImageState,
  deriveJdGridImageUrls,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdThumb,
  jdGridImageReducer,
  supportsJdThumbProxy,
} from './JdSafeImage';

describe('buildJdImageUrl 缩略图与鉴权扩展', () => {
  beforeEach(() => {
    mocks.getAuthToken.mockReturnValue(null);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('不传 options 时与原有代理 URL 行为完全一致', () => {
    const raw =
      'https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/a.jpg';
    expect(buildJdImageUrl(raw)).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(raw)}`,
    );
    expect(buildJdImageUrl('//img11.360buyimg.com/a.jpg')).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent('https://img11.360buyimg.com/a.jpg')}`,
    );
    expect(buildJdImageUrl('/api/jd/files/1/a.jpg')).toBe(
      '/api/jd/files/1/a.jpg',
    );
    expect(buildJdImageUrl('data:image/png;base64,abc')).toBe(
      'data:image/png;base64,abc',
    );
    expect(buildJdImageUrl('')).toBe('');
  });

  it('传 { thumb: true } 时在代理路径后追加 &thumb=1 并正确透传 buildAuthedDownloadUrl', () => {
    const raw =
      'https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/a.jpg';
    expect(buildJdImageUrl(raw, { thumb: true })).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(raw)}&thumb=1`,
    );

    mocks.getAuthToken.mockReturnValue('jwt-token-123');
    vi.stubGlobal('window', {
      location: {
        href: 'http://127.0.0.1:5173/jd/graphic/detail?id=1',
        origin: 'http://127.0.0.1:5173',
      },
    });
    const authed = buildJdImageUrl(raw, { thumb: true });
    const parsed = new URL(authed);
    expect(parsed.pathname).toBe('/api/jd/proxy-image');
    expect(parsed.searchParams.get('url')).toBe(raw);
    expect(parsed.searchParams.get('thumb')).toBe('1');
    expect(parsed.searchParams.get('token')).toBe('jwt-token-123');

    // 非 s800x800_jfs 路径直接复用 fullSrc，避免大图预览与列表网格重复拉取同一份原图
    const nonThumbJdUrl =
      'https://img11.360buyimg.com/n0/jfs/t1/100/200/raw.jpg';
    expect(supportsJdThumbProxy(nonThumbJdUrl)).toBe(false);
    const derivedNonThumb = deriveJdGridImageUrls(nonThumbJdUrl);
    expect(derivedNonThumb.thumbSrc).toBe(derivedNonThumb.fullSrc);
    expect(derivedNonThumb.thumbSrc).not.toContain('thumb=1');
    expect(supportsJdThumbProxy(raw)).toBe(true);

    // 本地接口、blob、data 不受 thumb 参数干扰
    expect(
      buildJdImageUrl('/api/jd/graphic/sku-files/1/ref.jpg', { thumb: true }),
    ).toContain('/api/jd/graphic/sku-files/1/ref.jpg');
    expect(
      buildJdImageUrl('/api/jd/graphic/sku-files/1/ref.jpg', { thumb: true }),
    ).not.toContain('thumb=1');
    expect(buildJdImageUrl('blob:https://example.com/1', { thumb: true })).toBe(
      'blob:https://example.com/1',
    );
  });
});

describe('JdSafeImage (JdThumb & JdGridPreviewImage)', () => {
  it('保留 JdThumb 与 JD_IMAGE_FALLBACK_DATA_URI 兼容性', () => {
    expect(JD_IMAGE_FALLBACK_DATA_URI).toContain('data:image/svg+xml');
    const emptyHtml = renderToStaticMarkup(<JdThumb src="" />);
    expect(emptyHtml).toContain('anticon-picture');

    const imgHtml = renderToStaticMarkup(
      <JdThumb src="/api/jd/files/1/cover.jpg" width={48} height={48} />,
    );
    expect(imgHtml).toContain('src="/api/jd/files/1/cover.jpg"');
  });

  it('JdGridPreviewImage 默认使用 thumb=1 缩略图并展示加载骨架，空地址展示重试占位块', () => {
    const raw =
      'https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/demo.jpg';
    const html = renderToStaticMarkup(
      <JdGridPreviewImage rawUrl={raw} alt="商品图" />,
    );
    expect(html).toContain('data-jd-image-phase="loading"');
    expect(html).toContain('data-jd-image-skeleton="true"');
    expect(html).toContain('anticon-loading');
    expect(html).toContain('&amp;thumb=1');
    expect(html).toContain('alt="商品图"');

    const emptyHtml = renderToStaticMarkup(<JdGridPreviewImage rawUrl="" />);
    expect(emptyHtml).toContain('data-jd-image-phase="failed"');
    expect(emptyHtml).toContain('图片失效·点击重试');
  });

  it('状态机支持首轮缩略图失败自动回退原图重试 1 次、二次失败转占位块及点击重试复位', () => {
    const raw =
      'https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/demo.jpg';
    const { thumbSrc, fullSrc } = deriveJdGridImageUrls(raw);
    expect(thumbSrc).toContain('&thumb=1');
    expect(fullSrc).not.toContain('thumb=1');
    const canFallbackToFull = thumbSrc !== fullSrc;

    // 1. 初始态：加载 thumbSrc + 显示骨架
    let state = createInitialJdGridImageState(raw);
    expect(state).toEqual({
      rawUrl: raw,
      phase: 'loading',
      usingFallbackFull: false,
      retryCount: 0,
    });

    // 2. 首次 onError：自动降级到 800x800 原图重试 1 次
    state = jdGridImageReducer(state, {
      type: 'LOAD_ERROR',
      canFallbackToFull,
    });
    expect(state).toEqual({
      rawUrl: raw,
      phase: 'loading',
      usingFallbackFull: true,
      retryCount: 0,
    });

    // 3. 回退后加载成功：进入 loaded
    const loadedState = jdGridImageReducer(state, { type: 'LOAD_SUCCESS' });
    expect(loadedState.phase).toBe('loaded');

    // 4. 若回退原图也失败：进入 failed 占位块
    state = jdGridImageReducer(state, {
      type: 'LOAD_ERROR',
      canFallbackToFull,
    });
    expect(state.phase).toBe('failed');

    // 5. 点击“图片失效·点击重试”：重新从 thumbSrc 开始加载并递增 retryCount
    state = jdGridImageReducer(state, { type: 'RETRY' });
    expect(state).toEqual({
      rawUrl: raw,
      phase: 'loading',
      usingFallbackFull: false,
      retryCount: 1,
    });

    // 6. 本地图片（thumbSrc === fullSrc）首次失败直接进入 failed
    const localUrl = '/api/jd/graphic/sku-files/12/ref_1.jpg';
    let localState = createInitialJdGridImageState(localUrl);
    expect(localState.usingFallbackFull).toBe(true);
    localState = jdGridImageReducer(localState, {
      type: 'LOAD_ERROR',
      canFallbackToFull: false,
    });
    expect(localState.phase).toBe('failed');

    // 7. rawUrl 变更时重置状态
    const switched = jdGridImageReducer(localState, {
      type: 'SYNC_URL',
      rawUrl: raw,
    });
    expect(switched).toEqual(createInitialJdGridImageState(raw));
  });
});
