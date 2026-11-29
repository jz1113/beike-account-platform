import { request } from '@umijs/max';
import { type ApiRes, unwrap, postFormData } from './transport';
import type {
  BizDashboardAnalytics,
  BizDatabankBatch,
  BizRuleConfig,
  GovernanceBizLine,
  GovernanceDatabankSummary,
  GovernanceRulesOverview,
  ImportTemplateColumn,
  QuarkBatchItem,
  QuarkGroup,
  QuarkImportBatch,
  QuarkLibrarySummary,
  QuarkOrg,
  UnifiedDatabankItem,
  UserProfile,
} from './types';

export const governanceApi = {
  // 2C. 通用子业务治理（美团小说 / 京东图文 / 京东视频：供应商、小组、账号、作业日志、规则与深度看板）
  listBizSuppliers: (bizLine: GovernanceBizLine, signal?: AbortSignal) =>
    unwrap(request<ApiRes<QuarkOrg[]>>(`/api/biz/${bizLine}/suppliers`, { signal })),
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
  getBizDashboard: (bizLine: GovernanceBizLine, orgId?: number, signal?: AbortSignal) =>
    unwrap(
      request<ApiRes<BizDashboardAnalytics>>(`/api/biz/${bizLine}/dashboard`, {
        signal,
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
};
