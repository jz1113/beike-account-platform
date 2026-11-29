import { request } from '@umijs/max';
import { Modal, message } from 'antd';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';
import {
  getAuthToken,
  redirectToUnifiedLogin,
  setAuthToken,
} from '@/requestErrorConfig';
import { clearUnifiedSessionSnapshot } from '@/utils/sessionSnapshot';
import type {
  AdminOperationLogPage,
  AdminSuppliersOverview,
  AdminSystemStatus,
  AgentRunRequest,
  AgentRunResponse,
  AiProjectConfigSummary,
  AiRuntimeInfo,
  BizDashboardAnalytics,
  BizDatabankBatch,
  BizOperationLog,
  BizProjectRegistryItem,
  BizRuleConfig,
  BookItem,
  BuiltinPlatformSkill,
  CenterMaterial,
  CenterSkill,
  ChapterItem,
  CustomerRatingEdit,
  DailyReportConfig,
  DailyReportPreview,
  DailyReportsOverview,
  QuarkDashboardAnalytics,
  QuarkHistoryRecord,
  QuarkReviewFilterOptions,
  DashboardStats,
  DistributionBatch,
  DistributionRow,
  DistributionSummary,
  ExcelImportSummary,
  GovernanceBizLine,
  GovernanceDatabankSummary,
  GovernanceRulesOverview,
  ImportTemplateColumn,
  ImportTemplateInfo,
  JdBizType,
  JdContentItem,
  JdSummary,
  MeituanBookCheckResult,
  PricingNodePayload,
  PullLogItem,
  QuarkAccount,
  QuarkAccountSummary,
  QuarkAdmissionSettings,
  QuarkAuthEvent,
  QuarkAuthItem,
  QuarkAuthLibraryItem,
  QuarkBatchException,
  QuarkBatchItem,
  QuarkExportBatch,
  QuarkGroup,
  QuarkHighValueEvent,
  QuarkHighValueItem,
  QuarkImportBatch,
  QuarkLibrarySummary,
  QuarkCustomerJob,
  QuarkOrg,
  QuarkReviewLog,
  QuarkSourceRow,
  QuarkSummary,
  AiInvokePayload,
  AiModelCatalogItem,
  AiProviderSite,
  AiTask,
  ApiScopeType,
  ChatInvokeResponse,
  OpenApiTokenResponse,
  PlatformDocPreview,
  PlatformPullConfig,
  ProbeSiteResponse,
  ProjectAiMediaConfig,
  SystemConfig,
  TechApiKey,
  UnifiedDatabankItem,
  UserProfile,
  VolumeItem,
  YuntuSyncReport,
} from './types';

interface ApiRes<T> {
  success: boolean;
  code: number;
  msg: string;
  errorMessage?: string;
  data: T;
}

async function unwrap<T>(promise: Promise<ApiRes<T>>): Promise<T> {
  const res = await promise;
  return res.data;
}

let lastFetchErrorText = '';
let lastFetchErrorTime = 0;

function showFetchErrorOnce(msg: string) {
  const now = Date.now();
  if (msg === lastFetchErrorText && now - lastFetchErrorTime < 450) {
    return;
  }
  lastFetchErrorText = msg;
  lastFetchErrorTime = now;
  message.error(msg);
}

function handleUnauthorizedSession() {
  setAuthToken('');
  clearUnifiedSessionSnapshot();
  Modal.destroyAll();
  clearWorkspaceTabsStorage();
  redirectToUnifiedLogin();
}

async function parseFetchError(
  res: Response,
  fallbackMsg: string,
): Promise<never> {
  if (res.status === 401) {
    handleUnauthorizedSession();
    throw new Error('登录状态已失效，请重新登录');
  }
  if (res.status === 413) {
    const msg = '上传文件体积超出限制（最大 64MB）';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (res.status === 502 || res.status === 504) {
    const msg = '服务处理超时或网关繁忙，请缩小单批数据量后重试';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  const text = await res.text().catch(() => '');
  let msg = '';
  if (text) {
    try {
      const parsed = JSON.parse(text) as {
        errorMessage?: string;
        msg?: string;
      };
      msg = parsed.errorMessage || parsed.msg || '';
    } catch {
      // 非 JSON 响应（如网关 HTML 错误页）忽略原始标签
    }
  }
  const finalMsg = msg || `${fallbackMsg} (${res.status})`;
  showFetchErrorOnce(finalMsg);
  throw new Error(finalMsg);
}

async function postFormData<T>(
  path: string,
  fd: FormData,
  method = 'POST',
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: { Authorization: `Bearer ${getAuthToken()}` },
      body: fd,
    });
  } catch {
    const msg = '网络请求异常，请检查连接后重试';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!res.ok) {
    return parseFetchError(res, '操作失败');
  }
  const rawText = await res.text().catch(() => '');
  let json: ApiRes<T>;
  try {
    json = JSON.parse(rawText) as ApiRes<T>;
  } catch {
    const msg = '服务端返回格式异常，请稍后重试';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!json.success) {
    const msg = json.errorMessage || json.msg || '操作失败';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  return json.data;
}

