import { request } from '@umijs/max';
import {
  type ApiRes,
  buildAuthedDownloadUrl,
  downloadPostBlob,
  postFormData,
  unwrap,
} from './transport';
import type {
  JdAiStatusInfo,
  JdAuditAssetDisposition,
  JdAuditFeedback,
  JdAuditQualityStats,
  JdAutoPostResponse,
  JdBizType,
  JdCollectJobStatus,
  JdContentItem,
  JdContentRecipeResponse,
  JdFilteredImageEntry,
  JdFilterJobStatus,
  JdItemRecipeAssetsResponse,
  JdMediaFile,
  JdMultiviewJobStatus,
  JdMultiviewPlan,
  JdPreviewPromptResponse,
  JdQualityGrade,
  JdSkuImportCommitResponse,
  JdSkuImportPreviewResponse,
  JdSkuMultiview,
  JdSkuPoolDetailResponse,
  JdSkuPoolItem,
  JdSkuPoolListResponse,
  JdSummary,
  JdVideoBatchJobStatus,
  JdVideoJobItem,
  JdVideoRecipeMeta,
  JdVideoRemuxReq,
  JdVideoSkuListResponse,
  JdVideoVoicePoolResponse,
  JdVisualAssetDeleteResponse,
  JdVisualAssetImportResponse,
  JdVisualAssetListResponse,
  JdVisualAssetPurgeResponse,
  JdVisualAssetTagPatch,
  JdVisualAssetItem,
  JdVisualAssetToggleResponse,
  JdVisualSceneGroupDeleteResponse,
  JdVisualSceneGroupToggleResponse,
} from './types';

function readBrowserWanbangHeaders(): Record<string, string> {
  try {
    const key = localStorage.getItem('wanbang_api_key')?.trim() || '';
    const secret = localStorage.getItem('wanbang_api_secret')?.trim() || '';
    if (key && secret) {
      return {
        'x-wanbang-key': key,
        'x-wanbang-secret': secret,
      };
    }
  } catch {
    // 忽略浏览器隐私模式存储限制
  }
  return {};
}

export interface BuildJdImageUrlOptions {
  thumb?: boolean;
  /** 强制经由后端 /api/jd/proxy-image 代理外链图片（用于直连云存储失败/超时时的自动自愈回退） */
  forceProxy?: boolean;
}

const DIRECT_CLOUD_STORAGE_SUFFIXES = [
  '.volces.com',
  '.volccdn.com',
  '.aliyuncs.com',
  '.qiniucdn.com',
  '.clouddn.com',
  '.qiniup.com',
];

function isVolcCdnRasterUrl(parsed: URL): boolean {
  const host = parsed.hostname.toLowerCase();
  const isCdnHost = host === 'volccdn.com' || host.endsWith('.volccdn.com');
  return isCdnHost && /\.(?:jpe?g|png|webp)$/i.test(parsed.pathname);
}

function isVolcTosOriginUrl(parsed: URL): boolean {
  const host = parsed.hostname.toLowerCase();
  return host === 'volces.com' || host.endsWith('.volces.com');
}

function isVolcTosOriginRasterUrl(parsed: URL): boolean {
  return (
    isVolcTosOriginUrl(parsed) && /\.(?:jpe?g|png|webp)$/i.test(parsed.pathname)
  );
}

function isDirectCloudStorageUrl(parsed: URL): boolean {
  const host = parsed.hostname.toLowerCase();
  if (!host) return false;
  if (
    DIRECT_CLOUD_STORAGE_SUFFIXES.some(
      (suffix) => host === suffix.slice(1) || host.endsWith(suffix),
    )
  ) {
    return true;
  }
  try {
    const customDomain = (
      localStorage.getItem('storage_public_domain') || ''
    ).trim();
    if (customDomain) {
      const normalizedCustom = customDomain.includes('://')
        ? customDomain
        : `https://${customDomain}`;
      const customHost = new URL(normalizedCustom).hostname.toLowerCase();
      if (customHost && host === customHost) {
        return true;
      }
    }
  } catch {
    // 忽略本地配置解析异常
  }
  return false;
}

