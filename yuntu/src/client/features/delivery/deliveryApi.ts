import { apiRequest } from '@client/shared/api/apiRequest';
import type { components } from '@client/shared/api/openapi-types';

export type DeliveryTargetOption = components['schemas']['DeliveryTargetOption'];
export type DeliveryNovelBookOption = components['schemas']['DeliveryNovelBookOption'];
export type ProjectDeliveryRequest = components['schemas']['ProjectDeliveryRequest'];
export type ProjectDeliveryResult = components['schemas']['ProjectDeliveryResult'];

export interface DeliveryTargetsResponse {
  targets: DeliveryTargetOption[];
  novelBooks: DeliveryNovelBookOption[];
}

export async function fetchDeliveryTargets(keyword?: string): Promise<DeliveryTargetsResponse> {
  const search = keyword?.trim() ? `keyword=${encodeURIComponent(keyword.trim())}` : undefined;
  const res = await apiRequest('GET', '/api/workspace/delivery-targets', {
    credentials: 'include',
    search,
  });
  const data = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    targets?: DeliveryTargetOption[];
    novelBooks?: DeliveryNovelBookOption[];
  };
  if (!res.ok || data.success !== true) {
    throw new Error(data.error || `读取可投递项目失败 (${res.status})`);
  }
  return {
    targets: Array.isArray(data.targets) ? data.targets : [],
    novelBooks: Array.isArray(data.novelBooks) ? data.novelBooks : [],
  };
}

export async function submitProjectDelivery(payload: ProjectDeliveryRequest): Promise<ProjectDeliveryResult> {
  const res = await apiRequest('POST', '/api/workspace/deliver', {
    credentials: 'include',
    json: payload,
  });
  const data = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    result?: ProjectDeliveryResult;
  };
  if (!res.ok || data.success !== true || !data.result) {
    throw new Error(data.error || `投递作品失败 (${res.status})`);
  }
  return data.result;
}
