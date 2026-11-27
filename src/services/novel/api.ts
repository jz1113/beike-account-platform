import { request } from '@umijs/max';
import { getAuthToken } from '@/requestErrorConfig';
import type {
  AdminOperationLogPage,
  AdminSuppliersOverview,
  AdminSystemStatus,
  BizDashboardAnalytics,
  BizOperationLog,
  BizRuleConfig,
  BookItem,
  CenterMaterial,
  CenterSkill,
  ChapterItem,
  CustomerRatingEdit,
  QuarkDashboardAnalytics,
  QuarkHistoryRecord,
  QuarkReviewFilterOptions,
  DashboardStats,
  DistributionBatch,
  DistributionRow,
  DistributionSummary,
  GovernanceBizLine,
  ImportTemplateColumn,
  ImportTemplateInfo,
  JdBizType,
  JdContentItem,
  JdSummary,
  PullLogItem,
  QuarkAccount,
  QuarkAccountSummary,
  QuarkAdmissionSettings,
  QuarkAuthEvent,
  QuarkAuthItem,
  QuarkAuthLibraryItem,
  QuarkBatchItem,
  QuarkExportBatch,
  QuarkGroup,
  QuarkHighValueEvent,
  QuarkHighValueItem,
  QuarkImportBatch,
  QuarkOrg,
  QuarkReviewLog,
  QuarkSourceRow,
  QuarkSummary,
  SystemConfig,
  TechApiKey,
  UserProfile,
  VolumeItem,
} from './types';

interface ApiRes<T> {
  success: boolean;
  code: number;
  msg: string;
  data: T;
}

async function unwrap<T>(promise: Promise<ApiRes<T>>): Promise<T> {
  const res = await promise;
  return res.data;
}

async function postFormData<T>(path: string, fd: FormData, method = 'POST'): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: { Authorization: `Bearer ${getAuthToken()}` },
    body: fd,
  });
  const json = (await res.json()) as ApiRes<T>;
  if (!res.ok || !json.success) {
    throw new Error(json.msg || '操作失败');
  }
  return json.data;
}