export function buildJdImageUrl(
  rawUrl?: string,
  options?: BuildJdImageUrlOptions,
): string {
  const url = (rawUrl || '').trim();
  if (!url) return '';
  if (url.startsWith('blob:') || url.startsWith('data:')) return url;
  if (url.startsWith('/api/')) {
    const withThumb =
      options?.thumb &&
      url.startsWith('/api/jd/graphic/visual-assets/files/') &&
      !/[?&]thumb=/.test(url)
        ? `${url}${url.includes('?') ? '&' : '?'}thumb=1`
        : url;
    return buildAuthedDownloadUrl(withThumb);
  }
  if (
    url.startsWith('//') ||
    url.startsWith('http://') ||
    url.startsWith('https://')
  ) {
    const normalized = url.startsWith('//') ? `https:${url}` : url;
    try {
      const baseOrigin =
        typeof window !== 'undefined'
          ? window.location.href
          : 'http://localhost/';
      const parsed = new URL(normalized, baseOrigin);
      if (
        typeof window !== 'undefined' &&
        parsed.origin === window.location.origin &&
        parsed.pathname.startsWith('/api/')
      ) {
        if (!parsed.searchParams.has('token')) {
          return buildAuthedDownloadUrl(`${parsed.pathname}${parsed.search}`);
        }
        return normalized;
      }
      // HTTPS 生产页禁止直连 http:// 外链（避免浏览器 Mixed Content 拦截导致裂图），统一改走同源安全代理
      const isMixedContentHttp =
        typeof window !== 'undefined' &&
        window.location.protocol === 'https:' &&
        parsed.protocol === 'http:';
      // 无 CDN 的 .volces.com 源站图片统一走后端热缓存通道（thumb=1 返回 480px WebP，原图返回 1920px 高清 WebP），
      // 避开 TOS 源站直下原始大 JPEG 慢速限流（10–15s+）导致的大图预览超时降级；绑定 volccdn/自定义 CDN 后仍保持直连。
      if (
        !options?.forceProxy &&
        !isMixedContentHttp &&
        !isVolcTosOriginRasterUrl(parsed) &&
        !(options?.thumb && isVolcTosOriginUrl(parsed)) &&
        isDirectCloudStorageUrl(parsed)
      ) {
        if (
          options?.thumb &&
          isVolcCdnRasterUrl(parsed) &&
          !parsed.searchParams.has('x-tos-process')
        ) {
          parsed.searchParams.set(
            'x-tos-process',
            'image/resize,w_480/quality,q_75/format,webp',
          );
          return parsed.toString();
        }
        return normalized;
      }
    } catch {
      // 忽略 URL 解析异常，继续走代理拼装
    }
    const thumbSuffix = options?.thumb ? '&thumb=1' : '';
    return buildAuthedDownloadUrl(
      `/api/jd/proxy-image?url=${encodeURIComponent(normalized)}${thumbSuffix}`,
    );
  }
  return url;
}

