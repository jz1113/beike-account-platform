import { novelApi } from '@/services/novel/api';
import type { QuarkGroup, QuarkOrg, UserProfile } from '@/services/novel/types';
import type { ConcreteGovernanceBiz } from '../components/GovernanceScopeBar';

export interface UnifiedSupplierOrgRow {
  id: number;
  name: string;
  bizLine: ConcreteGovernanceBiz;
  allowedProjects: ConcreteGovernanceBiz[];
  projectScopes: string;
  active: boolean;
  groupCount: number;
  userCount: number;
  totalSubmitted: number;
  totalApproved: number;
  totalOnline: number;
  pendingReview: number;
  passRate: number;
  createdAt: number;
  kind: 'BEIKE' | 'SUPPLIER';
  /** 机构 AI 算力预算池 / 已划拨 / 剩余（积分） */
  aiBudgetPoints?: number;
  aiAllocatedPoints?: number;
  aiRemainingPoints?: number;
}

export interface UnifiedSupplierMemberRow extends UserProfile {
  resolvedBizLine: ConcreteGovernanceBiz;
  resolvedProjects: ConcreteGovernanceBiz[];
}

export function normalizeConcreteBiz(biz?: string): ConcreteGovernanceBiz {
  if (biz === 'meituan_novel' || biz === 'jd_graphic' || biz === 'jd_video') {
    return biz;
  }
  return 'quark_account';
}

export async function saveGovernanceOrgUnified(payload: Partial<QuarkOrg>) {
  return novelApi.saveGovernanceOrg(payload);
}

export async function deleteGovernanceOrgUnified(id: number) {
  return novelApi.deleteGovernanceOrg(id);
}

export async function saveGroupByBiz(
  bizLine: ConcreteGovernanceBiz,
  payload: Partial<QuarkGroup>,
) {
  if (bizLine === 'quark_account') {
    return novelApi.saveQuarkGroup(payload);
  }
  return novelApi.saveBizGroup(bizLine, payload);
}

export async function deleteGroupByBiz(
  bizLine: ConcreteGovernanceBiz,
  id: number,
) {
  if (bizLine === 'quark_account') {
    return novelApi.deleteQuarkGroup(id);
  }
  return novelApi.deleteBizGroup(bizLine, id);
}

export async function saveGovernanceSupplierUserUnified(
  payload: Partial<UserProfile> & { password?: string },
) {
  return novelApi.saveGovernanceSupplierUser(payload);
}

export async function resetGovernanceSupplierPasswordUnified(
  id: number,
  newPassword: string,
) {
  return novelApi.resetGovernanceSupplierPassword(id, newPassword);
}

export async function deleteGovernanceSupplierUserUnified(id: number) {
  return novelApi.deleteGovernanceSupplierUser(id);
}
