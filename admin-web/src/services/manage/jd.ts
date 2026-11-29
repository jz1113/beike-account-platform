import { request } from '@umijs/max';
import { type ApiRes, unwrap, postFormData } from './transport';
import type {
  JdBizType,
  JdContentItem,
  JdSummary,
} from './types';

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
  ) =>
    unwrap(
      request<ApiRes<JdContentItem>>(`/api/jd/${bizType}/items/${id}/audit`, {
        method: 'PATCH',
        data: { status, note: note || '' },
      }),
    ),
  batchAuditJdItems: (
    bizType: JdBizType,
    ids: number[],
    status: 'approved' | 'rejected',
    note?: string,
  ) =>
    unwrap(
      request<ApiRes<{ updated: number }>>(`/api/jd/${bizType}/audit-batch`, {
        method: 'POST',
        data: { ids, status, note: note || '' },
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
};