export const jdApi = {
  // 2B. 京东-图文业务 & 京东-视频业务（真实图片/视频流式存储、质检与 Excel 导入导出）
  getJdSummary: (bizType: JdBizType, orgId?: number) =>
    unwrap(
      request<ApiRes<JdSummary>>(`/api/jd/${bizType}/summary`, {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  listJdItems: (
    bizType: JdBizType,
    params?: {
      orgId?: number;
      auditStatus?: string;
      online?: string;
      channel?: string;
      keyword?: string;
      limit?: number;
    },
  ) =>
    unwrap(
      request<ApiRes<JdContentItem[]>>(`/api/jd/${bizType}/items`, { params }),
    ),
  saveJdItem: (
    bizType: JdBizType,
    payload: Partial<JdContentItem>,
    options?: {
      files?: File[];
      cover?: File | null;
      replaceMedia?: boolean;
    },
  ) => {
    const files = options?.files || [];
    const cover = options?.cover || null;
    if (files.length > 0 || cover || options?.replaceMedia) {
      const fd = new FormData();
      if (payload.skuId !== undefined) fd.append('skuId', payload.skuId);
      if (payload.productName !== undefined)
        fd.append('productName', payload.productName);
      if (payload.productUrl !== undefined)
        fd.append('productUrl', payload.productUrl);
      if (payload.category !== undefined)
        fd.append('category', payload.category);
      if (payload.channel !== undefined) fd.append('channel', payload.channel);
      if (payload.title !== undefined) fd.append('title', payload.title);
      if (payload.bodyText !== undefined)
        fd.append('bodyText', payload.bodyText);
      if (payload.durationSec !== undefined)
        fd.append('durationSec', String(payload.durationSec));
      if (payload.aspectRatio !== undefined)
        fd.append('aspectRatio', payload.aspectRatio);
      if (payload.slotIndex !== undefined)
        fd.append('slotIndex', String(payload.slotIndex));
      if (payload.directionTag !== undefined)
        fd.append('directionTag', payload.directionTag);
      if (payload.catL1 !== undefined) fd.append('catL1', payload.catL1);
      if (payload.catL2 !== undefined) fd.append('catL2', payload.catL2);
      if (payload.catL3 !== undefined) fd.append('catL3', payload.catL3);
      if (payload.skuPoolId !== undefined)
        fd.append('skuPoolId', String(payload.skuPoolId));
      if (payload.assignDate !== undefined)
        fd.append('assignDate', payload.assignDate);
      if (payload.onlineContentId !== undefined)
        fd.append('onlineContentId', payload.onlineContentId);
      if (options?.replaceMedia) fd.append('replaceMedia', '1');
      if (cover) fd.append('cover', cover);
      for (const f of files) {
        fd.append('files', f);
      }
      return postFormData<JdContentItem>(
        payload.id
          ? `/api/jd/${bizType}/items/${payload.id}`
          : `/api/jd/${bizType}/items`,
        fd,
        payload.id ? 'PUT' : 'POST',
      );
    }
    return unwrap(
      request<ApiRes<JdContentItem>>(
        payload.id
          ? `/api/jd/${bizType}/items/${payload.id}`
          : `/api/jd/${bizType}/items`,
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    );
  },
  auditJdItem: (
    bizType: JdBizType,
    id: number,
    status: 'approved' | 'rejected' | 'pending',
    note?: string,
    qualityGrade?: JdQualityGrade,
    extra?: {
      reasons?: string[];
      customNote?: string;
      assetDispositions?: JdAuditAssetDisposition[];
    },
  ) =>
    unwrap(
      request<ApiRes<JdContentItem>>(`/api/jd/${bizType}/items/${id}/audit`, {
        method: 'PATCH',
        data: {
          status,
          note: note || '',
          qualityGrade: qualityGrade || '',
          ...(extra?.reasons?.length ? { reasons: extra.reasons } : {}),
          ...(extra?.customNote !== undefined
            ? { customNote: extra.customNote }
            : {}),
          ...(extra?.assetDispositions?.length
            ? { assetDispositions: extra.assetDispositions }
            : {}),
        },
      }),
    ),
  batchAuditJdItems: (
    bizType: JdBizType,
    ids: number[],
    status: 'approved' | 'rejected',
    note?: string,
    qualityGrade?: JdQualityGrade,
  ) =>
    unwrap(
      request<ApiRes<{ updated: number }>>(`/api/jd/${bizType}/audit-batch`, {
        method: 'POST',
        data: { ids, status, note: note || '', qualityGrade: qualityGrade || '' },
      }),
    ),
  setJdItemOnline: (
    bizType: JdBizType,
    id: number,
    publishedOnline: boolean,
    onlineContentId?: string,
  ) =>
    unwrap(
      request<ApiRes<JdContentItem>>(`/api/jd/${bizType}/items/${id}/online`, {
        method: 'PATCH',
        data: { publishedOnline, onlineContentId: onlineContentId || '' },
      }),
    ),
  updateJdItemMedia: (
    bizType: JdBizType,
    id: number,
    mediaFiles: JdMediaFile[],
    coverUrl?: string,
    extra?: {
      deletedPanelIndex?: number;
      poseUid?: string;
      poseDisposition?: string;
      adjustNote?: string;
    },
  ) =>
    unwrap(
      request<ApiRes<JdContentItem>>(`/api/jd/${bizType}/items/${id}/media`, {
        method: 'PATCH',
        data: {
          mediaFiles,
          coverUrl: coverUrl || '',
          ...(extra?.deletedPanelIndex
            ? { deletedPanelIndex: extra.deletedPanelIndex }
            : {}),
          ...(extra?.poseUid ? { poseUid: extra.poseUid } : {}),
          ...(extra?.poseDisposition
            ? { poseDisposition: extra.poseDisposition }
            : {}),
          ...(extra?.adjustNote ? { adjustNote: extra.adjustNote } : {}),
        },
      }),
    ),
  getJdItemRecipeAssets: (id: number) =>
    unwrap(
      request<ApiRes<JdItemRecipeAssetsResponse>>(
        `/api/jd/graphic/items/${id}/recipe-assets`,
      ),
    ),
  getJdAuditStats: () =>
    unwrap(
      request<ApiRes<JdAuditQualityStats>>('/api/jd/graphic/audit-stats'),
    ),
  listJdAuditFeedback: (params?: {
    actionType?: string;
    onlyDeleted?: boolean;
    skuId?: string;
    keyword?: string;
    limit?: number;
  }) => {
    const qs = new URLSearchParams();
    if (params?.actionType) qs.set('actionType', params.actionType);
    if (params?.onlyDeleted) qs.set('onlyDeleted', '1');
    if (params?.skuId) qs.set('skuId', params.skuId);
    if (params?.keyword) qs.set('keyword', params.keyword);
    if (params?.limit) qs.set('limit', String(params.limit));
    const qStr = qs.toString();
    return unwrap(
      request<ApiRes<{ items: JdAuditFeedback[]; total: number }>>(
        `/api/jd/graphic/audit-feedback${qStr ? `?${qStr}` : ''}`,
      ),
    );
  },
  deleteJdItem: (bizType: JdBizType, id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/jd/${bizType}/items/${id}`, {
        method: 'DELETE',
      }),
    ),
  importJdWorkbook: (bizType: JdBizType, file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<{ imported: number; skipped: number }>(
      `/api/jd/${bizType}/import.xlsx`,
      fd,
    );
  },

  // 2B-1. 京东图文 SKU 采集池、画廊聚合与 AI 接口
  listJdSkus: (params?: {
    orgId?: number;
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    nodeKey?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    skillCluster?: string;
    collectStatus?: string;
    progress?: string;
    maxCount?: number;
    keyword?: string;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<JdSkuPoolListResponse>>('/api/jd/graphic/skus', {
        params,
      }),
    ),
  getJdSkuDetail: (
    idOrSku: number | string,
    opts?: { orgId?: number; assignDate?: string; nodeKey?: string },
  ) =>
    unwrap(
      request<ApiRes<JdSkuPoolDetailResponse>>(
        `/api/jd/graphic/skus/${encodeURIComponent(String(idOrSku))}`,
        {
          params:
            opts && (opts.orgId || opts.assignDate || opts.nodeKey)
              ? opts
              : undefined,
        },
      ),
    ),
  saveJdSku: (payload: Partial<JdSkuPoolItem>) =>
    unwrap(
      request<ApiRes<JdSkuPoolItem>>(
        payload.id
          ? `/api/jd/graphic/skus/${payload.id}`
          : '/api/jd/graphic/skus',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteJdSku: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/jd/graphic/skus/${id}`, {
        method: 'DELETE',
      }),
    ),
  previewJdSkusFile: (file: File, assignDate?: string) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('dryRun', '1');
    if (assignDate) fd.append('assignDate', assignDate);
    return postFormData<JdSkuImportPreviewResponse>(
      '/api/jd/graphic/skus/import?dryRun=1',
      fd,
    );
  },
  previewJdSkusText: (rawText: string, assignDate?: string) =>
    unwrap(
      request<ApiRes<JdSkuImportPreviewResponse>>(
        '/api/jd/graphic/skus/import?dryRun=1',
        {
          method: 'POST',
          data: { rawText, assignDate, dryRun: true },
        },
      ),
    ),
  importJdSkusFile: (file: File, assignDate?: string) => {
    const fd = new FormData();
    fd.append('file', file);
    if (assignDate) fd.append('assignDate', assignDate);
    return postFormData<JdSkuImportCommitResponse>(
      '/api/jd/graphic/skus/import',
      fd,
    );
  },
  importJdSkusText: (rawText: string, assignDate?: string) =>
    unwrap(
      request<ApiRes<JdSkuImportCommitResponse>>(
        '/api/jd/graphic/skus/import',
        {
          method: 'POST',
          data: { rawText, assignDate },
        },
      ),
    ),
  collectJdSku: (id: number, forceRefresh = false) =>
    unwrap(
      request<ApiRes<JdSkuPoolItem>>(`/api/jd/graphic/skus/${id}/collect`, {
        method: 'POST',
        headers: readBrowserWanbangHeaders(),
        data: { forceRefresh },
      }),
    ),
  uploadJdSkuRefImages: (id: number, files: File[]) => {
    const fd = new FormData();
    for (const f of files) {
      fd.append('files', f);
    }
    return postFormData<{
      uploaded: string[];
      detail: JdSkuPoolDetailResponse;
    }>(`/api/jd/graphic/skus/${id}/reference-images`, fd);
  },
  getJdCollectJob: () =>
    unwrap(request<ApiRes<JdCollectJobStatus>>('/api/jd/graphic/skus/collect-job')),
  filterJdSkuImages: (
    id: number,
    payload?: { mode?: 'ai' | 'rule'; model?: string },
  ) =>
    unwrap(
      request<
        ApiRes<{
          item?: JdSkuPoolItem;
          detail?: JdSkuPoolDetailResponse;
          keptCount: number;
          rejectedCount: number;
          status?: string;
          salvaged?: boolean;
          model?: string;
          durationMs?: number;
        }>
      >(`/api/jd/graphic/skus/${id}/filter-images`, {
        method: 'POST',
        data: payload || { mode: 'ai' },
      }),
    ),
  updateJdSkuImageFilter: (
    id: number,
    payload: { entries?: JdFilteredImageEntry[]; reset?: boolean },
  ) =>
    unwrap(
      request<ApiRes<JdSkuPoolDetailResponse>>(
        `/api/jd/graphic/skus/${id}/image-filter`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
  getJdFilterJob: () =>
    unwrap(
      request<ApiRes<JdFilterJobStatus>>('/api/jd/graphic/skus/filter-job'),
    ),
  getJdAiStatus: () =>
    unwrap(request<ApiRes<JdAiStatusInfo>>('/api/jd/graphic/ai-status')),
  generateJdSkuMultiview: (
    id: number,
    payload?: {
      labelMode?: 'none' | 'zh';
      keepWearer?: boolean;
      reuseIfReady?: boolean;
      forceRegeneratePrompt?: boolean;
    },
  ) =>
    unwrap(
      request<
        ApiRes<{
          multiview: JdSkuMultiview;
          detail?: JdSkuPoolDetailResponse;
        }>
      >(`/api/jd/graphic/skus/${id}/multiview`, {
        method: 'POST',
        data: payload || { labelMode: 'none', keepWearer: false },
      }),
    ),
  acceptJdSkuMultiview: (id: number) =>
    unwrap(
      request<
        ApiRes<{
          multiview: JdSkuMultiview;
          detail?: JdSkuPoolDetailResponse;
        }>
      >(`/api/jd/graphic/skus/${id}/multiview/accept`, {
        method: 'POST',
      }),
    ),
  getJdMultiviewPlan: (params?: {
    categoryLevel?: 'cat_l2' | 'cat_l3' | 'all' | string;
    perCategoryLimit?: number;
    onlyFiltered?: boolean;
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    nodeKey?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    skillCluster?: string;
    keyword?: string;
  }) =>
    unwrap(
      request<ApiRes<JdMultiviewPlan>>('/api/jd/graphic/skus/multiview-plan', {
        params,
      }),
    ),
  getJdMultiviewJob: () =>
    unwrap(
      request<ApiRes<JdMultiviewJobStatus>>(
        '/api/jd/graphic/skus/multiview-job',
      ),
    ),
  startJdMultiviewJob: (payload: {
    ids?: number[];
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    nodeKey?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    skillCluster?: string;
    keyword?: string;
    categoryLevel?: 'cat_l2' | 'cat_l3' | 'all' | string;
    perCategoryLimit?: number;
    onlyFiltered?: boolean;
    labelMode?: 'none' | 'zh';
    keepWearer?: boolean;
    concurrency?: number;
  }) =>
    unwrap(
      request<ApiRes<JdMultiviewJobStatus>>(
        '/api/jd/graphic/skus/multiview-job',
        {
          method: 'POST',
          data: payload,
        },
      ),
    ),
  stopJdMultiviewJob: () =>
    unwrap(
      request<ApiRes<JdMultiviewJobStatus>>(
        '/api/jd/graphic/skus/multiview-job/stop',
        { method: 'POST' },
      ),
    ),
  generateJdAutoPost: (
    id: number,
    payload?: {
      slotIndex?: number;
      autoBuildMultiview?: boolean;
      copySkillId?: number;
      aspectRatio?: string;
      useVisualAssets?: boolean;
      promptSkillId?: number;
      mode?: 'single' | 'grid' | string;
      envMode?: 'multi_angle' | 'single' | string;
      imageModel?: string;
      strictSelfHost?: boolean;
      forceRegenerate?: boolean;
    },
  ) =>
    unwrap(
      request<ApiRes<JdAutoPostResponse>>(
        `/api/jd/graphic/skus/${id}/generate-post`,
        {
          method: 'POST',
          data: {
            autoBuildMultiview: true,
            aspectRatio: '3:4',
            mode: 'grid',
            envMode: 'multi_angle',
            ...payload,
          },
        },
      ),
    ),
  previewJdSkuPrompt: (
    id: number,
    payload?: {
      slotIndex?: number;
      useVisualAssets?: boolean;
      promptSkillId?: number;
      mode?: 'single' | 'grid' | string;
      envMode?: 'multi_angle' | 'single' | string;
      imageModel?: string;
      strictSelfHost?: boolean;
      forceRegenerate?: boolean;
    },
  ) =>
    unwrap(
      request<ApiRes<JdPreviewPromptResponse>>(
        `/api/jd/graphic/skus/${id}/preview-prompt`,
        {
          method: 'POST',
          data: {
            slotIndex: 1,
            useVisualAssets: true,
            mode: 'grid',
            envMode: 'multi_angle',
            ...payload,
          },
        },
      ),
    ),
  getJdContentRecipe: (contentId: number) =>
    unwrap(
      request<ApiRes<JdContentRecipeResponse>>(
        `/api/jd/graphic/contents/${contentId}/recipe`,
      ),
    ),
  listJdVisualAssets: (params?: {
    kind?: string;
    catL3?: string;
    slot?: string;
    shotScale?: string;
    bodyZone?: string;
    gender?: string;
    ageGroup?: string;
    envVariant?: string;
    sceneType?: string;
    colorBucket?: string;
    lightingTag?: string;
    focalLength?: string;
    hasBackPose?: string | boolean;
    productMode?: string;
    enabled?: string | boolean;
    posePool?: string;
    poseCategory?: string;
    sceneUsage?: string;
    carrierType?: string;
    spaceEnv?: string;
    seasonTag?: string;
    assetStatus?: string;
    usageFilter?: string;
    sortBy?: string;
    keyword?: string;
    page?: number;
    pageSize?: number;
  }) =>
    unwrap(
      request<ApiRes<JdVisualAssetListResponse>>(
        '/api/jd/graphic/visual-assets',
        { params },
      ),
    ),
  updateJdVisualAssetTags: (id: number, patch: JdVisualAssetTagPatch) =>
    unwrap(
      request<ApiRes<JdVisualAssetToggleResponse>>(
        `/api/jd/graphic/visual-assets/${id}/tags`,
        {
          method: 'PATCH',
          data: patch,
        },
      ),
    ),
  updateJdVisualSceneGroupTags: (
    groupId: string,
    patch: JdVisualAssetTagPatch,
  ) =>
    unwrap(
      request<
        ApiRes<{
          sceneGroupId: string;
          updated: number;
          stats: JdVisualAssetToggleResponse['stats'];
        }>
      >(
        `/api/jd/graphic/visual-assets/scene-groups/${encodeURIComponent(groupId)}/tags`,
        {
          method: 'PATCH',
          data: patch,
        },
      ),
    ),
  importJdVisualAssetsZip: (file: File, options?: { replaceAll?: boolean }) => {
    const fd = new FormData();
    fd.append('file', file);
    if (options?.replaceAll) fd.append('replaceAll', '1');
    return postFormData<JdVisualAssetImportResponse>(
      '/api/jd/graphic/visual-assets/import-bundle',
      fd,
    );
  },
  importJdVisualAssetsLocalDir: (
    localDir: string,
    options?: { replaceAll?: boolean },
  ) =>
    unwrap(
      request<ApiRes<JdVisualAssetImportResponse>>(
        '/api/jd/graphic/visual-assets/import-bundle',
        {
          method: 'POST',
          data: { localDir, ...(options?.replaceAll ? { replaceAll: true } : {}) },
        },
      ),
    ),
  importJdSceneRecipes: (payload: {
    sourceBatch?: string;
    recipes: Record<string, unknown>[];
    skipTombstones?: boolean;
  }) =>
    unwrap(
      request<
        ApiRes<{
          sourceBatch: string;
          received: number;
          imported: number;
          updated: number;
          invalid: number;
          skipped: number;
          stats: JdVisualAssetToggleResponse['stats'];
        }>
      >('/api/jd/graphic/visual-assets/scene-recipes/import', {
        method: 'POST',
        data: payload,
      }),
    ),
  importJdSceneRecipeMedia: (formData: FormData) =>
    unwrap(
      request<
        ApiRes<{
          assetUid: string;
          skipped: boolean;
          fileUrl: string;
          emptyPanelUrls?: string[];
        }>
      >('/api/jd/graphic/visual-assets/scene-recipes/import-media', {
        method: 'POST',
        data: formData,
        requestType: 'form',
      }),
    ),
  importJdVisualPersona: (formData: FormData) =>
    unwrap(
      request<
        ApiRes<{
          assetUid: string;
          skipped: boolean;
          item?: JdVisualAssetItem;
        }>
      >('/api/jd/graphic/visual-assets/personas/import', {
        method: 'POST',
        data: formData,
        requestType: 'form',
      }),
    ),
  generateJdVisualPersona: (payload: {
    title?: string;
    gender: '男' | '女';
    ageGroup?: string;
    seasonTags?: string[];
    styleClusters?: string[];
    baseOutfitCn?: string;
    appearanceAnchorCn?: string;
    imageModel?: string;
  }) =>
    unwrap(
      request<
        ApiRes<{
          assetUid: string;
          taskId: string;
          item?: JdVisualAssetItem;
        }>
      >('/api/jd/graphic/visual-assets/personas/generate', {
        method: 'POST',
        data: payload,
        timeout: 360000,
      }),
    ),
  setJdVisualAssetEnabled: (id: number, enabled: boolean) =>
    unwrap(
      request<ApiRes<JdVisualAssetToggleResponse>>(
        `/api/jd/graphic/visual-assets/${id}/enabled`,
        {
          method: 'PATCH',
          data: { enabled },
        },
      ),
    ),
  deleteJdVisualAsset: (id: number) =>
    unwrap(
      request<ApiRes<JdVisualAssetDeleteResponse>>(
        `/api/jd/graphic/visual-assets/${id}`,
        {
          method: 'DELETE',
        },
      ),
    ),
  setJdVisualSceneGroupEnabled: (groupId: string, enabled: boolean) =>
    unwrap(
      request<ApiRes<JdVisualSceneGroupToggleResponse>>(
        `/api/jd/graphic/visual-assets/scene-groups/${encodeURIComponent(groupId)}/enabled`,
        {
          method: 'PATCH',
          data: { enabled },
        },
      ),
    ),
  deleteJdVisualSceneGroup: (groupId: string) =>
    unwrap(
      request<ApiRes<JdVisualSceneGroupDeleteResponse>>(
        `/api/jd/graphic/visual-assets/scene-groups/${encodeURIComponent(groupId)}`,
        {
          method: 'DELETE',
        },
      ),
    ),
  purgeAllJdVisualAssets: () =>
    unwrap(
      request<ApiRes<JdVisualAssetPurgeResponse>>(
        '/api/jd/graphic/visual-assets',
        {
          method: 'DELETE',
        },
      ),
    ),

  // 2C. 京东视频种草全自动产线（独立视频 SKU 池 · 与图文池物理隔离 · MAGI-2 15s + 14人音色池 + 5秒重压）
  listJdVideoSkus: (params?: {
    orgId?: number;
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    nodeKey?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    skillCluster?: string;
    collectStatus?: string;
    progress?: string;
    maxCount?: number;
    onlyMultiviewReady?: boolean;
    keyword?: string;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<JdVideoSkuListResponse>>('/api/jd/video/skus', {
        params,
      }),
    ),
  getJdVideoSkuDetail: (
    idOrSku: number | string,
    opts?: { orgId?: number; assignDate?: string; nodeKey?: string },
  ) =>
    unwrap(
      request<ApiRes<JdSkuPoolDetailResponse>>(
        `/api/jd/video/skus/${encodeURIComponent(String(idOrSku))}`,
        {
          params:
            opts && (opts.orgId || opts.assignDate || opts.nodeKey)
              ? opts
              : undefined,
        },
      ),
    ),
  getJdVideoSkuTemplateUrl: () =>
    buildAuthedDownloadUrl('/api/jd/video/skus/template.xlsx'),
  saveJdVideoSku: (payload: Partial<JdSkuPoolItem>) =>
    unwrap(
      request<ApiRes<JdSkuPoolItem>>(
        payload.id
          ? `/api/jd/video/skus/${payload.id}`
          : '/api/jd/video/skus',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteJdVideoSku: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/jd/video/skus/${id}`, {
        method: 'DELETE',
      }),
    ),
  previewJdVideoSkusFile: (file: File, assignDate?: string) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('dryRun', '1');
    if (assignDate) fd.append('assignDate', assignDate);
    return postFormData<JdSkuImportPreviewResponse>(
      '/api/jd/video/skus/import?dryRun=1',
      fd,
    );
  },
  previewJdVideoSkusText: (rawText: string, assignDate?: string) =>
    unwrap(
      request<ApiRes<JdSkuImportPreviewResponse>>(
        '/api/jd/video/skus/import?dryRun=1',
        {
          method: 'POST',
          data: { rawText, assignDate, dryRun: true },
        },
      ),
    ),
  importJdVideoSkusFile: (file: File, assignDate?: string) => {
    const fd = new FormData();
    fd.append('file', file);
    if (assignDate) fd.append('assignDate', assignDate);
    return postFormData<JdSkuImportCommitResponse>(
      '/api/jd/video/skus/import',
      fd,
    );
  },
  importJdVideoSkusText: (rawText: string, assignDate?: string) =>
    unwrap(
      request<ApiRes<JdSkuImportCommitResponse>>(
        '/api/jd/video/skus/import',
        {
          method: 'POST',
          data: { rawText, assignDate },
        },
      ),
    ),
  collectJdVideoSku: (id: number, forceRefresh = false) =>
    unwrap(
      request<ApiRes<JdSkuPoolItem>>(`/api/jd/video/skus/${id}/collect`, {
        method: 'POST',
        headers: readBrowserWanbangHeaders(),
        data: { forceRefresh },
      }),
    ),
  collectJdVideoSkusBatch: (ids: number[], forceRefresh = false) =>
    unwrap(
      request<
        ApiRes<{
          succeeded: number;
          failed: number;
          failures: Array<{ id: number; skuId: string; error: string }>;
        }>
      >('/api/jd/video/skus/collect-batch', {
        method: 'POST',
        headers: readBrowserWanbangHeaders(),
        data: { ids, forceRefresh },
      }),
    ),
  getJdVideoCollectJob: () =>
    unwrap(
      request<ApiRes<JdCollectJobStatus>>('/api/jd/video/skus/collect-job'),
    ),
  startJdVideoCollectJob: (payload?: {
    ids?: number[];
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    keyword?: string;
    onlyPending?: boolean;
    forceRefresh?: boolean;
    concurrency?: number;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<JdCollectJobStatus>>('/api/jd/video/skus/collect-job', {
        method: 'POST',
        headers: readBrowserWanbangHeaders(),
        data: payload || {},
      }),
    ),
  stopJdVideoCollectJob: () =>
    unwrap(
      request<ApiRes<JdCollectJobStatus>>(
        '/api/jd/video/skus/collect-job/stop',
        { method: 'POST' },
      ),
    ),
  getJdVideoFilterJob: () =>
    unwrap(
      request<ApiRes<JdFilterJobStatus>>('/api/jd/video/skus/filter-job'),
    ),
  startJdVideoFilterJob: (payload?: {
    ids?: number[];
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    keyword?: string;
    mode?: 'ai' | 'rule';
    onlyUnfiltered?: boolean;
    concurrency?: number;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<JdFilterJobStatus>>('/api/jd/video/skus/filter-job', {
        method: 'POST',
        data: payload || {},
      }),
    ),
  stopJdVideoFilterJob: () =>
    unwrap(
      request<ApiRes<JdFilterJobStatus>>('/api/jd/video/skus/filter-job/stop', {
        method: 'POST',
      }),
    ),
  buildJdDeliverablesZipUrl: (
    bizType: 'graphic' | 'video',
    params?: {
      auditStatus?: string;
      online?: string;
      channel?: string;
      keyword?: string;
      orgId?: number;
      ids?: number[];
    },
  ) => {
    const qs = new URLSearchParams();
    if (params?.auditStatus) qs.set('auditStatus', params.auditStatus);
    if (params?.online) qs.set('online', params.online);
    if (params?.channel) qs.set('channel', params.channel);
    if (params?.keyword) qs.set('keyword', params.keyword);
    if (params?.orgId) qs.set('orgId', String(params.orgId));
    if (params?.ids?.length) qs.set('ids', params.ids.join(','));
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    return buildAuthedDownloadUrl(
      `/api/jd/${bizType}/export-selected.zip${suffix}`,
    );
  },
  manualCollectJdVideoSku: (
    id: number,
    payload: {
      collectedTitle?: string;
      brand?: string;
      shopName?: string;
      price?: number;
      productUrl?: string;
      mainImages?: string[];
      rawSpecText?: string;
      props?: Record<string, string>;
    },
  ) =>
    unwrap(
      request<ApiRes<JdSkuPoolDetailResponse>>(
        `/api/jd/video/skus/${id}/manual-collect`,
        {
          method: 'POST',
          data: payload,
        },
      ),
    ),
  uploadJdVideoSkuRefImages: (id: number, files: File[]) => {
    const fd = new FormData();
    for (const f of files) {
      fd.append('files', f);
    }
    return postFormData<{
      uploaded: string[];
      detail: JdSkuPoolDetailResponse;
    }>(`/api/jd/video/skus/${id}/reference-images`, fd);
  },
  filterJdVideoSkuImages: (
    id: number,
    payload?: { mode?: 'ai' | 'rule'; model?: string },
  ) =>
    unwrap(
      request<
        ApiRes<{
          item?: JdSkuPoolItem;
          detail?: JdSkuPoolDetailResponse;
          imageFilter: JdSkuPoolItem['imageFilter'];
          keptCount: number;
          rejectedCount: number;
        }>
      >(`/api/jd/video/skus/${id}/filter-images`, {
        method: 'POST',
        data: payload || { mode: 'ai' },
      }),
    ),
  updateJdVideoSkuImageFilter: (
    id: number,
    payload: {
      reset?: boolean;
      entries?: JdFilteredImageEntry[];
    },
  ) =>
    unwrap(
      request<ApiRes<JdSkuPoolDetailResponse>>(
        `/api/jd/video/skus/${id}/image-filter`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
  generateJdVideoSkuMultiview: (
    id: number,
    payload?: { labelMode?: 'none' | 'clean' | 'minimal' },
  ) =>
    unwrap(
      request<
        ApiRes<{ multiview: JdSkuMultiview; detail?: JdSkuPoolDetailResponse }>
      >(`/api/jd/video/skus/${id}/multiview`, {
        method: 'POST',
        data: payload || { labelMode: 'none' },
      }),
    ),
  acceptJdVideoSkuMultiview: (id: number) =>
    unwrap(
      request<
        ApiRes<{ multiview: JdSkuMultiview; detail?: JdSkuPoolDetailResponse }>
      >(`/api/jd/video/skus/${id}/multiview/accept`, {
        method: 'POST',
      }),
    ),
  getJdVideoMultiviewJob: () =>
    unwrap(
      request<ApiRes<JdMultiviewJobStatus>>('/api/jd/video/skus/multiview-job'),
    ),
  startJdVideoMultiviewJob: (payload?: {
    ids?: number[];
    assignDate?: string;
    startDate?: string;
    endDate?: string;
    nodeKey?: string;
    catL1?: string;
    catL2?: string;
    catL3?: string;
    keyword?: string;
    categoryLevel?: 'cat_l2' | 'cat_l3' | 'all';
    perCategoryLimit?: number;
    onlyFiltered?: boolean;
    labelMode?: 'none' | 'zh';
    concurrency?: number;
  }) =>
    unwrap(
      request<ApiRes<JdMultiviewJobStatus>>(
        '/api/jd/video/skus/multiview-job',
        {
          method: 'POST',
          data: payload || {},
        },
      ),
    ),
  stopJdVideoMultiviewJob: () =>
    unwrap(
      request<ApiRes<JdMultiviewJobStatus>>(
        '/api/jd/video/skus/multiview-job/stop',
        { method: 'POST' },
      ),
    ),
  getJdVideoVoicePool: () =>
    unwrap(
      request<ApiRes<JdVideoVoicePoolResponse>>('/api/jd/video/voice-pool'),
    ),
  previewJdVideoVoice: (payload: {
    voicePoolId: string;
    text?: string;
    preferredEngine?: string;
  }) =>
    unwrap(
      request<
        ApiRes<{
          voicePoolId: string;
          voiceName: string;
          engineUsed: string;
          modelUsed: string;
          providerVoiceId: string;
          durationMs: number;
          audioDataUrl: string;
        }>
      >('/api/jd/video/voice-pool/preview', {
        method: 'POST',
        data: payload,
      }),
    ),
  generateJdSkuVideo: (
    skuPoolId: number,
    payload?: {
      slotIndex?: number;
      audioMode?: 'voiceover' | 'ambient_bgm';
      voicePoolId?: string;
      autoMultiview?: boolean;
      imageModel?: string;
      copywritingModel?: string;
      resumeJobId?: number;
    },
  ) =>
    unwrap(
      request<ApiRes<JdVideoJobItem>>(
        `/api/jd/video/skus/${skuPoolId}/generate-video`,
        {
          method: 'POST',
          data: payload || {},
        },
      ),
    ),
  startJdVideoBatchJob: (payload: {
    skuPoolIds: number[];
    audioMode?: 'voiceover' | 'ambient_bgm';
    voicePoolId?: string;
    autoMultiview?: boolean;
    concurrency?: number;
  }) =>
    unwrap(
      request<ApiRes<JdVideoBatchJobStatus>>('/api/jd/video/batch-job', {
        method: 'POST',
        data: payload,
      }),
    ),
  getJdVideoBatchJob: () =>
    unwrap(
      request<ApiRes<JdVideoBatchJobStatus>>('/api/jd/video/batch-job'),
    ),
  stopJdVideoBatchJob: () =>
    unwrap(
      request<ApiRes<JdVideoBatchJobStatus>>('/api/jd/video/batch-job/stop', {
        method: 'POST',
      }),
    ),
  listJdVideoJobs: (params?: {
    skuPoolId?: number;
    status?: string;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<JdVideoJobItem[]>>('/api/jd/video/jobs', { params }),
    ),
  getJdVideoJob: (id: number) =>
    unwrap(request<ApiRes<JdVideoJobItem>>(`/api/jd/video/jobs/${id}`)),
  getJdVideoContentRecipe: (contentId: number) =>
    unwrap(
      request<
        ApiRes<{ recipe: JdVideoRecipeMeta; canQuickRemux: boolean }>
      >(`/api/jd/video/contents/${contentId}/recipe`),
    ),
  remuxJdVideoItem: (contentId: number, payload: JdVideoRemuxReq) =>
    unwrap(
      request<ApiRes<{ item: JdContentItem; recipe: JdVideoRecipeMeta }>>(
        `/api/jd/video/items/${contentId}/remux`,
        {
          method: 'POST',
          data: payload,
        },
      ),
    ),
  exportJdContentTableXlsx: (
    bizType: 'graphic' | 'video',
    params: {
      skuPoolIds?: number[];
      auditStatus?: string;
      online?: string;
      channel?: string;
      startDate?: string;
      endDate?: string;
      catL1?: string;
      catL2?: string;
      catL3?: string;
      maxCount?: number;
      keyword?: string;
    },
    filename: string,
  ) => downloadPostBlob(`/api/jd/${bizType}/export.xlsx`, params, filename),
  enqueueJdGraphicAutoProduce: (
    ids: number[],
    stage?: 'multiview' | 'post' | 'all',
  ) =>
    unwrap(
      request<
        ApiRes<{
          enqueued: number;
          alreadyRunning: number;
          skippedReady?: number;
          skippedNoMultiview?: number;
          total: number;
          stage?: string;
        }>
      >('/api/jd/graphic/skus/auto-produce', {
        method: 'POST',
        data: { ids, ...(stage ? { stage } : {}) },
      }),
    ),
  stopJdGraphicAutoProduce: () =>
    unwrap(
      request<ApiRes<{ drained: number }>>(
        '/api/jd/graphic/skus/auto-produce/stop',
        {
          method: 'POST',
        },
      ),
    ),
  enqueueJdVideoAutoProduce: (
    ids: number[],
    stage?: 'multiview' | 'post' | 'all',
  ) =>
    unwrap(
      request<
        ApiRes<{
          enqueued: number;
          alreadyRunning: number;
          skippedReady?: number;
          skippedNoMultiview?: number;
          total: number;
          stage?: string;
        }>
      >('/api/jd/video/skus/auto-produce', {
        method: 'POST',
        data: { ids, ...(stage ? { stage } : {}) },
      }),
    ),
  stopJdVideoAutoProduce: () =>
    unwrap(
      request<ApiRes<{ drained: number }>>(
        '/api/jd/video/skus/auto-produce/stop',
        {
          method: 'POST',
        },
      ),
    ),
};
