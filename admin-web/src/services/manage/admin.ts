import { request } from '@umijs/max';
import { type ApiRes, unwrap } from './transport';
import type {
  AdminOperationLogPage,
  AdminSuppliersOverview,
  AdminSystemStatus,
  UserProfile,
  WorkplaceBusinessStats,
} from './types';

export const adminApi = {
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
  getAdminSuppliersOverview: (signal?: AbortSignal) =>
    unwrap(
      request<ApiRes<AdminSuppliersOverview>>('/api/admin/suppliers-overview', { signal }),
    ),
  getAdminSupplierDirectory: (signal: AbortSignal) =>
    unwrap(
      request<ApiRes<Pick<AdminSuppliersOverview, 'organizations' | 'groups'>>>(
        '/api/admin/suppliers-overview',
        { params: { view: 'organizations' }, signal },
      ),
    ),
  getWorkplaceSupplierSummary: (signal: AbortSignal) =>
    unwrap(
      request<ApiRes<Pick<AdminSuppliersOverview, 'byBiz'>>>(
        '/api/admin/suppliers-overview',
        { params: { view: 'summary' }, signal },
      ),
    ),
  getAdminSystemStatus: (signal?: AbortSignal) =>
    unwrap(request<ApiRes<AdminSystemStatus>>('/api/admin/system-status', { signal })),
  listAdminOperationLogs: (
    params?: {
      dept?: string;
      bizLine?: string;
      category?: string;
      keyword?: string;
      page?: number;
      pageSize?: number;
    },
    signal?: AbortSignal,
  ) =>
    unwrap(
      request<ApiRes<AdminOperationLogPage>>('/api/admin/operation-logs', {
        params,
        signal,
      }),
    ),

  // 工作台
  getWorkplaceBusinessStats: (signal: AbortSignal) =>
    unwrap(
      request<ApiRes<WorkplaceBusinessStats>>('/api/dashboard/stats', {
        params: { view: 'summary' },
        signal,
      }),
    ),
};