export async function downloadPostBlob(
  path: string,
  body: FormData | Record<string, unknown>,
  filename: string,
) {
  const isFd = body instanceof FormData;
  const res = await fetch(path, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${getAuthToken()}`,
      ...(isFd ? {} : { 'Content-Type': 'application/json' }),
    },
    body: isFd ? body : JSON.stringify(body),
  });
  if (!res.ok) {
    const json = await res.json().catch(() => null);
    throw new Error(json?.msg || '导出文件失败');
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export const downloadPostWithAuth = downloadPostBlob;

export async function downloadWithAuth(path: string, filename: string) {
  const res = await fetch(path, {
    method: 'GET',
    headers: { Authorization: `Bearer ${getAuthToken()}` },
  });
  if (!res.ok) {
    const json = await res.json().catch(() => null);
    throw new Error(json?.msg || '下载文件失败');
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function buildAuthedDownloadUrl(path: string): string {
  const token = getAuthToken();
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}token=${encodeURIComponent(token)}`;
}

export const novelApi = {
  // 个人中心
  getMe: () => unwrap(request<ApiRes<UserProfile>>('/api/auth/me')),
  updateProfile: (payload: Partial<UserProfile>) =>
    unwrap(
      request<ApiRes<UserProfile>>('/api/auth/profile', {
        method: 'PUT',
        data: payload,
      }),
    ),
  changePassword: (oldPassword: string, newPassword: string) =>
    unwrap(
      request<ApiRes<null>>('/api/auth/password', {
        method: 'PUT',
        data: { oldPassword, newPassword },
      }),
    ),

  // 系统管理：部门与账号管理
  listUsers: () => unwrap(request<ApiRes<UserProfile[]>>('/api/users')),
  createUser: (payload: Partial<UserProfile> & { password: string }) =>
    unwrap(
      request<ApiRes<UserProfile>>('/api/users', {
        method: 'POST',
        data: payload,
      }),
    ),
  updateUser: (id: number, payload: Partial<UserProfile>) =>
    unwrap(
      request<ApiRes<UserProfile>>(`/api/users/${id}`, {
        method: 'PUT',
        data: payload,
      }),
    ),
  resetUserPassword: (id: number, newPassword: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/users/${id}/reset-password`, {
        method: 'PUT',
        data: { newPassword },
      }),
    ),
  deleteUser: (id: number) =>
    unwrap(request<ApiRes<null>>(`/api/users/${id}`, { method: 'DELETE' })),
  getAdminSuppliersOverview: () =>
    unwrap(
      request<ApiRes<AdminSuppliersOverview>>('/api/admin/suppliers-overview'),
    ),
  getAdminSystemStatus: () =>
    unwrap(request<ApiRes<AdminSystemStatus>>('/api/admin/system-status')),
  listAdminOperationLogs: (params?: {
    dept?: string;
    bizLine?: string;
    category?: string;
    keyword?: string;
    page?: number;
    pageSize?: number;
  }) =>
    unwrap(
      request<ApiRes<AdminOperationLogPage>>('/api/admin/operation-logs', {
        params,
      }),
    ),

  // 工作台
  getDashboardStats: () =>
    unwrap(request<ApiRes<DashboardStats>>('/api/dashboard/stats')),

  // 1. 美团-小说业务
  listBooks: () => unwrap(request<ApiRes<BookItem[]>>('/api/books')),
  createBook: (book: BookItem) =>
    unwrap(
      request<ApiRes<BookItem>>('/api/books', { method: 'POST', data: book }),
    ),
  updateBook: (bookId: string, book: BookItem) =>
    unwrap(
      request<ApiRes<BookItem>>(`/api/books/${encodeURIComponent(bookId)}`, {
        method: 'PUT',
        data: book,
      }),
    ),
  setBookPublish: (bookId: string, published: boolean) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/books/${encodeURIComponent(bookId)}/publish`,
        { method: 'PATCH', data: { published } },
      ),
    ),
  auditBook: (bookId: string, status: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/books/${encodeURIComponent(bookId)}/audit`, {
        method: 'PATCH',
        data: { status },
      }),
    ),
  deleteBook: (bookId: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/books/${encodeURIComponent(bookId)}`, {
        method: 'DELETE',
      }),
    ),
  listVolumes: (bookId: string) =>
    unwrap(
      request<ApiRes<VolumeItem[]>>(
        `/api/books/${encodeURIComponent(bookId)}/volumes`,
      ),
    ),
  saveVolume: (bookId: string, volume: VolumeItem) =>
    unwrap(
      request<ApiRes<VolumeItem>>(
        `/api/books/${encodeURIComponent(bookId)}/volumes`,
        { method: 'POST', data: volume },
      ),
    ),
  deleteVolume: (bookId: string, volumeId: string) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/books/${encodeURIComponent(bookId)}/volumes/${encodeURIComponent(volumeId)}`,
        { method: 'DELETE' },
      ),
    ),
  listChapters: (bookId: string) =>
    unwrap(
      request<ApiRes<ChapterItem[]>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters`,
      ),
    ),
  saveChapter: (bookId: string, chapter: ChapterItem) =>
    unwrap(
      request<ApiRes<ChapterItem>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters`,
        { method: 'POST', data: chapter },
      ),
    ),
  batchImportChapters: (
    bookId: string,
    volumeId: string,
    chapters: Array<{ chapterName: string; content: string }>,
  ) =>
    unwrap(
      request<ApiRes<{ imported: number }>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters/batch`,
        { method: 'POST', data: { volumeId, chapters } },
      ),
    ),
  deleteChapter: (bookId: string, chapterId: string) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters/${encodeURIComponent(chapterId)}`,
        { method: 'DELETE' },
      ),
    ),

  // 2. 夸克-账号引入业务（全套完整接口）
  listQuarkOrgs: () => unwrap(request<ApiRes<QuarkOrg[]>>('/api/quark/orgs')),
  saveQuarkOrg: (payload: Partial<QuarkOrg>) =>
    unwrap(
      request<ApiRes<{ id: number }>>(
        payload.id ? `/api/quark/orgs/${payload.id}` : '/api/quark/orgs',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteQuarkOrg: (id: number) =>
    unwrap(request<ApiRes<null>>(`/api/quark/orgs/${id}`, { method: 'DELETE' })),

  listQuarkGroups: (orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkGroup[]>>('/api/quark/groups', {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  saveQuarkGroup: (payload: Partial<QuarkGroup>) =>
    unwrap(
      request<ApiRes<{ id: number }>>(
        payload.id ? `/api/quark/groups/${payload.id}` : '/api/quark/groups',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteQuarkGroup: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/groups/${id}`, { method: 'DELETE' }),
    ),

  listQuarkOrgUsers: (orgId?: number) =>
    unwrap(
      request<ApiRes<UserProfile[]>>('/api/quark/org-users', {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  saveQuarkOrgUser: (payload: Partial<UserProfile> & { password?: string }) =>
    unwrap(
      request<ApiRes<UserProfile>>(
        payload.id
          ? `/api/quark/org-users/${payload.id}`
          : '/api/quark/org-users',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  resetQuarkOrgUserPassword: (id: number, newPassword: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/org-users/${id}/reset-password`, {
        method: 'PUT',
        data: { newPassword },
      }),
    ),
  deleteQuarkOrgUser: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/org-users/${id}`, {
        method: 'DELETE',
      }),
    ),

  getQuarkSettings: () =>
    unwrap(request<ApiRes<QuarkAdmissionSettings>>('/api/quark/settings')),
  saveQuarkSettings: (payload: QuarkAdmissionSettings) =>
    unwrap(
      request<ApiRes<QuarkAdmissionSettings>>('/api/quark/settings', {
        method: 'PUT',
        data: payload,
      }),
    ),

  listImportTemplates: () =>
    unwrap(
      request<ApiRes<ImportTemplateInfo[]>>('/api/quark/import-templates'),
    ),
  inspectImportTemplate: (kind: string, file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<{ columns: ImportTemplateColumn[] }>(
      `/api/quark/import-templates/${kind}/inspect`,
      fd,
    );
  },
  publishImportTemplate: (
    kind: string,
    columns: ImportTemplateColumn[],
    file?: File | null,
  ) => {
    if (file) {
      const fd = new FormData();
      fd.append('columns', JSON.stringify(columns));
      fd.append('file', file);
      return postFormData<{ version: number }>(
        `/api/quark/import-templates/${kind}`,
        fd,
        'PUT',
      );
    }
    return unwrap(
      request<ApiRes<{ version: number }>>(
        `/api/quark/import-templates/${kind}`,
        { method: 'PUT', data: { columns } },
      ),
    );
  },
  resetImportTemplate: (kind: string) =>
    unwrap(
      request<ApiRes<{ version: number }>>(
        `/api/quark/import-templates/${kind}`,
        { method: 'PUT', data: { reset: true } },
      ),
    ),

  // 2.2 账号提报、历史库导入、查重、终审与导出
  uploadQuarkAccountsWorkbook: (params: {
    file: File;
    kind: 'SUPPLIER' | 'HISTORY';
    orgId?: number;
    groupId?: number;
  }) => {
    const fd = new FormData();
    fd.append('file', params.file);
    fd.append('kind', params.kind);
    if (params.orgId) fd.append('orgId', String(params.orgId));
    if (params.groupId) fd.append('groupId', String(params.groupId));
    return postFormData<QuarkImportBatch>('/api/quark/imports', fd);
  },
  submitSingleQuarkAccount: (payload: {
    orgId?: number;
    groupId?: number;
    submitDate?: string;
    nickname: string;
    accountId: string;
    homepage: string;
    followers?: string;
    works?: string;
    category?: string;
    reporter?: string;
  }) =>
    unwrap(
      request<ApiRes<QuarkImportBatch>>('/api/quark/imports/single', {
        method: 'POST',
        data: payload,
      }),
    ),
  listQuarkImports: (params?: { orgId?: number; kind?: string }) =>
    unwrap(
      request<ApiRes<QuarkImportBatch[]>>('/api/quark/imports', { params }),
    ),
  listQuarkImportRows: (batchId: number, outcome?: string) =>
    unwrap(
      request<ApiRes<QuarkSourceRow[]>>(`/api/quark/imports/${batchId}/rows`, {
        params: outcome ? { outcome } : undefined,
      }),
    ),

  getQuarkDashboardAnalytics: (orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkDashboardAnalytics>>(
        '/api/quark/dashboard-analytics',
        {
          params: orgId ? { orgId } : undefined,
        },
      ),
    ),
  getQuarkAccountSummary: (orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkAccountSummary>>('/api/quark/accounts/summary', {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  listQuarkAccounts: (params?: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<{ items: QuarkAccount[]; total: number }>>(
        '/api/quark/accounts',
        { params },
      ),
    ),
  listQuarkHistoryRecords: (params?: {
    platform?: string;
    keyword?: string;
    page?: number;
    pageSize?: number;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<{ items: QuarkHistoryRecord[]; total: number }>>(
        '/api/quark/history-records',
        { params },
      ),
    ),

  getQuarkReviewFilters: (orgId?: number, groupId?: number) =>
    unwrap(
      request<ApiRes<QuarkReviewFilterOptions>>('/api/quark/reviews/filters', {
        params: { orgId: orgId || 0, groupId: groupId || 0 },
      }),
    ),

  previewBatchReview: (filter: Record<string, unknown>) =>
    unwrap(
      request<
        ApiRes<{
          scopeTotal: number;
          batchCount: number;
          ids: number[];
          sample: QuarkAccount[];
        }>
      >('/api/quark/reviews/preview', { method: 'POST', data: filter }),
    ),
  executeBatchReview: (payload: {
    ids: number[];
    expectedCount: number;
    decision: 'APPROVED' | 'REJECTED';
    note?: string;
  }) =>
    unwrap(
      request<ApiRes<{ reviewed: number }>>('/api/quark/reviews/batch', {
        method: 'POST',
        data: payload,
      }),
    ),
  reviewSingleAccount: (
    id: number,
    payload: { decision: 'APPROVED' | 'REJECTED'; note?: string },
  ) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/accounts/${id}/review`, {
        method: 'POST',
        data: payload,
      }),
    ),
  revertReviewAccount: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/accounts/${id}/review-revert`, {
        method: 'POST',
      }),
    ),
  listQuarkReviewLogs: (params?: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<QuarkReviewLog[]>>('/api/quark/review-logs', { params }),
    ),
  listQuarkReviewLogsPaged: (params: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<{ items: QuarkReviewLog[]; total: number }>>(
        '/api/quark/review-logs',
        { params },
      ),
    ),

  createDeliveryExport: (payload: {
    autoConfirm: boolean;
    note?: string;
    requestKey: string;
  }) =>
    unwrap(
      request<ApiRes<QuarkExportBatch>>('/api/quark/exports', {
        method: 'POST',
        data: payload,
      }),
    ),
  listDeliveryExports: () =>
    unwrap(request<ApiRes<QuarkExportBatch[]>>('/api/quark/exports')),
  confirmDeliveryExport: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/exports/${id}/confirm`, {
        method: 'POST',
      }),
    ),

  // 2.3 客户评级分发与人工修正
  matchDistributionWorkbook: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<{
      filename: string;
      summary: DistributionSummary;
      rows: DistributionRow[];
    }>('/api/quark/distribution/match', fd);
  },
  confirmDistributionBatch: (payload: {
    filename: string;
    rows: DistributionRow[];
    overrideIds: number[];
  }) =>
    unwrap(
      request<ApiRes<DistributionBatch>>('/api/quark/distribution/confirm', {
        method: 'POST',
        data: payload,
      }),
    ),
  listDistributionBatches: () =>
    unwrap(
      request<ApiRes<DistributionBatch[]>>('/api/quark/distribution/batches'),
    ),
  saveCustomerRatingManual: (
    accountId: number,
    payload: {
      auditStatus: string;
      level: string;
      rejectReason: string;
      note: string;
      reason: string;
    },
  ) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/accounts/${accountId}/customer-rating`, {
        method: 'PUT',
        data: payload,
      }),
    ),
  listCustomerRatingHistory: (accountId: number) =>
    unwrap(
      request<ApiRes<CustomerRatingEdit[]>>(
        `/api/quark/accounts/${accountId}/customer-rating/history`,
      ),
    ),

  // 2.4 夸克授权、官方授权库与高价值账号池
  getQuarkSummary: (orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkSummary>>('/api/quark/summary', {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  listQuarkAuths: (params?: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<QuarkAuthItem[]>>('/api/quark/authorizations', { params }),
    ),
  listQuarkAuthsPaged: (params: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<{ items: QuarkAuthItem[]; total: number }>>(
        '/api/quark/authorizations',
        { params },
      ),
    ),
  createQuarkAuth: (payload: Partial<QuarkAuthItem>, screenshot?: File | null) => {
    if (screenshot) {
      const fd = new FormData();
      Object.entries(payload).forEach(([k, v]) => {
        if (v !== undefined && v !== null) fd.append(k, String(v));
      });
      fd.append('screenshot', screenshot);
      return postFormData<null>('/api/quark/authorizations', fd);
    }
    return unwrap(
      request<ApiRes<null>>('/api/quark/authorizations', {
        method: 'POST',
        data: payload,
      }),
    );
  },
  updateQuarkAuth: (id: number, payload: Partial<QuarkAuthItem>) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/authorizations/${id}`, {
        method: 'PUT',
        data: payload,
      }),
    ),
  auditQuarkAuth: (
    id: number,
    payload: { auditStatus: string; auditNote?: string; accountLevel?: string },
  ) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/authorizations/${id}/audit`, {
        method: 'PATCH',
        data: payload,
      }),
    ),
  listQuarkAuthEvents: (id: number) =>
    unwrap(
      request<ApiRes<QuarkAuthEvent[]>>(
        `/api/quark/authorizations/${id}/events`,
      ),
    ),
  deleteQuarkAuth: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/authorizations/${id}`, {
        method: 'DELETE',
      }),
    ),
  importQuarkSupplierFile: (
    file: File,
    orgId?: number,
    supplierName?: string,
    imagesZip?: File | null,
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    if (orgId) fd.append('orgId', String(orgId));
    if (supplierName) fd.append('supplierName', supplierName);
    if (imagesZip) fd.append('images', imagesZip);
    return postFormData<QuarkBatchItem>('/api/quark/import/supplier', fd);
  },
  importQuarkCustomerFile: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<QuarkBatchItem>('/api/quark/import/customer', fd);
  },
  calibrateQuarkHighValue: () =>
    unwrap(
      request<
        ApiRes<{ poolTotal: number; newlyMarked: number; alreadyMarked: number }>
      >('/api/quark/calibrate-high-value', { method: 'POST' }),
    ),
  calibrateQuarkAccountLevel: () =>
    unwrap(
      request<ApiRes<{ updated: number }>>(
        '/api/quark/calibrate-account-level',
        { method: 'POST' },
      ),
    ),
  listQuarkLibrary: (params?: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<QuarkAuthLibraryItem[]>>('/api/quark/library', { params }),
    ),
  listQuarkLibraryPaged: (params: Record<string, unknown>) =>
    unwrap(
      request<ApiRes<{ items: QuarkAuthLibraryItem[]; total: number }>>(
        '/api/quark/library',
        { params },
      ),
    ),

  listQuarkHighValue: () =>
    unwrap(request<ApiRes<QuarkHighValueItem[]>>('/api/quark/high-value')),
  importQuarkHighValue: (payload: {
    file?: File | null;
    batchText?: string;
    assignedOrgId?: number;
    assignedSupplier?: string;
    note?: string;
  }) => {
    if (payload.file) {
      const fd = new FormData();
      fd.append('file', payload.file);
      if (payload.assignedOrgId)
        fd.append('assignedOrgId', String(payload.assignedOrgId));
      if (payload.assignedSupplier)
        fd.append('assignedSupplier', payload.assignedSupplier);
      if (payload.note) fd.append('note', payload.note);
      return postFormData<{
        imported: number;
        created: number;
        updated: number;
        rejected: number;
      }>('/api/quark/high-value', fd);
    }
    return unwrap(
      request<
        ApiRes<{
          imported: number;
          created: number;
          updated: number;
          rejected: number;
        }>
      >('/api/quark/high-value', { method: 'POST', data: payload }),
    );
  },
  assignQuarkHighValue: (payload: {
    ids: number[];
    orgId?: number;
    supplierName?: string;
    note?: string;
  }) =>
    unwrap(
      request<ApiRes<null>>('/api/quark/high-value/assign', {
        method: 'POST',
        data: payload,
      }),
    ),
  listQuarkHighValueEvents: (id: number) =>
    unwrap(
      request<ApiRes<QuarkHighValueEvent[]>>(
        `/api/quark/high-value/${id}/events`,
      ),
    ),
  deleteQuarkHighValue: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/high-value/${id}`, {
        method: 'DELETE',
      }),
    ),
  listQuarkBatches: (kind?: string) =>
    unwrap(
      request<ApiRes<QuarkBatchItem[]>>('/api/quark/batches', {
        params: kind ? { kind } : undefined,
      }),
    ),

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

  // 2C. 通用子业务治理（美团小说 / 京东图文 / 京东视频：供应商、小组、账号、作业日志、规则与深度看板）
  listBizSuppliers: (bizLine: GovernanceBizLine) =>
    unwrap(request<ApiRes<QuarkOrg[]>>(`/api/biz/${bizLine}/suppliers`)),
  saveBizSupplier: (bizLine: GovernanceBizLine, payload: Partial<QuarkOrg>) =>
    unwrap(
      request<ApiRes<{ id: number }>>(
        payload.id
          ? `/api/biz/${bizLine}/suppliers/${payload.id}`
          : `/api/biz/${bizLine}/suppliers`,
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteBizSupplier: (bizLine: GovernanceBizLine, id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/biz/${bizLine}/suppliers/${id}`, {
        method: 'DELETE',
      }),
    ),
  listBizGroups: (bizLine: GovernanceBizLine, orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkGroup[]>>(`/api/biz/${bizLine}/groups`, {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  saveBizGroup: (bizLine: GovernanceBizLine, payload: Partial<QuarkGroup>) =>
    unwrap(
      request<ApiRes<{ id: number }>>(
        payload.id
          ? `/api/biz/${bizLine}/groups/${payload.id}`
          : `/api/biz/${bizLine}/groups`,
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteBizGroup: (bizLine: GovernanceBizLine, id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/biz/${bizLine}/groups/${id}`, {
        method: 'DELETE',
      }),
    ),
  listBizSupplierUsers: (bizLine: GovernanceBizLine, orgId?: number) =>
    unwrap(
      request<ApiRes<UserProfile[]>>(`/api/biz/${bizLine}/supplier-users`, {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  saveBizSupplierUser: (
    bizLine: GovernanceBizLine,
    payload: Partial<UserProfile> & { password?: string },
  ) =>
    unwrap(
      request<ApiRes<UserProfile>>(
        payload.id
          ? `/api/biz/${bizLine}/supplier-users/${payload.id}`
          : `/api/biz/${bizLine}/supplier-users`,
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  resetBizSupplierPassword: (
    bizLine: GovernanceBizLine,
    id: number,
    newPassword: string,
  ) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/biz/${bizLine}/supplier-users/${id}/reset-password`,
        { method: 'PUT', data: { newPassword } },
      ),
    ),
  deleteBizSupplierUser: (bizLine: GovernanceBizLine, id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/biz/${bizLine}/supplier-users/${id}`, {
        method: 'DELETE',
      }),
    ),
  listBizLogs: (
    bizLine: GovernanceBizLine,
    params?: {
      orgId?: number;
      actionType?: string;
      keyword?: string;
      page?: number;
      pageSize?: number;
    },
  ) =>
    unwrap(
      request<ApiRes<{ items: BizOperationLog[]; total: number }>>(
        `/api/biz/${bizLine}/logs`,
        { params },
      ),
    ),
  getBizRules: (bizLine: GovernanceBizLine) =>
    unwrap(request<ApiRes<BizRuleConfig>>(`/api/biz/${bizLine}/rules`)),
  saveBizRules: (
    bizLine: GovernanceBizLine,
    payload: Partial<BizRuleConfig>,
  ) =>
    unwrap(
      request<ApiRes<BizRuleConfig>>(`/api/biz/${bizLine}/rules`, {
        method: 'PUT',
        data: payload,
      }),
    ),
  getBizDashboard: (bizLine: GovernanceBizLine, orgId?: number) =>
    unwrap(
      request<ApiRes<BizDashboardAnalytics>>(`/api/biz/${bizLine}/dashboard`, {
        params: orgId ? { orgId } : undefined,
      }),
    ),

  // 3. 数据中心（真实文件上传、内容读取与下载）
  listSkills: () =>
    unwrap(request<ApiRes<CenterSkill[]>>('/api/datacenter/skills')),
  saveSkill: (payload: Partial<CenterSkill>, file?: File | null) => {
    if (file) {
      const fd = new FormData();
      if (payload.skillCode) fd.append('skillCode', payload.skillCode);
      if (payload.name) fd.append('name', payload.name);
      if (payload.bizScope) fd.append('bizScope', payload.bizScope);
      if (payload.version) fd.append('version', payload.version);
      if (payload.description) fd.append('description', payload.description);
      if (payload.promptContent)
        fd.append('promptContent', payload.promptContent);
      fd.append('enabled', String(payload.enabled !== false));
      fd.append('file', file);
      return postFormData<CenterSkill>(
        payload.id
          ? `/api/datacenter/skills/${payload.id}`
          : '/api/datacenter/skills',
        fd,
        payload.id ? 'PUT' : 'POST',
      );
    }
    return unwrap(
      request<ApiRes<CenterSkill>>(
        payload.id
          ? `/api/datacenter/skills/${payload.id}`
          : '/api/datacenter/skills',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    );
  },
  readSkillFile: (id: number, path: string) =>
    unwrap(
      request<ApiRes<{ binary: boolean; size: number; content: string }>>(
        `/api/datacenter/skills/${id}/file`,
        { params: { path } },
      ),
    ),
  deleteSkill: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/datacenter/skills/${id}`, {
        method: 'DELETE',
      }),
    ),

  listMaterials: () =>
    unwrap(request<ApiRes<CenterMaterial[]>>('/api/datacenter/materials')),
  saveMaterial: (payload: Partial<CenterMaterial>, file?: File | null) => {
    if (file) {
      const fd = new FormData();
      if (payload.title) fd.append('title', payload.title);
      if (payload.bizScope) fd.append('bizScope', payload.bizScope);
      if (payload.category) fd.append('category', payload.category);
      if (payload.tags) fd.append('tags', payload.tags);
      if (payload.summary) fd.append('summary', payload.summary);
      if (payload.content) fd.append('content', payload.content);
      fd.append('file', file);
      return postFormData<CenterMaterial>(
        payload.id
          ? `/api/datacenter/materials/${payload.id}`
          : '/api/datacenter/materials',
        fd,
        payload.id ? 'PUT' : 'POST',
      );
    }
    return unwrap(
      request<ApiRes<CenterMaterial>>(
        payload.id
          ? `/api/datacenter/materials/${payload.id}`
          : '/api/datacenter/materials',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    );
  },
  deleteMaterial: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/datacenter/materials/${id}`, {
        method: 'DELETE',
      }),
    ),

  // 4. 技术中心
  listTechKeys: () =>
    unwrap(request<ApiRes<TechApiKey[]>>('/api/tech/keys')),
  saveTechKey: (payload: Partial<TechApiKey>) =>
    unwrap(
      request<ApiRes<null>>(
        payload.id ? `/api/tech/keys/${payload.id}` : '/api/tech/keys',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteTechKey: (id: number) =>
    unwrap(request<ApiRes<null>>(`/api/tech/keys/${id}`, { method: 'DELETE' })),

  getConfig: () => unwrap(request<ApiRes<SystemConfig>>('/api/config')),
  updateConfig: (cfg: SystemConfig) =>
    unwrap(
      request<ApiRes<SystemConfig>>('/api/config', { method: 'PUT', data: cfg }),
    ),
  listLogs: () => unwrap(request<ApiRes<PullLogItem[]>>('/api/logs')),
  clearLogs: () =>
    unwrap(request<ApiRes<null>>('/api/logs', { method: 'DELETE' })),
};