export async function downloadPostBlob(
  path: string,
  body: FormData | Record<string, unknown>,
  filename: string,
) {
  const isFd = body instanceof FormData;
  let res: Response;
  try {
    res = await fetch(path, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${getAuthToken()}`,
        ...(isFd ? {} : { 'Content-Type': 'application/json' }),
      },
      body: isFd ? body : JSON.stringify(body),
    });
  } catch {
    const msg = '网络请求异常，导出文件失败';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!res.ok) {
    return parseFetchError(res, '导出文件失败');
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
  let res: Response;
  try {
    res = await fetch(path, {
      method: 'GET',
      headers: { Authorization: `Bearer ${getAuthToken()}` },
    });
  } catch {
    const msg = '网络请求异常，下载文件失败';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!res.ok) {
    return parseFetchError(res, '下载文件失败');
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

export const resolveYuntuBaseUrl = (): string => {
  if (typeof window === 'undefined') return '/';
  const { hostname } = window.location;
  if (hostname.startsWith('yuntu.')) {
    return window.location.origin;
  }
  return window.location.origin;
};

export const novelApi = {
  // 个人中心
  getMe: () => unwrap(request<ApiRes<UserProfile>>('/api/auth/profile')),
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
  createSSOTicket: () =>
    unwrap(
      request<ApiRes<{ ticket: string; expiresInSec: number }>>(
        '/api/auth/sso-ticket',
        { method: 'POST' },
      ),
    ),
  getSSOStatus: () =>
    unwrap(
      request<
        ApiRes<{
          authenticated: boolean;
          user?: Record<string, unknown>;
        }>
      >('/api/auth/sso-status'),
    ),
  updateSupplierUserAiQuota: (
    id: number,
    payload: { yuntuEnabled?: boolean; aiQuotaPoints?: number },
  ) =>
    unwrap(
      request<ApiRes<UserProfile>>(
        `/api/governance/supplier-users/${id}/ai-quota`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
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
  importBooksExcel: (
    file: File,
    opts?: { scrapeUc?: boolean; autoPublish?: boolean },
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('scrapeUc', opts?.scrapeUc === false ? '0' : '1');
    fd.append('autoPublish', opts?.autoPublish ? '1' : '0');
    return postFormData<ExcelImportSummary>('/api/books/import-excel', fd);
  },
  scrapeBookUrl: (payload: {
    sourceUrl: string;
    bookName?: string;
    channel?: string;
    rawCategory?: string;
    targetWordCount?: number;
    recommendTitle?: string;
    autoPublish?: boolean;
  }) =>
    unwrap(
      request<ApiRes<{ book: BookItem; chapters: number; repaired: number }>>(
        '/api/books/scrape-url',
        { method: 'POST', data: payload },
      ),
    ),
  rescrapeBook: (bookId: string) =>
    unwrap(
      request<ApiRes<{ book: BookItem; chapters: number }>>(
        `/api/books/${encodeURIComponent(bookId)}/rescrape`,
        { method: 'POST' },
      ),
    ),
  importBookTxt: (
    bookId: string,
    file: File,
    opts?: { volumeId?: string; replaceAll?: boolean },
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('volumeId', opts?.volumeId || '-1');
    fd.append('replaceAll', opts?.replaceAll === false ? '0' : '1');
    return postFormData<{ imported: number; book: BookItem }>(
      `/api/books/${encodeURIComponent(bookId)}/import-txt`,
      fd,
    );
  },
  exportBookTxt: (bookId: string, filename: string) =>
    downloadWithAuth(
      `/api/books/${encodeURIComponent(bookId)}/export.txt`,
      filename,
    ),
  exportBooksTxtZip: () =>
    downloadWithAuth('/api/books/export-txt.zip', '美团小说标准TXT全库.zip'),
  exportBooksXlsx: (scope: 'published' | 'all' = 'published') =>
    downloadWithAuth(
      `/api/books/export.xlsx?scope=${scope}`,
      '美团小说合作书单.xlsx',
    ),
  applyBookPricingNode: (bookId: string, payload: PricingNodePayload) =>
    unwrap(
      request<
        ApiRes<{
          book: BookItem;
          freeChapters: number;
          paidChapters: number;
          effectiveStartRank: number;
        }>
      >(`/api/books/${encodeURIComponent(bookId)}/pricing-node`, {
        method: 'POST',
        data: payload,
      }),
    ),
  batchBooksPricing: (payload: PricingNodePayload) =>
    unwrap(
      request<ApiRes<{ affected: number; skipped: string[] }>>(
        '/api/books/batch-pricing',
        { method: 'POST', data: payload },
      ),
    ),
  checkBookMeituanReadiness: (bookId: string) =>
    unwrap(
      request<ApiRes<MeituanBookCheckResult>>(
        `/api/books/${encodeURIComponent(bookId)}/meituan-check`,
      ),
    ),
  batchBooksAction: (
    bookIds: string[],
    action: 'publish' | 'unpublish' | 'approve' | 'reject' | 'delete',
  ) =>
    unwrap(
      request<ApiRes<{ affected: number; skipped: string[] }>>(
        '/api/books/batch-action',
        { method: 'POST', data: { bookIds, action } },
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
  listQuarkImportRowsPaged: (
    batchId: number,
    params?: { outcome?: string; page?: number; pageSize?: number },
  ) =>
    unwrap(
      request<ApiRes<{ items: QuarkSourceRow[]; total: number }>>(
        `/api/quark/imports/${batchId}/rows`,
        { params },
      ),
    ),

  getQuarkDashboardAnalytics: (
    paramsOrOrgId?:
      | number
      | {
          orgId?: number;
          startDate?: string;
          endDate?: string;
          dateField?: string;
        },
  ) => {
    const params =
      typeof paramsOrOrgId === 'number'
        ? paramsOrOrgId > 0
          ? { orgId: paramsOrOrgId }
          : undefined
        : paramsOrOrgId;
    return unwrap(
      request<ApiRes<QuarkDashboardAnalytics>>(
        '/api/quark/dashboard-analytics',
        { params },
      ),
    );
  },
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
  createQuarkAuth: (payload: Partial<QuarkAuthItem>) =>
    unwrap(
      request<ApiRes<null>>('/api/quark/authorizations', {
        method: 'POST',
        data: payload,
      }),
    ),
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
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    if (orgId) fd.append('orgId', String(orgId));
    if (supplierName) fd.append('supplierName', supplierName);
    return postFormData<QuarkBatchItem>('/api/quark/import/supplier', fd);
  },
  importQuarkCustomerFile: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<QuarkBatchItem>('/api/quark/import/customer', fd);
  },
  importQuarkCustomerAsync: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<QuarkCustomerJob>(
      '/api/quark/import/customer?async=1',
      fd,
    );
  },
  getQuarkCustomerJob: (jobId: number) =>
    unwrap(
      request<ApiRes<QuarkCustomerJob>>(`/api/quark/customer/jobs/${jobId}`),
    ),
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
      request<
        ApiRes<{
          items: QuarkAuthLibraryItem[];
          total: number;
          summary?: QuarkLibrarySummary;
        }>
      >('/api/quark/library', { params }),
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
        batchId?: number;
        imported: number;
        created: number;
        updated: number;
        rejected: number;
        exceptions?: QuarkBatchException[];
      }>('/api/quark/high-value', fd);
    }
    return unwrap(
      request<
        ApiRes<{
          batchId?: number;
          imported: number;
          created: number;
          updated: number;
          rejected: number;
          exceptions?: QuarkBatchException[];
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

  // 2D. 统一跨业务供应商治理接口（支持一机构签约多子项目 & 成员多子项目授权）
  saveGovernanceOrg: (payload: Partial<QuarkOrg>) =>
    unwrap(
      request<ApiRes<{ id: number }>>(
        payload.id
          ? `/api/governance/orgs/${payload.id}`
          : '/api/governance/orgs',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteGovernanceOrg: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/governance/orgs/${id}`, {
        method: 'DELETE',
      }),
    ),
  saveGovernanceSupplierUser: (
    payload: Partial<UserProfile> & { password?: string },
  ) =>
    unwrap(
      request<ApiRes<UserProfile>>(
        payload.id
          ? `/api/governance/supplier-users/${payload.id}`
          : '/api/governance/supplier-users',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  resetGovernanceSupplierPassword: (id: number, newPassword: string) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/governance/supplier-users/${id}/reset-password`,
        { method: 'PUT', data: { newPassword } },
      ),
    ),
  deleteGovernanceSupplierUser: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/governance/supplier-users/${id}`, {
        method: 'DELETE',
      }),
    ),

  // 2E. 全平台统一业务规则、多业务动态导入模板与多业务数据底库治理接口
  getGovernanceRulesOverview: () =>
    unwrap(
      request<ApiRes<GovernanceRulesOverview>>('/api/governance/rules-overview'),
    ),
  inspectGovernanceTemplate: (bizLine: string, kind: string, file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<{ columns: ImportTemplateColumn[] }>(
      `/api/governance/templates/${encodeURIComponent(bizLine)}/${encodeURIComponent(kind)}/inspect`,
      fd,
    );
  },
  publishGovernanceTemplate: (
    bizLine: string,
    kind: string,
    columns: ImportTemplateColumn[],
    file?: File | null,
  ) => {
    const base = `/api/governance/templates/${encodeURIComponent(bizLine)}/${encodeURIComponent(kind)}`;
    if (file) {
      const fd = new FormData();
      fd.append('columns', JSON.stringify(columns));
      fd.append('file', file);
      return postFormData<{ version: number }>(base, fd, 'PUT');
    }
    return unwrap(
      request<ApiRes<{ version: number }>>(base, {
        method: 'PUT',
        data: { columns },
      }),
    );
  },
  resetGovernanceTemplate: (bizLine: string, kind: string) =>
    unwrap(
      request<ApiRes<{ version: number }>>(
        `/api/governance/templates/${encodeURIComponent(bizLine)}/${encodeURIComponent(kind)}`,
        { method: 'PUT', data: { reset: true } },
      ),
    ),

  getGovernanceDatabankSummary: () =>
    unwrap(
      request<ApiRes<GovernanceDatabankSummary>>(
        '/api/governance/databank/summary',
      ),
    ),
  listGovernanceDatabankItems: (params?: {
    bizLine?: string;
    databankKind?: 'HISTORY' | 'WHITELIST';
    channel?: string;
    keyword?: string;
    linked?: string;
    channelResult?: string;
    submitStart?: string;
    submitEnd?: string;
    linkedStart?: string;
    linkedEnd?: string;
    page?: number;
    pageSize?: number;
  }) =>
    unwrap(
      request<
        ApiRes<{
          items: UnifiedDatabankItem[];
          total: number;
          libSummary?: QuarkLibrarySummary | null;
        }>
      >('/api/governance/databank/items', { params }),
    ),
  importGovernanceDatabank: (params: {
    bizLine: string;
    databankKind: 'HISTORY' | 'WHITELIST';
    file: File;
  }) => {
    const fd = new FormData();
    fd.append('file', params.file);
    fd.append('databankKind', params.databankKind);
    return postFormData<QuarkImportBatch | QuarkBatchItem | BizDatabankBatch>(
      `/api/governance/databank/${encodeURIComponent(params.bizLine)}/import`,
      fd,
    );
  },
  deleteGovernanceDatabankItem: (bizLine: string, id: number) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/governance/databank/${encodeURIComponent(bizLine)}/items/${id}`,
        { method: 'DELETE' },
      ),
    ),

  // 3. AI效能中心（Skill技能、AI数据库、Tools自动装配、项目AI能力矩阵与内部小Agent）
  listAiProjects: () =>
    unwrap(request<ApiRes<AiProjectConfigSummary[]>>('/api/datacenter/projects')),
  updateAiProject: (
    projectKey: string,
    data: {
      aiEnabled: boolean;
      aiCapabilities: string[];
      aiConfig?: ProjectAiMediaConfig;
      aiRemark?: string;
    },
  ) =>
    unwrap(
      request<ApiRes<BizProjectRegistryItem>>(
        `/api/datacenter/projects/${encodeURIComponent(projectKey)}`,
        { method: 'PUT', data },
      ),
    ),
  listSkills: () =>
    unwrap(request<ApiRes<CenterSkill[]>>('/api/datacenter/skills')),
  listBuiltinSkills: () =>
    unwrap(
      request<ApiRes<BuiltinPlatformSkill[]>>('/api/datacenter/builtin-skills'),
    ),
  toggleBuiltinSkill: (id: string, enabled: boolean) =>
    unwrap(
      request<ApiRes<{ id: string; enabled: boolean }>>(
        `/api/datacenter/builtin-skills/${encodeURIComponent(id)}/enabled`,
        { method: 'PUT', data: { enabled } },
      ),
    ),
  saveSkill: (
    payload: Partial<CenterSkill> & {
      pipPackages?: string[];
      npmPackages?: string[];
      systemBins?: string[];
    },
    file?: File | null,
  ) => {
    if (file) {
      const fd = new FormData();
      if (payload.skillCode) fd.append('skillCode', payload.skillCode);
      if (payload.name) fd.append('name', payload.name);
      if (payload.scopeType) fd.append('scopeType', payload.scopeType);
      if (payload.projectKeys?.length) {
        fd.append('projectKeys', JSON.stringify(payload.projectKeys));
      }
      if (payload.bizScope) fd.append('bizScope', payload.bizScope);
      if (payload.version) fd.append('version', payload.version);
      if (payload.description) fd.append('description', payload.description);
      if (payload.triggerDesc) fd.append('triggerDesc', payload.triggerDesc);
      fd.append('autoInvoke', String(payload.autoInvoke !== false));
      if (payload.promptContent) {
        fd.append('promptContent', payload.promptContent);
      }
      if (payload.linkedMaterialIds) {
        fd.append(
          'linkedMaterialIds',
          JSON.stringify(payload.linkedMaterialIds),
        );
      }
      if (payload.builtinTools) {
        fd.append('builtinTools', JSON.stringify(payload.builtinTools));
      }
      if (payload.capabilities) {
        fd.append('capabilities', JSON.stringify(payload.capabilities));
      }
      if (payload.pipPackages) {
        fd.append('pipPackages', JSON.stringify(payload.pipPackages));
      }
      if (payload.npmPackages) {
        fd.append('npmPackages', JSON.stringify(payload.npmPackages));
      }
      if (payload.systemBins) {
        fd.append('systemBins', JSON.stringify(payload.systemBins));
      }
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
  provisionSkill: (id: number) =>
    unwrap(
      request<ApiRes<CenterSkill>>(`/api/datacenter/skills/${id}/provision`, {
        method: 'POST',
      }),
    ),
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
      if (payload.assetCode) fd.append('assetCode', payload.assetCode);
      if (payload.title) fd.append('title', payload.title);
      if (payload.scopeType) fd.append('scopeType', payload.scopeType);
      if (payload.projectKeys?.length) {
        fd.append('projectKeys', JSON.stringify(payload.projectKeys));
      }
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

  getAiRuntimeInfo: () =>
    unwrap(request<ApiRes<AiRuntimeInfo>>('/api/datacenter/runtime-info')),
  runInternalAgent: (payload: AgentRunRequest) =>
    unwrap(
      request<ApiRes<AgentRunResponse>>('/api/datacenter/agent/run', {
        method: 'POST',
        data: payload,
      }),
    ),

  // 4. API 管理与多模态模型网关
  listTechKeys: () => unwrap(request<ApiRes<TechApiKey[]>>('/api/tech/keys')),
  saveTechKey: (payload: Partial<TechApiKey>) =>
    unwrap(
      request<ApiRes<null>>(
        payload.id ? `/api/tech/keys/${payload.id}` : '/api/tech/keys',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteTechKey: (id: number) =>
    unwrap(request<ApiRes<null>>(`/api/tech/keys/${id}`, { method: 'DELETE' })),
  generateOpenApiToken: (payload: {
    name?: string;
    scopeType?: ApiScopeType;
    projectKeys?: string[];
    remark?: string;
  }) =>
    unwrap(
      request<ApiRes<OpenApiTokenResponse>>('/api/tech/keys/generate-openapi', {
        method: 'POST',
        data: payload,
      }),
    ),

  listPlatformPullConfigs: () =>
    unwrap(request<ApiRes<PlatformPullConfig[]>>('/api/tech/platform/configs')),
  savePlatformPullConfig: (
    bizLine: string,
    payload: Partial<PlatformPullConfig>,
  ) =>
    unwrap(
      request<ApiRes<PlatformPullConfig>>(
        `/api/tech/platform/configs/${encodeURIComponent(bizLine)}`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
  getPlatformPullDoc: (bizLine: string, masked = false) =>
    unwrap(
      request<ApiRes<PlatformDocPreview>>(
        `/api/tech/platform/configs/${encodeURIComponent(bizLine)}/doc?masked=${masked ? '1' : '0'}`,
      ),
    ),
  downloadPlatformPullDoc: (
    bizLine: string,
    filename: string,
    masked = false,
  ) =>
    downloadWithAuth(
      `/api/tech/platform/configs/${encodeURIComponent(bizLine)}/doc.md?masked=${masked ? '1' : '0'}`,
      filename,
    ),

  listAiSites: () =>
    unwrap(request<ApiRes<AiProviderSite[]>>('/api/tech/ai/sites')),
  saveAiSite: (payload: Partial<AiProviderSite>) =>
    unwrap(
      request<ApiRes<AiProviderSite>>(
        payload.id
          ? `/api/tech/ai/sites/${payload.id}`
          : '/api/tech/ai/sites',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteAiSite: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/tech/ai/sites/${id}`, { method: 'DELETE' }),
    ),
  probeAiSite: (id: number) =>
    unwrap(
      request<ApiRes<ProbeSiteResponse>>(`/api/tech/ai/sites/${id}/probe`, {
        method: 'POST',
      }),
    ),
  syncYuntuSites: (overwrite = true) =>
    unwrap(
      request<ApiRes<{ report: YuntuSyncReport; sites: AiProviderSite[] }>>(
        `/api/tech/ai/sites/sync-yuntu?overwrite=${overwrite ? '1' : '0'}`,
        { method: 'POST' },
      ),
    ),

  listAiModels: () =>
    unwrap(request<ApiRes<AiModelCatalogItem[]>>('/api/tech/ai/models')),
  saveAiModel: (payload: Partial<AiModelCatalogItem>) =>
    unwrap(
      request<ApiRes<AiModelCatalogItem>>(
        payload.id
          ? `/api/tech/ai/models/${payload.id}`
          : '/api/tech/ai/models',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteAiModel: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/tech/ai/models/${id}`, { method: 'DELETE' }),
    ),

  invokeAiModel: (payload: AiInvokePayload) =>
    unwrap(
      request<ApiRes<ChatInvokeResponse | AiTask>>('/api/tech/ai/invoke', {
        method: 'POST',
        data: payload,
        timeout: 120000,
      }),
    ),
  listAiTasks: (params?: {
    modality?: string;
    status?: string;
    keyword?: string;
    limit?: number;
  }) => unwrap(request<ApiRes<AiTask[]>>('/api/tech/ai/tasks', { params })),
  getAiTask: (taskId: string, refresh = true) =>
    unwrap(
      request<ApiRes<AiTask>>(
        `/api/tech/ai/tasks/${encodeURIComponent(taskId)}?refresh=${refresh ? '1' : '0'}`,
      ),
    ),

  getConfig: () => unwrap(request<ApiRes<SystemConfig>>('/api/config')),
  updateConfig: (cfg: SystemConfig) =>
    unwrap(
      request<ApiRes<SystemConfig>>('/api/config', { method: 'PUT', data: cfg }),
    ),
  listLogs: () => unwrap(request<ApiRes<PullLogItem[]>>('/api/logs')),
  clearLogs: () =>
    unwrap(request<ApiRes<null>>('/api/logs', { method: 'DELETE' })),

  listDailyReports: () =>
    unwrap(request<ApiRes<DailyReportsOverview>>('/api/tech/daily-reports')),
  saveDailyReportConfig: (
    bizLine: string,
    payload: Partial<DailyReportConfig>,
  ) =>
    unwrap(
      request<ApiRes<DailyReportConfig>>(
        `/api/tech/daily-reports/${encodeURIComponent(bizLine)}`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
  previewDailyReport: (
    bizLine: string,
    mode: 'realtime' | 'deadline' = 'realtime',
  ) =>
    unwrap(
      request<ApiRes<DailyReportPreview>>(
        `/api/tech/daily-reports/${encodeURIComponent(bizLine)}/preview?mode=${mode}`,
      ),
    ),
  sendDailyReport: (
    bizLine: string,
    payload: {
      triggerType: 'test' | 'manual';
      channelType?: string;
      webhookUrl?: string;
      deadline?: string;
    },
  ) =>
    unwrap(
      request<ApiRes<DailyReportPreview>>(
        `/api/tech/daily-reports/${encodeURIComponent(bizLine)}/send`,
        {
          method: 'POST',
          data: payload,
        },
      ),
    ),
};
