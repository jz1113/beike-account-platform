import { governanceApi } from '@/services/manage/governance';
import { quarkApi } from '@/services/manage/quark';
import type {
  QuarkGroup,
  QuarkOrg,
  UserProfile,
} from '@/services/manage/types';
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

export async function saveGovernanceOrgUnified(payload: Partial<QuarkOrg>) {
  return governanceApi.saveGovernanceOrg(payload);
}

export async function deleteGovernanceOrgUnified(id: number) {
  return governanceApi.deleteGovernanceOrg(id);
}

export async function saveGroupByBiz(
  bizLine: ConcreteGovernanceBiz,
  payload: Partial<QuarkGroup>,
) {
  if (bizLine === 'quark_account') {
    return quarkApi.saveQuarkGroup(payload);
  }
  return governanceApi.saveBizGroup(bizLine, payload);
}

export async function deleteGroupByBiz(
  bizLine: ConcreteGovernanceBiz,
  id: number,
) {
  if (bizLine === 'quark_account') {
    return quarkApi.deleteQuarkGroup(id);
  }
  return governanceApi.deleteBizGroup(bizLine, id);
}

export async function saveGovernanceSupplierUserUnified(
  payload: Partial<UserProfile> & { password?: string },
) {
  return governanceApi.saveGovernanceSupplierUser(payload);
}

export async function resetGovernanceSupplierPasswordUnified(
  id: number,
  newPassword: string,
) {
  return governanceApi.resetGovernanceSupplierPassword(id, newPassword);
}

export async function deleteGovernanceSupplierUserUnified(id: number) {
  return governanceApi.deleteGovernanceSupplierUser(id);
}
