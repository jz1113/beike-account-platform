import type { AdminUserRow, AdminUsersStats } from '@shared/contracts/admin';
import { apiRequest } from '@client/shared/api/apiRequest';
import { parseAdminJson } from './adminClient';

export async function fetchAdminUsers(): Promise<{ stats: AdminUsersStats; users: AdminUserRow[] }> {
  const res = await apiRequest('GET', '/api/admin/users', { credentials: 'include' });
  return parseAdminJson<{ stats: AdminUsersStats; users: AdminUserRow[] }>(res);
}

export async function updateAdminUserStatus(id: string, status: 'active' | 'disabled'): Promise<void> {
  const res = await apiRequest('POST', '/api/admin/users/{id}/status', {
    credentials: 'include',
    pathParams: { id },
    json: { status },
  });
  await parseAdminJson<{ success: boolean }>(res);
}

export async function unlockAdminUser(id: string): Promise<{ message: string }> {
  const res = await apiRequest('POST', '/api/admin/users/{id}/unlock', {
    credentials: 'include',
    pathParams: { id },
  });
  return parseAdminJson<{ message: string }>(res);
}

export async function resetAdminUserPassword(id: string, password: string): Promise<{ message: string }> {
  const res = await apiRequest('POST', '/api/admin/users/{id}/password', {
    credentials: 'include',
    pathParams: { id },
    json: { password },
  });
  return parseAdminJson<{ message: string }>(res);
}
