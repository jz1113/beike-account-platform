import { request } from '@umijs/max';

/** 统一响应壳：兼容 { success, data } 与顶层平铺两种返回形态。 */
interface ApiRes<T> {
  success?: boolean;
  msg?: string;
  errorMessage?: string;
  data?: T;
}

/** 机构 AI 算力预算池（来自机构列表行的可选字段）。 */
export interface OrgAiBudgetFields {
  aiBudgetPoints?: number;
  aiAllocatedPoints?: number;
  aiRemainingPoints?: number;
}

/** 从任意机构原始对象中安全提取预算池字段，避免依赖上游类型是否已声明。 */
export function pickOrgAiBudget(raw: unknown): OrgAiBudgetFields {
  const o = (raw || {}) as Record<string, unknown>;
  const num = (v: unknown) =>
    typeof v === 'number' && Number.isFinite(v) ? v : undefined;
  const budget = num(o.aiBudgetPoints);
  const allocated = num(o.aiAllocatedPoints);
  const remaining =
    num(o.aiRemainingPoints) ??
    (budget !== undefined ? Math.max(0, budget - (allocated ?? 0)) : undefined);
  return {
    aiBudgetPoints: budget,
    aiAllocatedPoints: allocated,
    aiRemainingPoints: remaining,
  };
}

/** 展开响应：优先取 data 内字段，其次取顶层字段。 */
function unwrapLoose<T extends object>(res: ApiRes<T> & Partial<T>): T {
  const inner = (res?.data ?? {}) as T;
  return { ...(res as object), ...(inner as object) } as T;
}

/** 超管设置机构算力预算池。 */
export async function setOrgAiBudget(
  orgId: number,
  payload: { aiBudgetPoints: number; note?: string },
): Promise<void> {
  await request<ApiRes<unknown>>(
    `/api/governance/orgs/${orgId}/ai-budget`,
    { method: 'PUT', data: payload },
  );
}

export interface QuotaUpdateResult {
  pendingApproval?: boolean;
  message?: string;
}

/** 划拨成员 AI 额度（带变更说明）；返回 pendingApproval 表示已进入二级审批。 */
export async function updateMemberAiQuota(
  userId: number,
  payload: {
    yuntuEnabled: boolean;
    aiQuotaPoints: number;
    reason?: string;
  },
): Promise<QuotaUpdateResult> {
  const res = await request<ApiRes<QuotaUpdateResult> & QuotaUpdateResult>(
    `/api/governance/supplier-users/${userId}/ai-quota`,
    { method: 'PUT', data: payload },
  );
  const merged = unwrapLoose<QuotaUpdateResult>(res);
  return {
    pendingApproval: Boolean(merged.pendingApproval),
    message: merged.message,
  };
}

export type QuotaApprovalStatus = 'pending' | 'approved' | 'rejected' | string;

export interface QuotaApprovalRow {
  id: number;
  status: QuotaApprovalStatus;
  targetUserId?: number;
  targetNickname?: string;
  targetUsername?: string;
  orgId?: number;
  orgName?: string;
  requesterName?: string;
  requesterNickname?: string;
  fromPoints?: number;
  oldQuotaPoints?: number;
  toPoints?: number;
  newQuotaPoints?: number;
  requestedQuotaPoints?: number;
  yuntuEnabled?: boolean;
  reason?: string;
  reviewNote?: string;
  reviewerName?: string;
  createdAt?: string | number;
  reviewedAt?: string | number;
}

/** 拉取二级审批申请单；兼容 data 为数组或 { items | approvals } 的返回。 */
export async function listQuotaApprovals(
  status?: string,
): Promise<QuotaApprovalRow[]> {
  const res = await request<ApiRes<unknown> & Record<string, unknown>>(
    '/api/admin/quota-approvals',
    { params: status ? { status } : undefined },
  );
  const body = (res?.data ?? res) as unknown;
  if (Array.isArray(body)) return body as QuotaApprovalRow[];
  const o = (body || {}) as Record<string, unknown>;
  for (const key of ['items', 'approvals', 'list']) {
    if (Array.isArray(o[key])) return o[key] as QuotaApprovalRow[];
  }
  return [];
}

/** 超管审批（通过 / 驳回）额度申请。 */
export async function reviewQuotaApproval(
  id: number,
  payload: { action: 'approve' | 'reject'; reviewNote: string },
): Promise<void> {
  await request<ApiRes<unknown>>(`/api/admin/quota-approvals/${id}/review`, {
    method: 'POST',
    data: payload,
  });
}
