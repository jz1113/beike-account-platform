import { request } from '@umijs/max';
import {
  type ApiRes,
  buildAuthedDownloadUrl,
  postFormData,
  unwrap,
} from './transport';
import type {
  JdAiStatusInfo,
  JdAutoPostResponse,
  JdBizType,
  JdCollectJobStatus,
  JdContentItem,
  JdContentRecipeResponse,
  JdFilteredImageEntry,
  JdFilterJobStatus,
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
  JdVisualAssetDeleteResponse,
  JdVisualAssetImportResponse,
  JdVisualAssetListResponse,
  JdVisualAssetPurgeResponse,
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
}

export function buildJdImageUrl(
  rawUrl?: string,
  options?: BuildJdImageUrlOptions,
): string {
  const url = (rawUrl || '').trim();
  if (!url) return '';
  if (url.startsWith('blob:') || url.startsWith('data:')) return url;
  if (url.startsWith('/api/')) return buildAuthedDownloadUrl(url);
  if (
    url.startsWith('//') ||
    url.startsWith('http://') ||
    url.startsWith('https://')
  ) {
    const normalized = url.startsWith('//') ? `https:${url}` : url;
    if (typeof window !== 'undefined') {
      try {
        const parsed = new URL(normalized, window.location.href);
        if (
          parsed.origin === window.location.origin &&
          parsed.pathname.startsWith('/api/')
        ) {
          return normalized;
        }
      } catch {
        // 忽略 URL 解析异常，继续走代理拼装
      }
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
  ) =>
    unwrap(
      request<ApiRes<JdContentItem>>(`/api/jd/${bizType}/items/${id}/audit`, {
        method: 'PATCH',
        data: { status, note: note || '', qualityGrade: qualityGrade || '' },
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
  ) =>
    unwrap(
      request<ApiRes<JdContentItem>>(`/api/jd/${bizType}/items/${id}/media`, {
        method: 'PATCH',
        data: { mediaFiles, coverUrl: coverUrl || '' },
      }),
    ),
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
            mode: 'single',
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
            mode: 'single',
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
    keyword?: string;
  }) =>
    unwrap(
      request<ApiRes<JdVisualAssetListResponse>>(
        '/api/jd/graphic/visual-assets',
        { params },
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
};
