import { expireManageSession, getAuthToken } from '@/requestErrorConfig';

/** 创作引擎管理接口直接返回资源 JSON，管理域接口另有 data 响应壳。 */
export async function requestCreatorAdminJson<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json');
  const token = getAuthToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);
  const res = await fetch(url, { ...init, headers, credentials: 'same-origin' });
  if (res.status === 401) {
    expireManageSession();
    throw new Error('登录状态已失效，请重新登录');
  }
  const body = await res.json().catch(() => null);
  if (!res.ok || !body || body.success === false) {
    const reason = body?.error || body?.message || body?.errorMessage || body?.msg;
    throw new Error(reason || (res.ok ? '服务返回的数据格式无效' : `请求失败 (${res.status})`));
  }
  return body as T;
}
