import { request } from '@umijs/max';
import { type ApiRes, downloadPostWithAuth, unwrap, postFormData } from './transport';
import type {
  CustomerRatingEdit,
  DistributionBatch,
  DistributionImportResult,
  DistributionSummary,
  ImportTemplateColumn,
  ImportTemplateInfo,
  QuarkAccount,
  QuarkAccountSummary,
  QuarkAdmissionSettings,
  QuarkAuthEvent,
  QuarkAuthItem,
  QuarkAuthLibraryItem,
  QuarkBatchException,
  QuarkBatchItem,
  QuarkCustomerJob,
  QuarkDashboardAnalytics,
  QuarkExportBatch,
  QuarkGroup,
  QuarkHighValueEvent,
  QuarkHighValueItem,
  QuarkHistoryRecord,
  QuarkImportBatch,
  QuarkLibrarySummary,
  QuarkOrg,
  QuarkPublicPoolImportResult,
  QuarkPublicPoolItem,
  QuarkPublicPoolListResult,
  QuarkPublicPoolRequest,
  QuarkReviewDailyStats,
  QuarkReviewFilterOptions,
  QuarkReviewLog,
  QuarkSourceRow,
  QuarkSummary,
  UserProfile,
} from './types';

type QuarkAccountTracks = Pick<
  QuarkAccountSummary,
  | 'total'
  | 'pendingReview'
  | 'readyExport'
  | 'rejected'
  | 'customerApproved'
  | 'customerRejected'
>;

function distributionForm(file: File, requestKey: string, overrideIds: number[] = []) {
  const form = new FormData();
  form.append('file', file);
  form.append('requestKey', requestKey);
  form.append('overrideIds', JSON.stringify(overrideIds));
  return form;
}

