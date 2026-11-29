import { apiRequest } from '@client/shared/api/apiRequest';
import type { components } from '@client/shared/api/openapi-types';

export type DeliveryTargetOption = components['schemas']['DeliveryTargetOption'];
export type DeliveryNovelBookOption = components['schemas']['DeliveryNovelBookOption'];
export type ProjectDeliveryResult = components['schemas']['ProjectDeliveryResult'];

/** 投递请求：在 OpenAPI 生成类型基础上补充 B 端工单回填与幂等字段。 */
export type ProjectDeliveryRequest = components['schemas']['ProjectDeliveryRequest'] & {
  /** 短视频时长（秒），京东视频必填校验使用 */
  durationSec?: number;
  /** 画幅比例，如 16:9 / 9:16 */
  aspectRatio?: string;
  /** 商品详情页链接 */
  productUrl?: string;
  /** 商品类目 */
  category?: string;
  /** 幂等键：同一次投递重试必须复用，防止重复入库 */
  idempotencyKey?: string;
  /** 关联的 B 端待办工单 ID */
  workOrderId?: string;
};

export interface DeliveryTargetsResponse {
  targets: DeliveryTargetOption[];
  novelBooks: DeliveryNovelBookOption[];
}

/** B 端派发给当前创作者的待办工单。 */
export interface WorkspaceWorkOrder {
  id: string;
  targetProject: string;
  title?: string;
  bookId?: string;
  bookTitle?: string;
  skuId?: string;
  productName?: string;
  productUrl?: string;
  category?: string;
  durationSec?: number;
  aspectRatio?: string;
  status?: string;
  dueAt?: string;
}

/** 批量回填单条结果。 */
export interface DeliverBatchItemResult {
  index: number;
  success: boolean;
  error?: string;
  result?: ProjectDeliveryResult;
}

export interface DeliverBatchResponse {
  results: DeliverBatchItemResult[];
  succeeded: number;
  failed: number;
}

/** 生成一次投递会话的幂等键（优先使用 crypto.randomUUID）。 */
export function createIdempotencyKey(): string {
  const c = typeof crypto !== 'undefined' ? crypto : undefined;
  if (c && typeof c.randomUUID === 'function') return `dlv_${c.randomUUID()}`;
  return `dlv_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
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

/** 读取当前账号名下待办工单（可按目标项目过滤）。 */
export async function fetchWorkspaceWorkOrders(targetProject?: string): Promise<WorkspaceWorkOrder[]> {
  const search = targetProject ? `targetProject=${encodeURIComponent(targetProject)}` : undefined;
  const res = await apiRequest('GET', '/api/workspace/work-orders', {
    credentials: 'include',
    search,
  });
  const data = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    workOrders?: WorkspaceWorkOrder[];
    items?: WorkspaceWorkOrder[];
  };
  if (!res.ok || data.success !== true) {
    throw new Error(data.error || `读取待办工单失败 (${res.status})`);
  }
  const list = Array.isArray(data.workOrders) ? data.workOrders : data.items;
  return Array.isArray(list)
    ? list.map((item) => ({ ...item, id: String(item.id) }))
    : [];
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

/** 对多选资产批量回填至同一业务项目/工单：items 中每项对应一次独立投递。 */
export async function deliverBatchToProject(payload: {
  targetProject: string;
  workOrderId?: string;
  idempotencyKey: string;
  items: ProjectDeliveryRequest[];
}): Promise<DeliverBatchResponse> {
  const res = await apiRequest('POST', '/api/workspace/deliver-batch', {
    credentials: 'include',
    json: payload,
  });
  const data = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    results?: DeliverBatchItemResult[];
    succeeded?: number;
    failed?: number;
  };
  if (!res.ok || data.success !== true) {
    throw new Error(data.error || `批量回填失败 (${res.status})`);
  }
  const results = Array.isArray(data.results) ? data.results : [];
  const succeeded = data.succeeded ?? results.filter((r) => r.success).length;
  return { results, succeeded, failed: data.failed ?? results.length - succeeded };
}
