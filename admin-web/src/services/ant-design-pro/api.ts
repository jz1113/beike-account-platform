import type { RequestOptions } from '@@/plugin-request/request';
import { request } from '@umijs/max';

/** 获取当前的用户 GET /api/currentUser */
export async function currentUser(options?: RequestOptions) {
  return request<{
    data: API.CurrentUser;
  }>('/api/currentUser', {
    method: 'GET',
    ...(options || {}),
  });
}

/** 退出登录接口 POST /api/login/outLogin */
export async function outLogin(options?: RequestOptions) {
  return request<Record<string, unknown>>('/api/login/outLogin', {
    method: 'POST',
    ...(options || {}),
  });
}
