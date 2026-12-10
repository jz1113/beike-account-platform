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
  buildJdPreviewCandidateUrls,
  buildJdThumbImageUrl,
  clearJdDirectPreviewFailed,
  createInitialJdGridImageState,
  deriveJdGridImageUrls,
  isJdImageLoaded,
  JD_IMAGE_FALLBACK_DATA_URI,
  JdGridPreviewImage,
  JdImagePreviewGroup,
  JdPreviewStageImage,
  JdThumb,
  jdGridImageReducer,
  markJdDirectPreviewFailed,
  markJdImageLoaded,
  preloadJdImageUrl,
  preloadJdPostImages,
  preloadJdSkuImages,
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

  it('无 CDN 火山 TOS 源站图片统一走本机热缓存代理，volccdn CDN 保持 x-tos-process 直连，第三方 CDN 保持直连', () => {
    const tosUrl =
      'https://my-bucket.tos-cn-beijing.volces.com/jd-graphic/visual-assets/env_sheet/v1.jpg';
    const cdnUrl =
      'https://cdn-tos.volccdn.com/jd-graphic/visual-assets/env_sheet/v1.jpg';
    const ossUrl =
      'https://my-bucket.oss-cn-beijing.aliyuncs.com/jd-graphic/multiview/1/mv.jpg';
    const qiniuUrl =
      'https://cdn-demo.qiniucdn.com/jd-graphic/visual-assets/pose_single/p1.png';
    expect(buildJdImageUrl(tosUrl)).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(tosUrl)}`,
    );
    expect(buildJdImageUrl(tosUrl, { thumb: true })).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(tosUrl)}&thumb=1`,
    );
    expect(supportsJdThumbProxy(tosUrl)).toBe(true);
    expect(supportsJdThumbProxy(cdnUrl)).toBe(true);
    expect(buildJdImageUrl(cdnUrl)).toBe(cdnUrl);
    expect(buildJdImageUrl(cdnUrl, { thumb: true })).toBe(
      `${cdnUrl}?x-tos-process=image%2Fresize%2Cw_480%2Fquality%2Cq_75%2Fformat%2Cwebp`,
    );
    expect(
      buildJdImageUrl('/api/jd/graphic/visual-assets/files/env_sheet/v1.jpg', {
        thumb: true,
      }),
    ).toBe('/api/jd/graphic/visual-assets/files/env_sheet/v1.jpg?thumb=1');
    expect(buildJdImageUrl(ossUrl)).toBe(ossUrl);
    expect(buildJdImageUrl(qiniuUrl)).toBe(qiniuUrl);

    vi.stubGlobal('localStorage', {
      getItem: (k: string) =>
        k === 'storage_public_domain' ? 'https://assets.example.com' : null,
    });
    const customUrl = 'https://assets.example.com/jd-graphic/env/e1.jpg';
    expect(buildJdImageUrl(customUrl)).toBe(customUrl);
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

    // 已经过 buildAuthedDownloadUrl 处理的同源 /api/... 地址再次调用保持幂等
    const localApiAuthed = buildJdImageUrl('/api/jd/files/1/finished.png');
    expect(buildJdImageUrl(localApiAuthed)).toBe(localApiAuthed);
    expect(buildJdImageUrl(authed)).toBe(authed);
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

  it('JdGridPreviewImage 使用原生 img 与受控 JdImagePreviewGroup（不嵌套 ant-image 双重请求）', () => {
    const raw =
      'https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/demo.jpg';
    const html = renderToStaticMarkup(
      <JdImagePreviewGroup rawUrls={[raw]}>
        <JdGridPreviewImage rawUrl={raw} alt="商品图" />
      </JdImagePreviewGroup>,
    );
    expect(html).not.toContain('ant-image-img');
    expect(html).toContain('fetchPriority="high"');
    expect(html).toContain('&amp;thumb=1');
  });

  it('buildJdThumbImageUrl 与客户端已加载缓存标记函数按预期工作', () => {
    const raw =
      'https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/list.jpg';
    const thumb = buildJdThumbImageUrl(raw);
    expect(thumb).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(raw)}&thumb=1`,
    );
    expect(isJdImageLoaded(thumb)).toBe(false);
    markJdImageLoaded(thumb);
    expect(isJdImageLoaded(thumb)).toBe(true);

    // SSR/无 window 环境调用 preloadJdSkuImages 安全无异常
    expect(() =>
      preloadJdSkuImages(
        {
          coverUrl: raw,
          mainImages: [raw],
        },
        { includeFull: true, priority: 'high' },
      ),
    ).not.toThrow();
  });

  it('JdPreviewStageImage 强制约束视口最大宽高且支持背景遮罩穿透点击', () => {
    const html = renderToStaticMarkup(
      <JdPreviewStageImage
        originalNode={<img src="/full.jpg" alt="大图" />}
        fullSrc="/full.jpg"
        thumbSrc="/thumb.jpg"
      />,
    );
    expect(html).toContain('calc(100vh - 208px)');
    expect(html).toContain('min(86vw, 1240px)');
    expect(html).toContain('pointer-events:none');
    expect(html).toContain('pointer-events:auto');
    expect(html).toContain('data-jd-preview-placeholder="true"');
    expect(html).toContain('data-jd-preview-primary="true"');
    expect(html).toContain('transform 0.3s');
  });

  it('外链直连预览支持 forceProxy、无 CDN TOS 源站优先高清代理并保留源站兜底、HTTPS 混合内容防拦截以及多级候选自愈链路', () => {
    mocks.getAuthToken.mockReturnValue(null);
    // 1. 无 CDN 火山 TOS 源站：默认优先走服务端高清代理，再降级源站直连，最后兜底缩略图
    const tosUrl =
      'https://jdtw.tos-cn-beijing.volces.com/posts/demo-slot/3.jpg';
    const proxyFull = buildJdImageUrl(tosUrl, { forceProxy: true });
    expect(proxyFull).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(tosUrl)}`,
    );

    const derivedTos = deriveJdGridImageUrls(tosUrl);
    expect(derivedTos.fullSrc).toBe(proxyFull);
    expect(derivedTos.proxyFullSrc).toBe('');
    expect(derivedTos.directFallbackSrc).toBe(tosUrl);
    expect(derivedTos.thumbSrc).toBe(`${proxyFull}&thumb=1`);
    expect(
      buildJdPreviewCandidateUrls(
        derivedTos.fullSrc,
        derivedTos.proxyFullSrc,
        derivedTos.thumbSrc,
        derivedTos.directFallbackSrc,
      ),
    ).toEqual([proxyFull, tosUrl, `${proxyFull}&thumb=1`]);

    // 2. 第三方直连 CDN：候选链路按 直连原图 -> 服务端代理原图 -> 缩略图 顺序去重
    const cdnUrl =
      'https://cdn-tos.volccdn.com/posts/demo-slot/3.jpg';
    const cdnProxyFull = buildJdImageUrl(cdnUrl, { forceProxy: true });
    const derivedCdn = deriveJdGridImageUrls(cdnUrl);
    expect(derivedCdn.fullSrc).toBe(cdnUrl);
    expect(derivedCdn.proxyFullSrc).toBe(cdnProxyFull);
    expect(derivedCdn.directFallbackSrc).toBe('');
    expect(
      buildJdPreviewCandidateUrls(
        derivedCdn.fullSrc,
        derivedCdn.proxyFullSrc,
        derivedCdn.thumbSrc,
      ),
    ).toEqual([cdnUrl, cdnProxyFull, derivedCdn.thumbSrc]);

    // 未显式传 proxyFullSrc 时也能自动推导服务端代理候选
    expect(
      buildJdPreviewCandidateUrls(cdnUrl, undefined, derivedCdn.thumbSrc),
    ).toEqual([cdnUrl, cdnProxyFull, derivedCdn.thumbSrc]);

    // 本地接口不重复套代理
    expect(
      deriveJdGridImageUrls('/api/jd/files/10/3.jpg').proxyFullSrc,
    ).toBe('');

    // 直连已标记失败时，JdPreviewStageImage 首帧直接切换至服务端代理原图
    markJdDirectPreviewFailed(cdnUrl);
    const fallbackHtml = renderToStaticMarkup(
      <JdPreviewStageImage
        originalNode={<img src={cdnUrl} alt="成品图" />}
        fullSrc={cdnUrl}
        proxyFullSrc={cdnProxyFull}
        thumbSrc={derivedCdn.thumbSrc}
      />,
    );
    expect(fallbackHtml).toContain(
      `src="/api/jd/proxy-image?url=${encodeURIComponent(cdnUrl)}"`,
    );
    expect(fallbackHtml).toContain('正在通过服务代理加载高清图');
    clearJdDirectPreviewFailed(cdnUrl);

    // HTTPS 生产页下遇到 http:// 云存储外链强制走同源代理且不生成 http:// 源站兜底，杜绝 Mixed Content 裂图
    vi.stubGlobal('window', {
      location: {
        href: 'https://beikeagc.online/manage/jd/graphic/audit',
        origin: 'https://beikeagc.online',
        protocol: 'https:',
      },
    });
    const httpTosUrl =
      'http://jdtw.tos-cn-beijing.volces.com/posts/demo-slot/3.jpg';
    expect(buildJdImageUrl(httpTosUrl)).toBe(
      `/api/jd/proxy-image?url=${encodeURIComponent(httpTosUrl)}`,
    );
    expect(deriveJdGridImageUrls(httpTosUrl).directFallbackSrc).toBe('');
    mocks.getAuthToken.mockReturnValue('prod-jwt-token');
    expect(buildJdImageUrl(httpTosUrl)).toBe(
      `https://beikeagc.online/api/jd/proxy-image?url=${encodeURIComponent(httpTosUrl)}&token=prod-jwt-token`,
    );
    vi.unstubAllGlobals();
  });

  it('preloadJdPostImages 对无 CDN 的 TOS 源站统一走本机热缓存缩略图代理，对 volccdn CDN 走直连 WebP 缩略图', () => {
    mocks.getAuthToken.mockReturnValue(null);
    const requestedSrcs: string[] = [];
    class MockImage {
      decoding = '';
      fetchPriority = '';
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      set src(val: string) {
        requestedSrcs.push(val);
        this.onload?.();
      }
    }
    vi.stubGlobal('window', {
      Image: MockImage,
      location: {
        href: 'http://127.0.0.1:5173/manage/jd/graphic/audit',
        origin: 'http://127.0.0.1:5173',
      },
    });

    const tosImages = [1, 2, 3, 4].map(
      (i) => `https://jdtw.tos-cn-beijing.volces.com/posts/demo-slot/${i}.jpg`,
    );
    preloadJdPostImages(
      {
        coverUrl: tosImages[0],
        mediaFiles: tosImages.map((url) => ({ url })),
      },
      { priority: 'low' },
    );

    expect(requestedSrcs).toHaveLength(4);
    for (let i = 0; i < 4; i += 1) {
      expect(requestedSrcs[i]).toBe(
        `/api/jd/proxy-image?url=${encodeURIComponent(tosImages[i])}&thumb=1`,
      );
      expect(requestedSrcs[i]).toBe(buildJdThumbImageUrl(tosImages[i]));
    }
    vi.unstubAllGlobals();
  });

  it('预加载慢图在 15 秒超时后自动回收槽位，且等待队列有最大容量上限', () => {
    vi.useFakeTimers();
    const requestedSrcs: string[] = [];
    class HangingImage {
      decoding = '';
      fetchPriority = '';
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      set src(val: string) {
        if (val) requestedSrcs.push(val);
      }
    }
    vi.stubGlobal('window', {
      Image: HangingImage,
      location: {
        href: 'http://127.0.0.1:5173/manage/jd/graphic/audit',
        origin: 'http://127.0.0.1:5173',
      },
    });

    // 2 个并发槽位 + 最多 64 个排队项；第 67+ 个低优先级项会被丢弃
    for (let i = 0; i < 80; i += 1) {
      preloadJdImageUrl(`https://cdn-timeout.example.test/img-${i}.jpg`, {
        priority: 'low',
      });
    }
    expect(requestedSrcs).toHaveLength(2);

    // 推进 15 秒后两个慢图槽位被回收，并立即拉起后续 2 张
    vi.advanceTimersByTime(15_000);
    expect(requestedSrcs).toHaveLength(4);

    // 推进足够多轮以排空所有已入队项（2 并发 + 64 队列 = 66，不会达到 80）
    vi.advanceTimersByTime(15_000 * 40);
    expect(requestedSrcs).toHaveLength(66);

    vi.useRealTimers();
    vi.unstubAllGlobals();
  });
});