export const quarkApi = {
  // 2. 夸克-账号引入业务（全套完整接口）
  listQuarkOrgs: (signal?: AbortSignal) => unwrap(request<ApiRes<QuarkOrg[]>>('/api/quark/orgs', { signal })),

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

  getQuarkSettings: () =>
    unwrap(request<ApiRes<QuarkAdmissionSettings>>('/api/quark/settings')),
  saveQuarkSettings: (payload: QuarkAdmissionSettings) =>
    unwrap(
      request<ApiRes<QuarkAdmissionSettings>>('/api/quark/settings', {
        method: 'PUT',
        data: payload,
      }),
    ),
  getQuarkRejectReasons: () =>
    unwrap(
      request<ApiRes<{ reasons: string[] }>>('/api/quark/reject-reasons'),
    ),
  saveQuarkRejectReasons: (payload: { reasons?: string[]; reset?: boolean }) =>
    unwrap(
      request<ApiRes<{ reasons: string[] }>>('/api/quark/reject-reasons', {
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
    signal?: AbortSignal,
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
        { params, signal },
      ),
    );
  },
  getQuarkAccountSummary: (orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkAccountSummary>>('/api/quark/accounts/summary', {
        params: orgId ? { orgId } : undefined,
      }),
    ),
  getQuarkAccountTracks: (orgId?: number) =>
    unwrap(
      request<ApiRes<QuarkAccountTracks>>('/api/quark/accounts/summary', {
        params: { view: 'tracks', orgId },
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
  getQuarkReviewDailyStats: (date?: string) =>
    unwrap(
      request<ApiRes<QuarkReviewDailyStats>>(
        '/api/quark/reviews/daily-stats',
        {
          params: date ? { date } : undefined,
        },
      ),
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
  importDistributionWorkbook: (file: File, requestKey: string) => {
    const form = distributionForm(file, requestKey);
    form.append('autoConfirm', 'true');
    return postFormData<DistributionImportResult>('/api/quark/distribution/match', form);
  },
  confirmDistributionWorkbook: (file: File, requestKey: string, overrideIds: number[]) =>
    postFormData<DistributionBatch & { summary: DistributionSummary }>(
      '/api/quark/distribution/confirm',
      distributionForm(file, requestKey, overrideIds),
    ),
  exportDistributionWorkbook: (
    file: File, requestKey: string, overrideIds: number[], orgId: number, filename: string,
  ) => {
    const form = distributionForm(file, requestKey, overrideIds);
    form.append('orgId', String(orgId));
    return downloadPostWithAuth('/api/quark/distribution/export', form, filename);
  },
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
  updateQuarkAccountOrg: (
    accountId: number,
    payload: { orgId: number; groupId?: number },
  ) =>
    unwrap(
      request<ApiRes<{ id: number; orgId: number; orgName: string }>>(
        `/api/quark/accounts/${accountId}/org`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),

  // 2.4 夸克授权、官方授权库与高价值账号池
  getQuarkSummary: (
    paramsOrOrgId?: number | Record<string, unknown>,
    signal?: AbortSignal,
  ) => {
    const params =
      typeof paramsOrOrgId === 'number'
        ? paramsOrOrgId > 0
          ? { orgId: paramsOrOrgId }
          : undefined
        : paramsOrOrgId;
    return unwrap(
      request<ApiRes<QuarkSummary>>('/api/quark/summary', {
        signal,
        params,
      }),
    );
  },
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
  batchUpdateQuarkHighValueNotes: (ids: number[], note: string) =>
    unwrap(
      request<ApiRes<{ updated: number }>>(
        '/api/quark/high-value/notes/batch',
        { method: 'POST', data: { ids, note } },
      ),
    ),
  queryQuarkHighValue: (payload: {
    orgId?: number;
    platform?: string;
    status?: string;
    level?: string;
    keyword?: string;
    keywords?: string[];
    links?: string[];
    note?: string;
    noteEmpty?: boolean;
  }) =>
    unwrap(
      request<
        ApiRes<{
          items: QuarkHighValueItem[];
          total: number;
          linkMatches: Array<{
            input: string;
            matched: boolean;
            normalizedUrl?: string;
            reason?: string;
          }>;
        }>
      >('/api/quark/high-value/query', { method: 'POST', data: payload }),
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

  // 公共账号池（内部导入审批，全部供应商可查看/导出/申请）
  listQuarkPublicPool: (params?: {
    platform?: string;
    status?: string;
    level?: string;
    keyword?: string;
    page?: number;
    limit?: number;
  }) =>
    unwrap(
      request<ApiRes<QuarkPublicPoolListResult>>('/api/quark/public-pool', {
        params,
      }),
    ),
  importQuarkPublicPool: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return postFormData<QuarkPublicPoolImportResult>(
      '/api/quark/public-pool/import',
      fd,
    );
  },
  listQuarkPublicPoolBatches: () =>
    unwrap(
      request<ApiRes<QuarkBatchItem[]>>('/api/quark/public-pool/batches'),
    ),
  listQuarkPublicPoolRequests: (params?: { status?: string }) =>
    unwrap(
      request<ApiRes<QuarkPublicPoolRequest[]>>(
        '/api/quark/public-pool/requests',
        { params },
      ),
    ),
  listMyQuarkPublicPoolRequests: (params?: { status?: string }) =>
    unwrap(
      request<ApiRes<QuarkPublicPoolRequest[]>>(
        '/api/quark/public-pool/my-requests',
        { params },
      ),
    ),
  createQuarkPublicPoolRequest: (
    itemId: number,
    payload: { requestNote?: string; note?: string },
  ) =>
    unwrap(
      request<ApiRes<{ id: number }>>(
        `/api/quark/public-pool/${itemId}/requests`,
        { method: 'POST', data: payload },
      ),
    ),
  cancelQuarkPublicPoolRequest: (requestId: number) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/quark/public-pool/requests/${requestId}/cancel`,
        { method: 'POST' },
      ),
    ),
  approveQuarkPublicPoolRequest: (requestId: number) =>
    unwrap(
      request<
        ApiRes<{
          syncAction: string;
          prevOrgName: string;
          nextOrgName: string;
        }>
      >(`/api/quark/public-pool/requests/${requestId}/approve`, {
        method: 'POST',
      }),
    ),
  rejectQuarkPublicPoolRequest: (
    requestId: number,
    payload: { reviewNote: string; offshelf?: boolean },
  ) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/quark/public-pool/requests/${requestId}/reject`,
        { method: 'POST', data: payload },
      ),
    ),
  offshelfQuarkPublicPoolItem: (itemId: number, offshelfNote: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/public-pool/${itemId}/offshelf`, {
        method: 'POST',
        data: { offshelfNote },
      }),
    ),
  restoreQuarkPublicPoolItem: (itemId: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/quark/public-pool/${itemId}/restore`, {
        method: 'POST',
      }),
    ),

  listQuarkBatches: (kind?: string) =>
    unwrap(
      request<ApiRes<QuarkBatchItem[]>>('/api/quark/batches', {
        params: kind ? { kind } : undefined,
      }),
    ),
};
